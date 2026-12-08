package stacks

// backups.go 实现编排历史备份管理（列表 / 下载 / 恢复 / 删除）的 Hub 控制器方法。
//
// 安全与一致性边界：
//   - 下载备份返回包含 .env 的完整归档，因此要求 PermManage 并附 Cache-Control: no-store；
//   - 恢复备份先在 Agent 落盘（及可选解包数据卷），再同步更新 Hub 数据库 compose_stacks，
//     避免恢复后立刻进入 drift 状态。

import (
	"context"
	"encoding/base64"
	"fmt"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"time"

	api "arkade/hub/api/stacks/v1"
	"arkade/hub/internal/controller"
	comp "arkade/hub/internal/service/compose"
	"arkade/hub/internal/store"
	"arkade/hub/internal/user"
	"arkade/protocol/envelope"
	"github.com/gogf/gf/v2/net/ghttp"
)

const backupDownloadChunkSize int64 = 256 << 10

var validBackupIDRe = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]{0,63}$`)

func validateBackupID(id string) error {
	id = strings.TrimSpace(id)
	if id == "" || strings.Contains(id, "..") || !validBackupIDRe.MatchString(id) {
		return controller.Failure("bad_request", "备份标识格式不合法")
	}
	return nil
}

// ListBackups 查询指定编排在 Agent 本机的历史备份列表。
func (c *Controller) ListBackups(ctx context.Context, r *api.BackupsReq) (*api.BackupsRes, error) {
	if err := c.check(ctx, r.AgentID, r.Name, user.PermView); err != nil {
		return nil, err
	}
	res, ce := c.d.Ops.ComposeBackupList(ctx, r.AgentID, envelope.ComposeBackupListPayload{Name: r.Name})
	if ce != nil {
		return nil, controller.ConnectionError(ce)
	}
	items := make([]api.BackupItemView, 0, len(res.Backups))
	for _, b := range res.Backups {
		files := b.Files
		if files == nil {
			files = []string{}
		}
		vols := b.Volumes
		if vols == nil {
			vols = []string{}
		}
		items = append(items, api.BackupItemView{
			ID:           b.ID,
			Name:         b.Name,
			CreatedAt:    b.CreatedAt,
			SizeBytes:    b.SizeBytes,
			Files:        files,
			Volumes:      vols,
			HasEnv:       b.HasEnv,
			ConfigHash:   b.ConfigHash,
			VolumeFailed: b.VolumeFailed,
		})
	}
	return &api.BackupsRes{Name: r.Name, Backups: items}, nil
}

type backupArchiveWriter struct {
	w        http.ResponseWriter
	filename string
	size     int64
	started  bool
}

func (s *backupArchiveWriter) Write(b []byte) (int, error) {
	if !s.started {
		s.w.Header().Set("Cache-Control", "no-store")
		s.w.Header().Set("Pragma", "no-cache")
		s.w.Header().Set("Content-Type", "application/gzip")
		s.w.Header().Set("Content-Disposition", fmt.Sprintf(`attachment; filename="%s"`, s.filename))
		if s.size > 0 {
			s.w.Header().Set("Content-Length", strconv.FormatInt(s.size, 10))
		}
		s.started = true
	}
	return s.w.Write(b)
}

// DownloadBackup 流式下载指定历史备份的 .tar.gz 归档。
func (c *Controller) DownloadBackup(ctx context.Context, r *api.BackupDownloadReq) (*api.BackupDownloadRes, error) {
	// 备份目录包含 .env，因此下载需要管理权限。
	if err := c.check(ctx, r.AgentID, r.Name, user.PermManage); err != nil {
		return nil, err
	}
	if err := validateBackupID(r.BackupID); err != nil {
		return nil, err
	}
	gf := ghttp.RequestFromCtx(ctx)
	if gf == nil {
		return nil, controller.ErrInternal
	}
	filename := fmt.Sprintf("%s-%s.tar.gz", r.Name, r.BackupID)
	stream := &backupArchiveWriter{w: gf.Response.RawWriter(), filename: filename}
	rc := http.NewResponseController(gf.Response.Writer.ResponseWriter)
	_ = rc.SetWriteDeadline(time.Now().Add(15 * time.Minute))
	defer rc.SetWriteDeadline(time.Time{})
	stop := context.AfterFunc(ctx, func() { _ = rc.SetWriteDeadline(time.Now()) })
	defer stop()

	var offset int64
	for {
		chunk, ce := c.d.Ops.ComposeBackupArchive(ctx, r.AgentID, envelope.ComposeBackupArchiveChunkPayload{
			Name:     r.Name,
			BackupID: r.BackupID,
			Offset:   offset,
			MaxBytes: backupDownloadChunkSize,
		})
		if ce != nil {
			if !stream.started {
				return nil, controller.ConnectionError(ce)
			}
			c.d.Log.Warn("编排备份下载中断", "agent", r.AgentID, "stack", r.Name, "backup", r.BackupID, "err", ce)
			break
		}
		if stream.size == 0 && chunk.TotalBytes > 0 {
			stream.size = chunk.TotalBytes
		}
		data, derr := base64.StdEncoding.DecodeString(chunk.DataBase64)
		if derr != nil {
			if !stream.started {
				return nil, controller.Failure("internal", "备份分片解码失败")
			}
			c.d.Log.Warn("编排备份分片解码失败", "agent", r.AgentID, "stack", r.Name, "backup", r.BackupID, "err", derr)
			break
		}
		if len(data) > 0 {
			if _, werr := stream.Write(data); werr != nil {
				c.d.Log.Warn("写入备份下载响应失败", "agent", r.AgentID, "stack", r.Name, "backup", r.BackupID, "err", werr)
				break
			}
			offset += int64(len(data))
		} else if !stream.started && chunk.EOF {
			_, _ = stream.Write(nil)
		}
		if chunk.EOF || (chunk.TotalBytes > 0 && offset >= chunk.TotalBytes) {
			break
		}
		if len(data) == 0 {
			break
		}
	}
	return nil, controller.ErrResponseCommitted
}

// RestoreBackup 从指定历史备份恢复编排配置与可选数据卷，并同步更新 Hub 记录。
func (c *Controller) RestoreBackup(ctx context.Context, r *api.BackupRestoreReq) (*api.BackupRestoreRes, error) {
	if err := c.check(ctx, r.AgentID, r.Name, user.PermManage); err != nil {
		return nil, err
	}
	if err := validateBackupID(r.BackupID); err != nil {
		return nil, err
	}
	var input api.BackupRestoreInput
	if err := decode(ctx, &input); err != nil {
		return nil, err
	}
	if !input.Confirmation {
		return nil, controller.Failure("bad_request", "请先确认恢复操作（confirmation 必须为 true）")
	}

	if input.RestoreVolumes && input.StopBeforeRestore && c.d.SuppressMonitor != nil {
		c.d.SuppressMonitor(r.AgentID, "", 3*time.Minute)
	}

	res, ce := c.d.Ops.ComposeBackupRestore(ctx, r.AgentID, envelope.ComposeBackupRestorePayload{
		Name:              r.Name,
		BackupID:          r.BackupID,
		RestoreVolumes:    input.RestoreVolumes,
		StopBeforeRestore: input.StopBeforeRestore,
		Confirmation:      true,
	})
	if ce != nil {
		return nil, controller.ConnectionError(ce)
	}

	warnings := append([]string(nil), res.Warnings...)
	hubSynced := false
	var version int64

	// 将 Agent 恢复后的 compose.yml / .env 同步回 Hub 数据库，保持两端哈希一致。
	if c.d.DB != nil && res.Content != "" {
		existing, gerr := c.d.DB.GetComposeStack(ctx, r.AgentID, r.Name)
		if gerr == nil {
			hash := comp.ProjectHash(res.Content, res.EnvContent)
			updated, ok, uerr := c.d.DB.UpdateComposeProject(ctx, r.AgentID, r.Name, res.Content, res.EnvContent, hash, existing.Version, time.Now().UTC())
			if uerr != nil {
				c.d.Log.Warn("恢复备份后同步 Hub 编排记录失败", "agent", r.AgentID, "stack", r.Name, "err", uerr)
				warnings = append(warnings, "Agent 已恢复备份，但同步更新 Hub 数据库失败，请刷新页面核对配置漂移")
			} else if !ok {
				warnings = append(warnings, "Agent 已恢复备份，但期间 Hub 配置被并发修改，请刷新页面核对")
			} else {
				version = updated.Version
				hubSynced = true
				_ = c.d.DB.MarkComposeStackSynced(ctx, r.AgentID, r.Name)
				_ = c.d.DB.RecordComposeRevision(ctx, store.ComposeStackRevision{
					AgentID:    r.AgentID,
					StackName:  r.Name,
					Version:    updated.EffectiveRevision(),
					Content:    updated.Content,
					EnvContent: updated.EnvContent,
					ConfigHash: updated.ConfigHash,
					Source:     "backup_restore",
					OperatorID: c.currentOperatorID(ctx),
					Note:       "从历史备份 " + r.BackupID + " 恢复",
					CreatedAt:  updated.UpdatedAt,
				}, store.DefaultMaxStackRevisions)
			}
		} else if gerr != store.ErrNotFound {
			c.d.Log.Warn("恢复备份后读取 Hub 编排记录失败", "agent", r.AgentID, "stack", r.Name, "err", gerr)
		}
	}

	files := res.RestoredFiles
	if files == nil {
		files = []string{}
	}
	vols := res.RestoredVolumes
	if vols == nil {
		vols = []string{}
	}
	c.d.Log.Info("恢复编排备份", "agent", r.AgentID, "name", r.Name, "backup", r.BackupID, "volumes", len(vols), "hub_synced", hubSynced)
	return &api.BackupRestoreRes{
		Name:            r.Name,
		BackupID:        r.BackupID,
		ConfigHash:      res.ConfigHash,
		Version:         version,
		HubSynced:       hubSynced,
		RestoredFiles:   files,
		RestoredVolumes: vols,
		Warnings:        warnings,
	}, nil
}

// DeleteBackup 删除指定的历史备份。
func (c *Controller) DeleteBackup(ctx context.Context, r *api.BackupDeleteReq) (*api.BackupDeleteRes, error) {
	if err := c.check(ctx, r.AgentID, r.Name, user.PermManage); err != nil {
		return nil, err
	}
	if err := validateBackupID(r.BackupID); err != nil {
		return nil, err
	}
	res, ce := c.d.Ops.ComposeBackupDelete(ctx, r.AgentID, envelope.ComposeBackupDeletePayload{
		Name:     r.Name,
		BackupID: r.BackupID,
	})
	if ce != nil {
		return nil, controller.ConnectionError(ce)
	}
	c.d.Log.Info("删除编排备份", "agent", r.AgentID, "name", r.Name, "backup", r.BackupID)
	return &api.BackupDeleteRes{
		Name:     r.Name,
		BackupID: r.BackupID,
		Deleted:  res.Deleted,
	}, nil
}
