package compose

// backup_import.go 实现外部下载的编排备份归档（.tar.gz）分片上传、安全校验解包与恢复。
//
// 典型使用场景：
//   - 原编排已在界面删除，或迁移到全新服务器，用户手持下载好的 `<name>-<backupID>.tar.gz`；
//   - 通过 Init → Chunk → Commit 三段式写入 `<data_dir>/backups/.imports/<importID>/`，
//     校验并解包为目标编排下的正式历史备份目录，随后可选立即复用 RestoreBackup 恢复配置与数据卷。
//
// 安全边界：
//   - 归档上传体积上限与下载一致（256 MiB），解压总字节上限 1 GiB、文件数上限 256，防止 gzip 炸弹；
//   - 仅允许普通文件（拒绝 symlink/hardlink/device），剥离单层顶层目录后禁止任何子目录与路径穿越；
//   - 必须包含非空 compose.yml，若归档带有 .env / volume-*.tar 则按合法白名单重新组装 backup.json；
//   - 跨编排名恢复时，对于以 `<原编排名>_` 开头的内部命名卷自动映射为 `<目标编排名>_`，避免 Compose 启动找不到卷。

import (
	"archive/tar"
	"compress/gzip"
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"time"
)

const (
	backupImportDirName          = ".imports"
	backupImportMetaFile         = "session.json"
	backupImportArchiveFile      = "archive.tar.gz"
	backupImportSessionTTL       = 30 * time.Minute
	maxBackupImportFiles         = 256
	maxBackupImportExpandedBytes = 1 << 30 // 1 GiB 解压总上限，防 gzip 炸弹
	maxBackupConfigFileBytes     = 4 << 20 // 4 MiB 单配置文件上限
)

var validImportIDRe = regexp.MustCompile(`^[a-f0-9]{16,64}$`)

type backupImportSession struct {
	ID            string `json:"id"`
	Name          string `json:"name"`
	TotalBytes    int64  `json:"total_bytes"`
	ReceivedBytes int64  `json:"received_bytes"`
	CreatedAt     int64  `json:"created_at"`
}

// BackupImportInitResult 是初始化备份上传会话的返回结果。
type BackupImportInitResult struct {
	ImportID      string
	Name          string
	TotalBytes    int64
	MaxChunkBytes int64
}

// BackupImportCommitOptions 是提交上传备份并可选恢复的控制选项。
type BackupImportCommitOptions struct {
	RestoreNow        bool
	RestoreVolumes    bool
	StopBeforeRestore bool
	Confirmation      bool
}

// BackupImportCommitResult 是提交上传备份的返回结果。
type BackupImportCommitResult struct {
	Name            string
	Backup          BackupRecord
	Restored        bool
	ConfigHash      string
	Content         string
	EnvContent      string
	RestoredFiles   []string
	RestoredVolumes []string
	Warnings        []string
}

func (m *Manager) importRootDir() string {
	return filepath.Join(m.ws.backupsDir(), backupImportDirName)
}

// ValidateBackupImportID 校验上传会话 ID（十六进制随机串），杜绝路径穿越。
func ValidateBackupImportID(id string) error {
	id = strings.TrimSpace(id)
	if !validImportIDRe.MatchString(id) {
		return fmt.Errorf("非法的上传会话标识 %q", id)
	}
	return nil
}

func newBackupImportID() (string, error) {
	var raw [16]byte
	if _, err := rand.Read(raw[:]); err != nil {
		return "", fmt.Errorf("生成上传会话标识失败: %w", err)
	}
	return hex.EncodeToString(raw[:]), nil
}

func (m *Manager) importSessionDir(importID string) (string, error) {
	if err := ValidateBackupImportID(importID); err != nil {
		return "", err
	}
	return m.ws.safeJoin(m.importRootDir(), importID)
}

func (m *Manager) sweepExpiredImportSessions() {
	root := m.importRootDir()
	entries, err := os.ReadDir(root)
	if err != nil {
		return
	}
	cutoff := time.Now().Add(-backupImportSessionTTL)
	for _, e := range entries {
		if !e.IsDir() {
			continue
		}
		if info, ierr := e.Info(); ierr == nil && info.ModTime().Before(cutoff) {
			_ = os.RemoveAll(filepath.Join(root, e.Name()))
		}
	}
}

