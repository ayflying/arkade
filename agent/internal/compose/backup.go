package compose

// backup.go 实现编排备份主流程。
//
// 备份产物留在 Agent 本机固定目录，**不回传二进制内容**：
// 编排文件只有几 KB，但卷数据可能是几百 MB，
// 通过 WebSocket 传输会拖垮整条连接的写队列（这也正是协议注释里写明的原因）。
//
// 目录结构：
//
//	<data_dir>/backups/<name>/<时间戳>/
//	    compose.yml        编排文件副本
//	    manifest.txt       本次备份的说明（时间、来源、包含哪些卷）
//	    volume-<卷名>.tar  每个卷一个 tar（仅在 IncludeVolumes 时）
//	    .env / 其他文件     编排目录里的非 compose.yml 文件（尽量带上）
//
// 模块拆分：
//   - backup.go          备份主流程与结果契约
//   - backup_volumes.go  项目数据卷发现、未追踪卷识别与流式卷打包（复用 migrate.ArchiveVolumeToFile）
//   - backup_files.go    编排文件复制、目录统计与 compose 可用性检查

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

// backupTimestampLayout 是备份时间戳格式。
//
// 用 "20060102-150405" 而不是 Unix 时间戳：备份目录是要被人直接 ls 的，
// 可读的时间戳让运维一眼看出哪份是几点打的。加了短横线是为了排序仍然正确。
const backupTimestampLayout = "20060102-150405"

// backupManifestFile 是备份说明文件名。
const backupManifestFile = "manifest.txt"

// backupMetaFile 是结构化备份元数据文件名（供列表/恢复/下载读取）。
const backupMetaFile = "backup.json"

// BackupResult 是备份结果。
type BackupResult struct {
	Name      string
	Path      string
	SizeBytes int64
	Files     []string
	CreatedAt int64

	// VolumeFailed 表示"卷备份失败，但编排文件已备份成功"。
	//
	// ============================ 为什么要这个字段 ============================
	// 原实现只把失败写进 manifest 就返回成功。异步任务据此把 status 置为
	// succeeded，UI 于是显示"备份完成"——而用户真正在意的数据卷其实没备份。
	// 这不是"少一个提示"，是**误报成功**。因此必须让调用方能区分。
	VolumeFailed bool
	// VolumeError 是卷备份失败的中文说明（不含路径细节中的敏感信息）。
	VolumeError string

	// Volumes 是**已成功备份**的命名卷（物理卷名）。
	Volumes []string
	// UntrackedVolumes 是**没能备份**的卷说明。
	//
	// ============================ 为什么单独列出来 ============================
	// 有两类卷会落到这里：
	//   - external: true 的外部卷：它不属于本项目，删项目时也不会删它，
	//     但项目的数据就在里面；
	//   - 显式 name: 声明的卷：物理名不在本项目命名空间里。
	//     （label 过滤能发现它，但早期版本的前缀匹配会静默漏掉。）
	//
	// 无论哪一类，用户点"备份（含数据卷）"时期的预期是"数据都在里面了"。
	// 只要有一个卷没进去，就必须**明确告诉他**，否则这份备份会在
	// 真正需要恢复的那天让人失望——而这正是备份最不能出错的地方。
	UntrackedVolumes []string
	// ExplicitNameVolumes 是**靠 label 过滤才发现**的显式命名卷。
	//
	// ============================ 为什么要单独统计 ============================
	// 旧实现按 "<project>_" 前缀找卷，因此对
	//
	//	volumes:
	//	  cache:
	//	    name: shared-cache
	//
	// 这类卷是**静默漏掉**的。现在改用 label 过滤后能捞到了，
	// 于是升级后的第一次备份会突然多出几个卷。
	//
	// 如果不告诉用户"这次比以前的版本多备份了 N 个"，他会以为卷集合
	// 莫名变多、甚至怀疑备份逻辑出错了。而实际上这是修复带来的正确变化。
	ExplicitNameVolumes []string
}

