package stacks

// backup_import.go 实现外部下载的 .tar.gz 编排备份包上传与一键还原（支持删编排后重建与跨机恢复）。
//
// 数据流（零 Hub 落盘、恒定内存）：
//   浏览器原始 .tar.gz 流 → Hub 按 256 KiB 分片透传 Agent → Agent 安全解包落盘历史备份
//   →（可选）Agent 恢复配置与数据卷 → Hub 新建或同步更新 compose_stacks 记录。

import (
	"context"
	"encoding/base64"
	"errors"
	"io"
	"net/http"
	"strconv"
	"strings"
	"time"

	api "arkade/hub/api/stacks/v1"
	"arkade/hub/internal/controller"
	"arkade/hub/internal/httpwire"
	comp "arkade/hub/internal/service/compose"
	"arkade/hub/internal/store"
	"arkade/hub/internal/user"
	"arkade/protocol/envelope"
	"github.com/gogf/gf/v2/net/ghttp"
)

const (
	backupImportMaxArchiveBytes int64 = 256 << 20 // 与 Agent 下载上限一致（256 MiB）
	backupImportChunkSize       int64 = 256 << 10 // 单片 256 KiB，避免打爆控制通道帧上限
)

func parseBoolQuery(raw string, defaultVal bool) (bool, error) {
	switch strings.TrimSpace(strings.ToLower(raw)) {
	case "":
		return defaultVal, nil
	case "1", "true", "t", "yes", "y":
		return true, nil
	case "0", "false", "f", "no", "n":
		return false, nil
	default:
		return false, controller.Failure("bad_request", "布尔参数格式不正确："+raw)
	}
}

func backupImportArchiveSize(r *http.Request) (int64, error) {
	size := r.ContentLength
	if header := strings.TrimSpace(r.Header.Get("X-Archive-Size")); header != "" {
		declared, err := strconv.ParseInt(header, 10, 64)
		if err != nil || declared <= 0 || (size > 0 && declared != size) {
			return 0, controller.Failure("bad_request", "备份归档大小声明与请求长度不符")
		}
		if size <= 0 {
			size = declared
		}
	}
	if size <= 0 {
		return 0, controller.Failure("bad_request", "请提供备份归档大小（X-Archive-Size 或 Content-Length）")
	}
	if size > backupImportMaxArchiveBytes {
		return 0, controller.Failure("bad_request", "备份归档大小不能超过 256 MiB")
	}
	return size, nil
}