func readImportSession(dir string) (backupImportSession, error) {
	raw, err := os.ReadFile(filepath.Join(dir, backupImportMetaFile))
	if err != nil {
		if os.IsNotExist(err) {
			return backupImportSession{}, errors.New("备份上传会话不存在或已过期")
		}
		return backupImportSession{}, fmt.Errorf("读取备份上传会话失败: %w", err)
	}
	var sess backupImportSession
	if err := json.Unmarshal(raw, &sess); err != nil {
		return backupImportSession{}, fmt.Errorf("解析备份上传会话失败: %w", err)
	}
	return sess, nil
}

func writeImportSession(dir string, sess backupImportSession) error {
	raw, err := json.Marshal(sess)
	if err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(dir, backupImportMetaFile), raw, 0o600)
}

// InitBackupImport 创建一次外部备份归档上传会话。
func (m *Manager) InitBackupImport(name string, totalBytes int64) (BackupImportInitResult, error) {
	n, err := cleanName(name)
	if err != nil {
		return BackupImportInitResult{}, err
	}
	if totalBytes <= 0 || totalBytes > maxBackupArchiveBytes {
		return BackupImportInitResult{}, fmt.Errorf("备份归档大小必须在 1 字节到 %d MiB 之间", maxBackupArchiveBytes>>20)
	}
	root := m.importRootDir()
	if err := os.MkdirAll(root, 0o700); err != nil {
		return BackupImportInitResult{}, fmt.Errorf("创建备份导入临时目录失败: %w", err)
	}
	m.sweepExpiredImportSessions()

	importID, err := newBackupImportID()
	if err != nil {
		return BackupImportInitResult{}, err
	}
	dir, err := m.importSessionDir(importID)
	if err != nil {
		return BackupImportInitResult{}, err
	}
	if err := os.Mkdir(dir, 0o700); err != nil {
		return BackupImportInitResult{}, fmt.Errorf("创建上传会话目录失败: %w", err)
	}
	f, err := os.OpenFile(filepath.Join(dir, backupImportArchiveFile), os.O_CREATE|os.O_WRONLY|os.O_EXCL, 0o600)
	if err != nil {
		_ = os.RemoveAll(dir)
		return BackupImportInitResult{}, fmt.Errorf("初始化临时归档文件失败: %w", err)
	}
	_ = f.Close()

	sess := backupImportSession{
		ID:            importID,
		Name:          n,
		TotalBytes:    totalBytes,
		ReceivedBytes: 0,
		CreatedAt:     time.Now().UTC().Unix(),
	}
	if err := writeImportSession(dir, sess); err != nil {
		_ = os.RemoveAll(dir)
		return BackupImportInitResult{}, fmt.Errorf("写入上传会话状态失败: %w", err)
	}
	return BackupImportInitResult{
		ImportID:      importID,
		Name:          n,
		TotalBytes:    totalBytes,
		MaxChunkBytes: defaultBackupChunkBytes,
	}, nil
}