// Backup 备份编排文件与（可选的）数据卷。
//
// 卷备份的做法：为每个卷起一个临时容器把卷内容经 stdout 流式 tar 落盘到备份目录。
// 为什么用容器而不是直接读 /var/lib/docker/volumes：
//   - 直接读宿主机路径需要知道 Docker 的 root-dir（可能被改过）；
//   - 卷里的文件属主/权限/硬链接在 tar 里才保得住，容器内 tar 是官方推荐做法；
//   - 更重要的是它不依赖 Agent 自己能访问宿主机文件系统——
//     Agent 本身跑在容器里，只有 docker.sock，没有宿主机文件系统。
//
// 卷名优先通过 com.docker.compose.project 标签精确枚举，失败或空结果时回退
// <project>_ 前缀匹配；无法纳入备份的 external/未命中显式卷会记入 manifest。
func (m *Manager) Backup(ctx context.Context, name string, includeVolumes bool) (BackupResult, error) {
	n, err := cleanName(name)
	if err != nil {
		return BackupResult{}, err
	}
	if err := m.requireExists(n); err != nil {
		return BackupResult{}, err
	}

	projectDir, err := m.ws.ProjectDir(n)
	if err != nil {
		return BackupResult{}, err
	}

	now := time.Now().UTC()
	backupID, dest, err := m.allocateBackupDir(n, now)
	if err != nil {
		return BackupResult{}, fmt.Errorf("创建备份目录失败: %w", err)
	}

	// ============================ 阶段上报 ============================
	// 备份没有"一条贯穿全程的命令"，因此每个阶段都如实上报。
	// 只有真正的引擎调用才报 command；文件复制只报 stage，
	// 编造一条假命令会让用户复制去执行。
	ob := observerFrom(ctx)
	ob.stage("创建备份目录", nil)

	manifest := make([]string, 0, 8)
	manifest = append(manifest,
		fmt.Sprintf("编排项目: %s", n),
		fmt.Sprintf("备份标识: %s", backupID),
		fmt.Sprintf("备份时间: %s", now.Format(time.RFC3339)),
		fmt.Sprintf("来源目录: %s", projectDir),
	)

	// 复制编排目录下的文件。
	// compose.yml 是必需的，其余（.env、override 文件、build 上下文里的小文件）
	// 能带就带——漏了 .env 的备份是没法直接恢复的。
	ob.stage("复制编排文件到备份目录", nil)
	copied, copyErr := copyProjectFiles(projectDir, dest)
	if copyErr != nil {
		// 复制失败要清理掉半截备份，否则下次按时间戳找不到完整备份会误导人。
		_ = os.RemoveAll(dest)
		return BackupResult{}, copyErr
	}
	ob.stage(fmt.Sprintf("已复制 %d 个编排文件", len(copied)), nil)
	manifest = append(manifest, "已复制文件: "+strings.Join(copied, ", "))

	// 计算本次备份的编排内容哈希与 .env 标记，写入 backup.json 便于恢复后与 Hub 对账。
	cfgRaw, _ := os.ReadFile(filepath.Join(dest, composeFileName))
	envRaw, envErr := os.ReadFile(filepath.Join(dest, envFileName))
	hasEnv := envErr == nil && len(envRaw) > 0
	cfgHash := ""
	if len(cfgRaw) > 0 {
		cfgHash = HashProject(string(cfgRaw), string(envRaw))
	}

	// volumeFailed 标记卷备份是否部分/全部失败。
	volumeFailed := false
	var backedUp, explicitVols []string
	var volArchives map[string]string
	if includeVolumes {
		ob.stage("枚举项目数据卷", nil)
		vols, ext, archives, verr := m.backupVolumes(ctx, n, dest)
		backedUp = vols
		explicitVols = ext
		volArchives = archives
		if verr != nil {
			// 卷备份失败不回滚：编排文件已经安全备份了。
			volumeFailed = true
			manifest = append(manifest, "卷备份失败: "+verr.Error())
			ob.stage("卷备份失败（编排文件已备份）", nil)
		} else if len(vols) == 0 {
			manifest = append(manifest, "未发现可备份的命名卷（可能是匿名卷或全部为宿主机路径挂载）")
			ob.stage("未发现可备份的命名卷", nil)
		} else {
			manifest = append(manifest, "已备份卷: "+strings.Join(vols, ", "))
			ob.stage(fmt.Sprintf("已备份 %d 个数据卷", len(vols)), nil)
		}
		if len(explicitVols) > 0 {
			manifest = append(manifest,
				"本次包含 "+strconv.Itoa(len(explicitVols))+" 个显式命名卷: "+
					strings.Join(explicitVols, ", "))
			ob.stage(fmt.Sprintf("本次包含 %d 个显式命名卷", len(explicitVols)), nil)
		}
	} else {
		manifest = append(manifest, "未包含数据卷（调用方未要求）")
		ob.stage("未包含数据卷（调用方未要求）", nil)
	}

	// ============================ 未追踪卷：必须让用户看见 ============================
	var untracked []string
	if includeVolumes {
		present := make(map[string]struct{}, len(backedUp))
		for _, v := range backedUp {
			present[v] = struct{}{}
		}
		untracked = m.discoverUntrackedVolumes(projectDir, present)
		if len(untracked) > 0 {
			manifest = append(manifest, "以下卷未包含在备份里:")
			for _, u := range untracked {
				manifest = append(manifest, "  - "+u)
			}
			ob.stage(fmt.Sprintf("注意：有 %d 个数据卷未包含在本次备份里", len(untracked)), nil)
		}
	}

	ob.stage("写入备份说明", nil)
	manifestPath := filepath.Join(dest, backupManifestFile)
	if err := os.WriteFile(manifestPath, []byte(strings.Join(manifest, "\n")+"\n"), 0o644); err != nil {
		_ = os.RemoveAll(dest)
		return BackupResult{}, fmt.Errorf("写入备份说明失败: %w", err)
	}

	// 写入结构化元数据供备份列表/恢复/下载使用；写入失败不回滚已完成的备份目录，
	// 读侧对缺失 backup.json 的旧目录同样有兼容兜底。
	_ = writeBackupMeta(dest, backupMeta{
		ID:             backupID,
		Name:           n,
		CreatedAt:      now.Unix(),
		Files:          copied,
		Volumes:        backedUp,
		VolumeArchives: volArchives,
		HasEnv:         hasEnv,
		ConfigHash:     cfgHash,
		VolumeFailed:   volumeFailed,
	})

	files, size, err := collectFiles(dest)
	if err != nil {
		return BackupResult{}, err
	}

	// 自动按保留数清理最旧备份，防止磁盘被历史备份持续撑满。
	if keep := backupMaxKeep(); keep > 0 {
		if pruned, perr := m.PruneBackups(n, keep); perr == nil && pruned > 0 {
			ob.stage(fmt.Sprintf("已按保留策略清理 %d 份过期备份", pruned), nil)
		}
	}

	res := BackupResult{
		Name: n, Path: dest, SizeBytes: size, Files: files, CreatedAt: now.Unix(),
		Volumes: backedUp, UntrackedVolumes: untracked, ExplicitNameVolumes: explicitVols,
	}
	if volumeFailed {
		res.VolumeFailed = true
		res.VolumeError = "部分数据卷未能备份，编排文件已备份成功"
	}
	return res, nil
}