// ImportBackup 接收浏览器上传的 .tar.gz 备份归档，流式分片发送到目标 Agent 并可选立即恢复编排与数据卷。
func (c *Controller) ImportBackup(ctx context.Context, r *api.BackupImportReq) (*api.BackupImportRes, error) {
	if err := c.check(ctx, r.AgentID, r.Name, user.PermManage); err != nil {
		return nil, err
	}
	restoreNow, err := parseBoolQuery(r.RestoreNow, true)
	if err != nil {
		return nil, err
	}
	restoreVolumes, err := parseBoolQuery(r.RestoreVolumes, false)
	if err != nil {
		return nil, err
	}
	stopBeforeRestore, err := parseBoolQuery(r.StopBeforeRestore, true)
	if err != nil {
		return nil, err
	}
	overwriteExisting, err := parseBoolQuery(r.OverwriteExisting, false)
	if err != nil {
		return nil, err
	}
	confirmation, err := parseBoolQuery(r.Confirmation, false)
	if err != nil {
		return nil, err
	}
	if restoreNow && !confirmation {
		return nil, controller.Failure("bad_request", "立即恢复备份需要明确确认（confirmation=true）")
	}

	rawReq := httpwire.RestoreRawBody(ctx)
	gf := ghttp.RequestFromCtx(ctx)
	if rawReq == nil || gf == nil {
		return nil, controller.ErrInternal
	}
	totalSize, err := backupImportArchiveSize(rawReq)
	if err != nil {
		return nil, err
	}

	// 上传流开始前先校验目标编排存在性，避免传完大文件才因为同名冲突被拒。
	var existingStack store.ComposeStack
	stackExists := false
	if c.d.DB != nil {
		rec, gerr := c.d.DB.GetComposeStack(ctx, r.AgentID, r.Name)
		if gerr == nil {
			existingStack = rec
			stackExists = true
		} else if !errors.Is(gerr, store.ErrNotFound) {
			return nil, c.storeError(gerr, "查询目标编排状态失败")
		}
	}
	if restoreNow && stackExists && !overwriteExisting {
		return nil, controller.Failure("conflict", "目标服务器上已存在同名编排，请更换编排名称或勾选允许覆盖已有编排")
	}
	if !restoreNow && !stackExists {
		return nil, controller.Failure("bad_request", "目标编排尚不存在，无法仅导入到历史列表；请勾选「导入后立即恢复」以自动创建编排")
	}

	body := http.MaxBytesReader(gf.Response.RawWriter(), rawReq.Body, totalSize+1)
	defer func() { _ = body.Close() }()

	transferCtx, cancel := context.WithTimeout(ctx, 15*time.Minute)
	defer cancel()
	rc := http.NewResponseController(gf.Response.Writer.ResponseWriter)
	_ = rc.SetReadDeadline(time.Now().Add(15 * time.Minute))
	_ = rc.SetWriteDeadline(time.Now().Add(15 * time.Minute))
	defer func() {
		_ = rc.SetReadDeadline(time.Time{})
		_ = rc.SetWriteDeadline(time.Time{})
	}()
	stop := context.AfterFunc(transferCtx, func() {
		_ = rc.SetReadDeadline(time.Now())
		_ = body.Close()
	})
	defer stop()

	initRes, ce := c.d.Ops.ComposeBackupImportInit(transferCtx, r.AgentID, envelope.ComposeBackupImportInitPayload{
		Name:       r.Name,
		TotalBytes: totalSize,
	})
	if ce != nil {
		return nil, controller.ConnectionError(ce)
	}

	abortImport := func() {
		abortCtx, abortCancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer abortCancel()
		_, _ = c.d.Ops.ComposeBackupImportAbort(abortCtx, r.AgentID, envelope.ComposeBackupImportAbortPayload{
			ImportID: initRes.ImportID,
		})
	}

	chunkSize := initRes.MaxChunkBytes
	if chunkSize <= 0 || chunkSize > backupImportChunkSize {
		chunkSize = backupImportChunkSize
	}
	buf := make([]byte, chunkSize)
	var offset int64
	for {
		n, rerr := io.ReadFull(body, buf)
		if n > 0 {
			if offset+int64(n) > totalSize {
				abortImport()
				return nil, controller.Failure("bad_request", "实际上传字节超出声明的归档大小")
			}
			_, wce := c.d.Ops.ComposeBackupImportChunk(transferCtx, r.AgentID, envelope.ComposeBackupImportChunkPayload{
				ImportID:   initRes.ImportID,
				Offset:     offset,
				DataBase64: base64.StdEncoding.EncodeToString(buf[:n]),
			})
			if wce != nil {
				abortImport()
				return nil, controller.ConnectionError(wce)
			}
			offset += int64(n)
		}
		if errors.Is(rerr, io.EOF) || errors.Is(rerr, io.ErrUnexpectedEOF) {
			break
		}
		if rerr != nil {
			abortImport()
			return nil, controller.Failure("bad_request", "读取上传备份流失败："+rerr.Error())
		}
	}
	if offset != totalSize {
		abortImport()
		return nil, controller.Failure("bad_request", "上传备份归档不完整，请重试")
	}

	if restoreNow && restoreVolumes && stopBeforeRestore && c.d.SuppressMonitor != nil {
		c.d.SuppressMonitor(r.AgentID, "", 3*time.Minute)
	}

	commitRes, ce := c.d.Ops.ComposeBackupImportCommit(transferCtx, r.AgentID, envelope.ComposeBackupImportCommitPayload{
		ImportID:          initRes.ImportID,
		Name:              r.Name,
		RestoreNow:        restoreNow,
		RestoreVolumes:    restoreVolumes,
		StopBeforeRestore: stopBeforeRestore,
		Confirmation:      confirmation,
	})
	if ce != nil {
		return nil, controller.ConnectionError(ce)
	}

	warnings := append([]string(nil), commitRes.Warnings...)
	createdStack := false
	hubSynced := false
	var version int64

	if commitRes.Restored && c.d.DB != nil && commitRes.Content != "" {
		now := time.Now().UTC()
		hash := comp.ProjectHash(commitRes.Content, commitRes.EnvContent)
		if !stackExists {
			newRec := store.ComposeStack{
				ID:         randomID(),
				AgentID:    r.AgentID,
				Name:       r.Name,
				Content:    commitRes.Content,
				EnvContent: commitRes.EnvContent,
				ConfigHash: hash,
				Version:    1,
				CreatedAt:  now,
				UpdatedAt:  now,
			}
			if cerr := c.d.DB.CreateComposeStack(ctx, newRec); cerr != nil {
				c.d.Log.Warn("上传备份恢复后创建 Hub 编排记录失败", "agent", r.AgentID, "stack", r.Name, "err", cerr)
				warnings = append(warnings, "服务器已完成备份恢复，但写入 Hub 编排记录失败，请刷新页面核对")
			} else {
				createdStack = true
				hubSynced = true
				version = newRec.Version
				_ = c.d.DB.MarkComposeStackSynced(ctx, r.AgentID, r.Name)
				_ = c.d.DB.RecordComposeRevision(ctx, store.ComposeStackRevision{
					AgentID:    r.AgentID,
					StackName:  r.Name,
					Version:    newRec.Version,
					Content:    newRec.Content,
					EnvContent: newRec.EnvContent,
					ConfigHash: newRec.ConfigHash,
					Source:     "backup_import",
					OperatorID: c.currentOperatorID(ctx),
					Note:       "从上传备份包 " + commitRes.Backup.ID + " 恢复并新建编排",
					CreatedAt:  now,
				}, store.DefaultMaxStackRevisions)
			}
		} else {
			updated, ok, uerr := c.d.DB.UpdateComposeProject(ctx, r.AgentID, r.Name, commitRes.Content, commitRes.EnvContent, hash, existingStack.Version, now)
			if uerr != nil {
				c.d.Log.Warn("上传备份恢复后同步 Hub 编排记录失败", "agent", r.AgentID, "stack", r.Name, "err", uerr)
				warnings = append(warnings, "服务器已完成备份恢复，但同步更新 Hub 记录失败，请刷新页面核对配置漂移")
			} else if !ok {
				warnings = append(warnings, "服务器已完成备份恢复，但期间 Hub 配置被并发修改，请刷新页面核对")
			} else {
				hubSynced = true
				version = updated.Version
				_ = c.d.DB.MarkComposeStackSynced(ctx, r.AgentID, r.Name)
				_ = c.d.DB.RecordComposeRevision(ctx, store.ComposeStackRevision{
					AgentID:    r.AgentID,
					StackName:  r.Name,
					Version:    updated.Version,
					Content:    updated.Content,
					EnvContent: updated.EnvContent,
					ConfigHash: updated.ConfigHash,
					Source:     "backup_import",
					OperatorID: c.currentOperatorID(ctx),
					Note:       "从上传备份包 " + commitRes.Backup.ID + " 恢复覆盖",
					CreatedAt:  updated.UpdatedAt,
				}, store.DefaultMaxStackRevisions)
			}
		}
	}

	backupFiles := commitRes.Backup.Files
	if backupFiles == nil {
		backupFiles = []string{}
	}
	backupVols := commitRes.Backup.Volumes
	if backupVols == nil {
		backupVols = []string{}
	}
	restoredFiles := commitRes.RestoredFiles
	if restoredFiles == nil {
		restoredFiles = []string{}
	}
	restoredVols := commitRes.RestoredVolumes
	if restoredVols == nil {
		restoredVols = []string{}
	}

	c.d.Log.Info("上传恢复编排备份", "agent", r.AgentID, "name", r.Name, "backup", commitRes.Backup.ID, "restored", commitRes.Restored, "created", createdStack, "volumes", len(restoredVols))
	return &api.BackupImportRes{
		Name: r.Name,
		Backup: api.BackupItemView{
			ID:           commitRes.Backup.ID,
			Name:         commitRes.Backup.Name,
			CreatedAt:    commitRes.Backup.CreatedAt,
			SizeBytes:    commitRes.Backup.SizeBytes,
			Files:        backupFiles,
			Volumes:      backupVols,
			HasEnv:       commitRes.Backup.HasEnv,
			ConfigHash:   commitRes.Backup.ConfigHash,
			VolumeFailed: commitRes.Backup.VolumeFailed,
		},
		Restored:        commitRes.Restored,
		CreatedStack:    createdStack,
		HubSynced:       hubSynced,
		ConfigHash:      commitRes.ConfigHash,
		Version:         version,
		RestoredFiles:   restoredFiles,
		RestoredVolumes: restoredVols,
		Warnings:        warnings,
	}, nil
}