// WriteBackupImportChunk 顺序追加写入一段上传的备份归档数据。
func (m *Manager) WriteBackupImportChunk(importID string, offset int64, data []byte) (int64, error) {
	if offset < 0 {
		return 0, errors.New("offset 不能为负数")
	}
	if int64(len(data)) > maxBackupChunkBytes {
		return 0, fmt.Errorf("单次分片大小不能超过 %d 字节", maxBackupChunkBytes)
	}
	dir, err := m.importSessionDir(importID)
	if err != nil {
		return 0, err
	}
	sess, err := readImportSession(dir)
	if err != nil {
		return 0, err
	}
	if offset != sess.ReceivedBytes {
		return 0, fmt.Errorf("分片偏移不匹配：期望 %d，收到 %d", sess.ReceivedBytes, offset)
	}
	nextSize := sess.ReceivedBytes + int64(len(data))
	if nextSize > sess.TotalBytes {
		return 0, fmt.Errorf("上传字节超出声明总大小（%d > %d）", nextSize, sess.TotalBytes)
	}
	archivePath := filepath.Join(dir, backupImportArchiveFile)
	f, err := os.OpenFile(archivePath, os.O_WRONLY, 0o600)
	if err != nil {
		return 0, fmt.Errorf("打开临时归档失败: %w", err)
	}
	if _, err := f.Seek(offset, io.SeekStart); err != nil {
		_ = f.Close()
		return 0, fmt.Errorf("定位临时归档失败: %w", err)
	}
	if len(data) > 0 {
		if _, err := f.Write(data); err != nil {
			_ = f.Close()
			return 0, fmt.Errorf("写入临时归档失败: %w", err)
		}
	}
	if err := f.Close(); err != nil {
		return 0, fmt.Errorf("刷盘临时归档失败: %w", err)
	}
	sess.ReceivedBytes = nextSize
	if err := writeImportSession(dir, sess); err != nil {
		return 0, fmt.Errorf("更新上传会话状态失败: %w", err)
	}
	return sess.ReceivedBytes, nil
}

// AbortBackupImport 放弃并清理尚未提交的上传临时目录。
func (m *Manager) AbortBackupImport(importID string) error {
	dir, err := m.importSessionDir(importID)
	if err != nil {
		return err
	}
	return os.RemoveAll(dir)
}

// CommitBackupImport 校验已上传的 .tar.gz 备份包、安全解包落盘为目标编排的历史备份，
// 并在 opts.RestoreNow 为 true 时立即执行 RestoreBackup 恢复编排配置与可选数据卷。
func (m *Manager) CommitBackupImport(ctx context.Context, name, importID string, opts BackupImportCommitOptions) (BackupImportCommitResult, error) {
	n, err := cleanName(name)
	if err != nil {
		return BackupImportCommitResult{}, err
	}
	if opts.RestoreNow && !opts.Confirmation {
		return BackupImportCommitResult{}, errors.New("立即恢复备份需要明确确认（confirmation 必须为 true）")
	}
	sessDir, err := m.importSessionDir(importID)
	if err != nil {
		return BackupImportCommitResult{}, err
	}
	defer func() { _ = os.RemoveAll(sessDir) }()

	sess, err := readImportSession(sessDir)
	if err != nil {
		return BackupImportCommitResult{}, err
	}
	if sess.Name != n {
		return BackupImportCommitResult{}, fmt.Errorf("目标编排名不匹配：初始化为 %q，提交为 %q", sess.Name, n)
	}
	if sess.ReceivedBytes != sess.TotalBytes {
		return BackupImportCommitResult{}, fmt.Errorf("备份归档尚未上传完整（已收 %d / 声明 %d 字节）", sess.ReceivedBytes, sess.TotalBytes)
	}

	stageDir := filepath.Join(sessDir, "extracted")
	if err := os.Mkdir(stageDir, 0o700); err != nil {
		return BackupImportCommitResult{}, fmt.Errorf("创建临时解压目录失败: %w", err)
	}
	if err := extractBackupTarGzSafe(filepath.Join(sessDir, backupImportArchiveFile), stageDir); err != nil {
		return BackupImportCommitResult{}, err
	}

	meta, remapWarnings, err := finalizeImportedBackupDir(stageDir, n)
	if err != nil {
		return BackupImportCommitResult{}, err
	}

	// 第一阶段加锁：将已验证备份目录正式落盘到 <data_dir>/backups/<n>/<newID>/。
	// 注意必须在释放项目锁后再调用 RestoreBackup，避免同协程重入锁死锁。
	var backupID string
	var rec BackupRecord
	now := time.Now().UTC()
	err = m.withProject(ctx, n, func() error {
		id, destDir, aerr := m.allocateBackupDir(n, now)
		if aerr != nil {
			return aerr
		}
		meta.ID = id
		meta.Name = n
		meta.CreatedAt = now.Unix()
		if werr := writeBackupMeta(stageDir, meta); werr != nil {
			_ = os.RemoveAll(destDir)
			return fmt.Errorf("写入备份元数据失败: %w", werr)
		}
		if merr := moveDirContents(stageDir, destDir); merr != nil {
			_ = os.RemoveAll(destDir)
			return fmt.Errorf("落盘导入备份失败: %w", merr)
		}
		loaded, _, lerr := loadBackupRecord(n, id, destDir)
		if lerr != nil {
			_ = os.RemoveAll(destDir)
			return fmt.Errorf("校核已导入备份失败: %w", lerr)
		}
		backupID = id
		rec = loaded
		_, _ = m.PruneBackups(n, backupMaxKeep())
		return nil
	})
	if err != nil {
		return BackupImportCommitResult{}, err
	}

	result := BackupImportCommitResult{
		Name:     n,
		Backup:   rec,
		Restored: false,
		Warnings: remapWarnings,
	}

	if !opts.RestoreNow {
		return result, nil
	}

	restored, rerr := m.RestoreBackup(ctx, n, backupID, BackupRestoreOptions{
		RestoreVolumes:    opts.RestoreVolumes,
		StopBeforeRestore: opts.StopBeforeRestore,
		Confirmation:      opts.Confirmation,
	})
	if rerr != nil {
		return BackupImportCommitResult{}, fmt.Errorf("备份已存入历史列表（ID: %s），但自动恢复失败: %w", backupID, rerr)
	}
	result.Restored = true
	result.ConfigHash = restored.ConfigHash
	result.Content = restored.Content
	result.EnvContent = restored.EnvContent
	result.RestoredFiles = restored.RestoredFiles
	result.RestoredVolumes = restored.RestoredVolumes
	result.Warnings = append(result.Warnings, restored.Warnings...)
	return result, nil
}

// extractBackupTarGzSafe 安全解压由 Arkade 导出的 .tar.gz 备份包到平面目录 stageDir。
// 同时兼容带单一顶层目录前缀（`<project>-<id>/compose.yml`）与无顶层目录平铺两种格式。
func extractBackupTarGzSafe(archivePath, stageDir string) error {
	f, err := os.Open(archivePath)
	if err != nil {
		return fmt.Errorf("打开上传归档失败: %w", err)
	}
	defer func() { _ = f.Close() }()

	gz, err := gzip.NewReader(f)
	if err != nil {
		return fmt.Errorf("归档不是有效的 .tar.gz 文件: %w", err)
	}
	defer func() { _ = gz.Close() }()

	tr := tar.NewReader(gz)
	var (
		fileCount   int
		totalExpand int64
		rootPrefix  string
		rootDecided bool
	)
	for {
		hdr, err := tr.Next()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return fmt.Errorf("解析备份归档失败: %w", err)
		}
		switch hdr.Typeflag {
		case tar.TypeDir, tar.TypeXHeader, tar.TypeXGlobalHeader, tar.TypeGNULongName:
			continue
		case tar.TypeReg, tar.TypeRegA:
		default:
			return fmt.Errorf("备份归档包含不支持的条目类型（%q），已拒绝导入", hdr.Name)
		}

		cleanEntry := path.Clean(strings.ReplaceAll(hdr.Name, "\\", "/"))
		cleanEntry = strings.TrimPrefix(cleanEntry, "./")
		if cleanEntry == "" || cleanEntry == "." || strings.HasPrefix(cleanEntry, "/") || strings.HasPrefix(cleanEntry, "..") {
			return fmt.Errorf("备份归档包含非法路径 %q", hdr.Name)
		}

		parts := strings.Split(cleanEntry, "/")
		var fileName string
		switch len(parts) {
		case 1:
			if rootDecided && rootPrefix != "" {
				return fmt.Errorf("备份归档目录结构不一致: %q", hdr.Name)
			}
			rootDecided = true
			fileName = parts[0]
		case 2:
			if parts[0] == "" || parts[0] == "." || parts[0] == ".." {
				return fmt.Errorf("备份归档包含非法目录名 %q", hdr.Name)
			}
			if !rootDecided {
				rootPrefix = parts[0]
				rootDecided = true
			} else if rootPrefix != parts[0] {
				return fmt.Errorf("备份归档包含多个顶层目录（%q 与 %q），请上传单份编排备份包", rootPrefix, parts[0])
			}
			fileName = parts[1]
		default:
			return fmt.Errorf("备份归档包含非法嵌套路径 %q", hdr.Name)
		}

		if err := validateImportedFlatFileName(fileName); err != nil {
			return err
		}
		fileCount++
		if fileCount > maxBackupImportFiles {
			return fmt.Errorf("备份归档内文件数量超过上限（%d）", maxBackupImportFiles)
		}
		if hdr.Size < 0 {
			return fmt.Errorf("备份归档条目 %q 大小异常", fileName)
		}
		if (fileName == composeFileName || fileName == envFileName || fileName == backupMetaFile || fileName == backupManifestFile) &&
			hdr.Size > maxBackupConfigFileBytes {
			return fmt.Errorf("配置文件 %s 超过 %d MiB 上限", fileName, maxBackupConfigFileBytes>>20)
		}

		remain := maxBackupImportExpandedBytes - totalExpand
		if hdr.Size > remain {
			return fmt.Errorf("备份归档解压总大小超过 %d MiB 安全上限", maxBackupImportExpandedBytes>>20)
		}

		mode := os.FileMode(0o600)
		if fileName != envFileName && fileName != backupMetaFile {
			mode = 0o644
		}
		destPath := filepath.Join(stageDir, fileName)
		out, oerr := os.OpenFile(destPath, os.O_CREATE|os.O_WRONLY|os.O_EXCL, mode)
		if oerr != nil {
			if os.IsExist(oerr) {
				return fmt.Errorf("备份归档包含重复文件 %q", fileName)
			}
			return fmt.Errorf("写出解压文件 %s 失败: %w", fileName, oerr)
		}
		nWritten, cerr := io.Copy(out, io.LimitReader(tr, remain+1))
		closeErr := out.Close()
		if cerr != nil {
			return fmt.Errorf("解压文件 %s 失败: %w", fileName, cerr)
		}
		if closeErr != nil {
			return fmt.Errorf("关闭解压文件 %s 失败: %w", fileName, closeErr)
		}
		totalExpand += nWritten
		if totalExpand > maxBackupImportExpandedBytes {
			return fmt.Errorf("备份归档解压总大小超过 %d MiB 安全上限", maxBackupImportExpandedBytes>>20)
		}
	}
	if fileCount == 0 {
		return errors.New("备份归档为空，未找到任何文件")
	}
	return nil
}

func validateImportedFlatFileName(name string) error {
	if name == "" || name == "." || name == ".." || strings.ContainsAny(name, `/\`) {
		return fmt.Errorf("非法文件名 %q", name)
	}
	for _, r := range name {
		if r < 0x20 || r == 0x7f {
			return fmt.Errorf("文件名 %q 包含控制字符", name)
		}
	}
	return nil
}

// finalizeImportedBackupDir 校验解压结果必须含 compose.yml，并重构安全干净的 backupMeta。
// 若目标编排名与原备份记录的项目名不同，自动重映射以 `<原名>_` 开头的内部命名卷名。
func finalizeImportedBackupDir(stageDir, targetName string) (backupMeta, []string, error) {
	cfgRaw, err := os.ReadFile(filepath.Join(stageDir, composeFileName))
	if err != nil {
		if os.IsNotExist(err) {
			return backupMeta{}, nil, fmt.Errorf("备份包缺少 %s，无法作为编排备份导入", composeFileName)
		}
		return backupMeta{}, nil, fmt.Errorf("读取备份中的 %s 失败: %w", composeFileName, err)
	}
	if strings.TrimSpace(string(cfgRaw)) == "" {
		return backupMeta{}, nil, fmt.Errorf("备份包中的 %s 为空", composeFileName)
	}
	envRaw, envErr := os.ReadFile(filepath.Join(stageDir, envFileName))
	hasEnv := envErr == nil && len(envRaw) > 0

	var srcMeta backupMeta
	srcMetaValid := false
	if raw, rerr := os.ReadFile(filepath.Join(stageDir, backupMetaFile)); rerr == nil {
		if json.Unmarshal(raw, &srcMeta) == nil {
			srcMetaValid = true
		}
	}

	files, _, err := collectFiles(stageDir)
	if err != nil {
		return backupMeta{}, nil, fmt.Errorf("扫描解压文件失败: %w", err)
	}
	fileSet := make(map[string]bool, len(files))
	for _, f := range files {
		fileSet[f] = true
	}

	// 汇总卷归档映射：优先采信合法的 backup.json 映射，其余未登记的 volume-*.tar 也自动纳入。
	rawVolArchives := map[string]string{}
	if srcMetaValid && len(srcMeta.VolumeArchives) > 0 {
		for vol, tarName := range srcMeta.VolumeArchives {
			if strings.TrimSpace(vol) == "" || !strings.HasPrefix(tarName, "volume-") || !strings.HasSuffix(tarName, ".tar") {
				continue
			}
			if !fileSet[tarName] {
				continue
			}
			rawVolArchives[vol] = tarName
		}
	}
	usedTarFiles := make(map[string]bool, len(rawVolArchives))
	for _, tarName := range rawVolArchives {
		usedTarFiles[tarName] = true
	}
	for _, f := range files {
		if !strings.HasPrefix(f, "volume-") || !strings.HasSuffix(f, ".tar") || usedTarFiles[f] {
			continue
		}
		vol := strings.TrimSuffix(strings.TrimPrefix(f, "volume-"), ".tar")
		if vol != "" {
			rawVolArchives[vol] = f
		}
	}

	// 若换名恢复，对以 `<原编排名>_` 开头的项目内部命名卷做前缀映射，使新编排启动后能直接挂上旧数据。
	sourceName := strings.TrimSpace(srcMeta.Name)
	finalVolArchives := make(map[string]string, len(rawVolArchives))
	var warnings []string
	rawVolNames := make([]string, 0, len(rawVolArchives))
	for v := range rawVolArchives {
		rawVolNames = append(rawVolNames, v)
	}
	sort.Strings(rawVolNames)

	for _, origVol := range rawVolNames {
		tarName := rawVolArchives[origVol]
		mappedVol := origVol
		if sourceName != "" && sourceName != targetName && strings.HasPrefix(origVol, sourceName+"_") {
			candidate := targetName + "_" + strings.TrimPrefix(origVol, sourceName+"_")
			if _, conflict := finalVolArchives[candidate]; !conflict {
				mappedVol = candidate
				warnings = append(warnings, fmt.Sprintf("目标编排名为 %s（原备份为 %s），已将数据卷 %s 映射恢复到 %s", targetName, sourceName, origVol, mappedVol))
			}
		}
		finalVolArchives[mappedVol] = tarName
	}

	finalVols := make([]string, 0, len(finalVolArchives))
	for v := range finalVolArchives {
		finalVols = append(finalVols, v)
	}
	sort.Strings(finalVols)

	var nonMetaFiles []string
	for _, f := range files {
		if f == backupMetaFile {
			continue
		}
		nonMetaFiles = append(nonMetaFiles, f)
	}
	sort.Strings(nonMetaFiles)

	meta := backupMeta{
		Name:           targetName,
		Files:          nonMetaFiles,
		Volumes:        finalVols,
		VolumeArchives: finalVolArchives,
		HasEnv:         hasEnv,
		ConfigHash:     HashProject(string(cfgRaw), string(envRaw)),
	}
	return meta, warnings, nil
}

func moveDirContents(srcDir, dstDir string) error {
	entries, err := os.ReadDir(srcDir)
	if err != nil {
		return err
	}
	for _, e := range entries {
		if e.IsDir() {
			continue
		}
		src := filepath.Join(srcDir, e.Name())
		dst := filepath.Join(dstDir, e.Name())
		if err := os.Rename(src, dst); err != nil {
			if cerr := copyFile(src, dst); cerr != nil {
				return cerr
			}
			_ = os.Remove(src)
		}
	}
	return nil
}
