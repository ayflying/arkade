package compose

// backup_manage.go 实现编排历史备份的完整生命周期：列表、保留策略裁剪、删除、安全恢复与分片归档下载。
//
// 安全边界：
//   - backupID 仅允许严格白名单字符集（字母数字及 ._-，禁止路径分隔符与 ..），并经 safeJoin 复核越界；
//   - 恢复数据卷默认拒绝在项目运行中直接覆写，必须显式传入 StopBeforeRestore 由 Agent 先停服再解包；
//   - 下载归档在打包时施加 256 MiB 体积上限，并按 256 KiB 分片返回，避免打爆控制通道内存或写队列。

import (
	"archive/tar"
	"compress/gzip"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"

	"arkade/agent/internal/compose/migrate"
)

const (
	// defaultBackupMaxKeep 是单个编排默认保留的历史备份份数（按创建时间保留最新 N 份）。
	defaultBackupMaxKeep = 10
	// defaultBackupChunkBytes 是备份归档单次分片读取大小（256 KiB），留足 Base64 与信封冗余。
	defaultBackupChunkBytes int64 = 256 << 10
	// maxBackupChunkBytes 是允许调用方请求的单片上限（1 MiB）。
	maxBackupChunkBytes int64 = 1 << 20
	// maxBackupArchiveBytes 是单份备份打包下载的体积上限（256 MiB）。
	maxBackupArchiveBytes int64 = 256 << 20
	// backupArchiveCacheTTL 控制下载临时归档的保留时间，避免长期占用磁盘。
	backupArchiveCacheTTL = 30 * time.Minute
)

var backupIDPattern = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]{0,63}$`)

// backupMeta 是备份目录内的结构化元数据（backup.json）。
type backupMeta struct {
	ID             string            `json:"id"`
	Name           string            `json:"name"`
	CreatedAt      int64             `json:"created_at"`
	Files          []string          `json:"files,omitempty"`
	Volumes        []string          `json:"volumes,omitempty"`
	VolumeArchives map[string]string `json:"volume_archives,omitempty"`
	HasEnv         bool              `json:"has_env"`
	ConfigHash     string            `json:"config_hash,omitempty"`
	VolumeFailed   bool              `json:"volume_failed,omitempty"`
}

// BackupRecord 是对外返回的备份摘要记录。
type BackupRecord struct {
	ID           string
	Name         string
	CreatedAt    int64
	SizeBytes    int64
	Files        []string
	Volumes      []string
	HasEnv       bool
	ConfigHash   string
	VolumeFailed bool
}

// BackupRestoreOptions 是恢复历史备份的控制参数。
type BackupRestoreOptions struct {
	RestoreVolumes    bool
	StopBeforeRestore bool
	Confirmation      bool
}

// BackupRestoreResult 是恢复历史备份的返回结果。
type BackupRestoreResult struct {
	Name            string
	BackupID        string
	ConfigHash      string
	Content         string
	EnvContent      string
	RestoredFiles   []string
	RestoredVolumes []string
	Warnings        []string
}

// BackupArchiveChunk 是单次分片下载的结果。
type BackupArchiveChunk struct {
	BackupID   string
	Offset     int64
	TotalBytes int64
	DataBase64 string
	EOF        bool
}

// backupMaxKeep 读取环境变量 BACKUP_MAX_KEEP；未设置或非法时回退默认 10；0 表示不自动裁剪。
func backupMaxKeep() int {
	raw := strings.TrimSpace(os.Getenv("BACKUP_MAX_KEEP"))
	if raw == "" {
		return defaultBackupMaxKeep
	}
	v, err := strconv.Atoi(raw)
	if err != nil || v < 0 {
		return defaultBackupMaxKeep
	}
	return v
}

// ValidateBackupID 校验备份标识是否合法，防止任何路径穿越或符号注入。
func ValidateBackupID(id string) error {
	id = strings.TrimSpace(id)
	if id == "" || strings.Contains(id, "..") || !backupIDPattern.MatchString(id) {
		return fmt.Errorf("非法的备份标识 %q", id)
	}
	return nil
}

// allocateBackupDir 创建唯一的新备份目录；同秒内并发备份自动追加序号避免覆盖。
func (m *Manager) allocateBackupDir(project string, now time.Time) (string, string, error) {
	base, err := m.projectBackupsDir(project)
	if err != nil {
		return "", "", err
	}
	if err := os.MkdirAll(base, 0o755); err != nil {
		return "", "", err
	}
	stamp := now.Format(backupTimestampLayout)
	for i := 0; i < 100; i++ {
		id := stamp
		if i > 0 {
			id = fmt.Sprintf("%s-%d", stamp, i)
		}
		dest, jerr := m.ws.safeJoin(base, id)
		if jerr != nil {
			return "", "", jerr
		}
		err := os.Mkdir(dest, 0o755)
		if err == nil {
			return id, dest, nil
		}
		if !os.IsExist(err) {
			return "", "", err
		}
	}
	return "", "", errors.New("同一秒内备份次数过多，请稍后重试")
}

func (m *Manager) projectBackupsDir(project string) (string, error) {
	n, err := cleanName(project)
	if err != nil {
		return "", err
	}
	return m.ws.safeJoin(m.ws.backupsDir(), n)
}

func (m *Manager) backupDir(project, backupID string) (string, string, error) {
	n, err := cleanName(project)
	if err != nil {
		return "", "", err
	}
	if err := ValidateBackupID(backupID); err != nil {
		return "", "", err
	}
	base, err := m.ws.safeJoin(m.ws.backupsDir(), n)
	if err != nil {
		return "", "", err
	}
	dir, err := m.ws.safeJoin(base, backupID)
	if err != nil {
		return "", "", err
	}
	return n, dir, nil
}

func writeBackupMeta(dir string, meta backupMeta) error {
	raw, err := json.MarshalIndent(meta, "", "  ")
	if err != nil {
		return err
	}
	raw = append(raw, '\n')
	return os.WriteFile(filepath.Join(dir, backupMetaFile), raw, 0o600)
}

// loadBackupRecord 读取单份备份摘要；对缺少 backup.json 的旧版本备份目录自动降级解析。
func loadBackupRecord(project, id, dir string) (BackupRecord, backupMeta, error) {
	files, size, err := collectFiles(dir)
	if err != nil {
		return BackupRecord{}, backupMeta{}, err
	}

	var meta backupMeta
	metaLoaded := false
	if raw, rerr := os.ReadFile(filepath.Join(dir, backupMetaFile)); rerr == nil {
		if jerr := json.Unmarshal(raw, &meta); jerr == nil {
			metaLoaded = true
		}
	}

	if !metaLoaded {
		meta = inferLegacyBackupMeta(project, id, dir, files)
	}
	if meta.ID == "" {
		meta.ID = id
	}
	if meta.Name == "" {
		meta.Name = project
	}
	if meta.CreatedAt == 0 {
		meta.CreatedAt = parseBackupTimestamp(id, dir)
	}
	if len(meta.Volumes) == 0 && len(meta.VolumeArchives) > 0 {
		for vol := range meta.VolumeArchives {
			meta.Volumes = append(meta.Volumes, vol)
		}
		sort.Strings(meta.Volumes)
	}

	rec := BackupRecord{
		ID:           id,
		Name:         project,
		CreatedAt:    meta.CreatedAt,
		SizeBytes:    size,
		Files:        files,
		Volumes:      meta.Volumes,
		HasEnv:       meta.HasEnv,
		ConfigHash:   meta.ConfigHash,
		VolumeFailed: meta.VolumeFailed,
	}
	return rec, meta, nil
}

func inferLegacyBackupMeta(project, id, dir string, files []string) backupMeta {
	meta := backupMeta{
		ID:             id,
		Name:           project,
		CreatedAt:      parseBackupTimestamp(id, dir),
		VolumeArchives: map[string]string{},
	}
	for _, f := range files {
		if f == envFileName {
			meta.HasEnv = true
		}
		if strings.HasPrefix(f, "volume-") && strings.HasSuffix(f, ".tar") {
			vol := strings.TrimSuffix(strings.TrimPrefix(f, "volume-"), ".tar")
			if vol != "" {
				meta.Volumes = append(meta.Volumes, vol)
				meta.VolumeArchives[vol] = f
			}
		}
	}
	sort.Strings(meta.Volumes)
	if cfgRaw, err := os.ReadFile(filepath.Join(dir, composeFileName)); err == nil && len(cfgRaw) > 0 {
		envRaw, _ := os.ReadFile(filepath.Join(dir, envFileName))
		meta.ConfigHash = HashProject(string(cfgRaw), string(envRaw))
	}
	return meta
}

func parseBackupTimestamp(id, dir string) int64 {
	// 支持 "20060102-150405" 以及同秒冲突后缀 "20060102-150405-1"
	candidate := id
	if len(candidate) >= len(backupTimestampLayout) {
		candidate = candidate[:len(backupTimestampLayout)]
	}
	if t, err := time.ParseInLocation(backupTimestampLayout, candidate, time.UTC); err == nil {
		return t.Unix()
	}
	if info, err := os.Stat(dir); err == nil {
		return info.ModTime().UTC().Unix()
	}
	return 0
}

// ListBackups 列出指定编排在 Agent 本机的历史备份（按时间倒序，最新在前）。
func (m *Manager) ListBackups(name string) ([]BackupRecord, error) {
	base, err := m.projectBackupsDir(name)
	if err != nil {
		return nil, err
	}
	n, _ := cleanName(name)
	entries, err := os.ReadDir(base)
	if err != nil {
		if os.IsNotExist(err) {
			return []BackupRecord{}, nil
		}
		return nil, fmt.Errorf("读取备份目录失败: %w", err)
	}

	out := make([]BackupRecord, 0, len(entries))
	for _, e := range entries {
		if !e.IsDir() {
			continue
		}
		id := e.Name()
		if ValidateBackupID(id) != nil {
			continue
		}
		dir, jerr := m.ws.safeJoin(base, id)
		if jerr != nil {
			continue
		}
		rec, _, lerr := loadBackupRecord(n, id, dir)
		if lerr != nil {
			continue
		}
		out = append(out, rec)
	}

	sort.Slice(out, func(i, j int) bool {
		if out[i].CreatedAt != out[j].CreatedAt {
			return out[i].CreatedAt > out[j].CreatedAt
		}
		return out[i].ID > out[j].ID
	})
	return out, nil
}

// PruneBackups 按保留上限裁剪某编排最老的历史备份，返回实际删除的份数。
func (m *Manager) PruneBackups(name string, maxKeep int) (int, error) {
	if maxKeep <= 0 {
		return 0, nil
	}
	list, err := m.ListBackups(name)
	if err != nil || len(list) <= maxKeep {
		return 0, err
	}
	pruned := 0
	for _, item := range list[maxKeep:] {
		if _, dir, derr := m.backupDir(name, item.ID); derr == nil {
			if rmErr := os.RemoveAll(dir); rmErr == nil {
				pruned++
				m.removeArchiveCachesFor(name, item.ID)
			}
		}
	}
	return pruned, nil
}

// DeleteBackup 删除指定的历史备份目录及其下载缓存。
func (m *Manager) DeleteBackup(ctx context.Context, name, backupID string) error {
	n, dir, err := m.backupDir(name, backupID)
	if err != nil {
		return err
	}
	return m.withProject(ctx, n, func() error {
		info, serr := os.Stat(dir)
		if serr != nil {
			if os.IsNotExist(serr) {
				return fmt.Errorf("备份 %s 不存在", backupID)
			}
			return fmt.Errorf("检查备份目录失败: %w", serr)
		}
		if !info.IsDir() {
			return fmt.Errorf("备份 %s 不存在", backupID)
		}
		if err := os.RemoveAll(dir); err != nil {
			return fmt.Errorf("删除备份失败: %w", err)
		}
		m.removeArchiveCachesFor(n, backupID)
		return nil
	})
}

// RestoreBackup 从历史备份恢复编排配置（compose.yml / .env）及可选数据卷。
//
// 安全规则：
//   - 必须显式 Confirmation == true；
//   - 恢复数据卷前若项目存在运行中容器：未勾选 StopBeforeRestore 则直接拒绝，
//     勾选后先执行 compose stop 再通过 migrate.ExtractVolumeFromFile 流式解包；
//   - 编排文件与 .env 通过 Workspace.CommitProject 原子写回。
func (m *Manager) RestoreBackup(ctx context.Context, name, backupID string, opts BackupRestoreOptions) (BackupRestoreResult, error) {
	if !opts.Confirmation {
		return BackupRestoreResult{}, errors.New("恢复备份需要明确确认（confirmation 必须为 true）")
	}
	n, dir, err := m.backupDir(name, backupID)
	if err != nil {
		return BackupRestoreResult{}, err
	}

	var out BackupRestoreResult
	err = m.withProject(ctx, n, func() error {
		if info, serr := os.Stat(dir); serr != nil || !info.IsDir() {
			return fmt.Errorf("备份 %s 不存在", backupID)
		}

		_, meta, lerr := loadBackupRecord(n, backupID, dir)
		if lerr != nil {
			return fmt.Errorf("读取备份元数据失败: %w", lerr)
		}

		cfgBytes, cerr := os.ReadFile(filepath.Join(dir, composeFileName))
		if cerr != nil {
			return fmt.Errorf("备份缺少 %s，无法恢复: %w", composeFileName, cerr)
		}
		content := string(cfgBytes)
		envContent := ""
		if envBytes, eerr := os.ReadFile(filepath.Join(dir, envFileName)); eerr == nil {
			envContent = string(envBytes)
		}

		res := BackupRestoreResult{
			Name:       n,
			BackupID:   backupID,
			Content:    content,
			EnvContent: envContent,
			ConfigHash: HashProject(content, envContent),
		}

		if opts.RestoreVolumes {
			if len(meta.VolumeArchives) == 0 {
				res.Warnings = append(res.Warnings, "该备份未包含任何数据卷归档，仅恢复编排配置")
			} else {
				running, rerr := m.countRunningContainers(ctx, n)
				if rerr != nil {
					return fmt.Errorf("恢复数据卷前检测容器运行状态失败: %w", rerr)
				}
				if running > 0 {
					if !opts.StopBeforeRestore {
						return fmt.Errorf("编排 %s 当前有 %d 个运行中的容器，恢复数据卷可能损坏正在写入的数据；请先停止编排或勾选「恢复前自动停止」", n, running)
					}
					if serr := m.stopProjectLocked(ctx, n); serr != nil {
						return fmt.Errorf("恢复数据卷前停止编排失败: %w", serr)
					}
					res.Warnings = append(res.Warnings, "恢复数据卷前已自动停止编排容器，请在确认无误后手动启动")
				}

				helperImg := ""
				if m.helperImageResolver != nil {
					img, ierr := m.helperImageResolver(ctx)
					if ierr != nil {
						return fmt.Errorf("解析卷恢复辅助镜像失败: %w", ierr)
					}
					helperImg = img
				}
				engine := m.MigrationEngine()

				vols := make([]string, 0, len(meta.VolumeArchives))
				for vol := range meta.VolumeArchives {
					vols = append(vols, vol)
				}
				sort.Strings(vols)
				for _, vol := range vols {
					tarName := meta.VolumeArchives[vol]
					if strings.Contains(tarName, "/") || strings.Contains(tarName, "\\") || strings.Contains(tarName, "..") {
						return fmt.Errorf("非法的卷归档文件名 %q", tarName)
					}
					tarPath, jerr := m.ws.safeJoin(dir, tarName)
					if jerr != nil {
						return jerr
					}
					if _, serr := os.Stat(tarPath); serr != nil {
						return fmt.Errorf("卷 %s 的备份文件 %s 缺失", vol, tarName)
					}
					if xerr := migrate.ExtractVolumeFromFile(ctx, engine, helperImg, vol, tarPath); xerr != nil {
						return fmt.Errorf("恢复数据卷 %s 失败: %w", vol, xerr)
					}
					res.RestoredVolumes = append(res.RestoredVolumes, vol)
				}
			}
		}

		// 原子写回 compose.yml 与 .env。
		if _, _, werr := m.ws.CommitProject(n, content, envContent); werr != nil {
			return fmt.Errorf("写回编排配置失败: %w", werr)
		}
		res.RestoredFiles = append(res.RestoredFiles, composeFileName)
		if envContent != "" {
			res.RestoredFiles = append(res.RestoredFiles, envFileName)
		}

		// 将备份目录里其余非元数据的附加文件（如 override 配置）也一并恢复。
		projectDir, _ := m.ws.ProjectDir(n)
		entries, _ := os.ReadDir(dir)
		for _, e := range entries {
			if e.IsDir() {
				continue
			}
			fname := e.Name()
			if fname == composeFileName || fname == envFileName || fname == backupManifestFile || fname == backupMetaFile {
				continue
			}
			if strings.HasPrefix(fname, "volume-") && strings.HasSuffix(fname, ".tar") {
				continue
			}
			if cerr := copyFile(filepath.Join(dir, fname), filepath.Join(projectDir, fname)); cerr != nil {
				res.Warnings = append(res.Warnings, fmt.Sprintf("附加文件 %s 恢复失败: %v", fname, cerr))
				continue
			}
			res.RestoredFiles = append(res.RestoredFiles, fname)
		}
		sort.Strings(res.RestoredFiles)
		out = res
		return nil
	})
	if err != nil {
		return BackupRestoreResult{}, err
	}
	return out, nil
}

func (m *Manager) countRunningContainers(ctx context.Context, name string) (int, error) {
	if m.runningCountOverride != nil {
		return m.runningCountOverride(ctx, name)
	}
	if !m.ws.Exists(name) {
		return 0, nil
	}
	cfgPath, err := m.ws.ComposePath(name)
	if err != nil {
		return 0, err
	}
	ps := ProjectStatus{Services: servicesFromConfig(cfgPath)}
	m.fillStatus(ctx, name, cfgPath, &ps)
	return ps.Running, nil
}

func (m *Manager) stopProjectLocked(ctx context.Context, name string) error {
	if m.stopOverride != nil {
		return m.stopOverride(ctx, name)
	}
	res := m.run(ctx, name, TimeoutLong, "stop")
	if res.ExitCode != 0 {
		return fmt.Errorf("compose stop 退出码 %d: %s", res.ExitCode, truncate(res.Output))
	}
	return nil
}

// ReadBackupArchiveChunk 将指定备份目录打包为 .tar.gz（带缓存与体积限制），并返回指定偏移量的一片数据。
func (m *Manager) ReadBackupArchiveChunk(name, backupID string, offset, maxBytes int64) (BackupArchiveChunk, error) {
	if offset < 0 {
		return BackupArchiveChunk{}, errors.New("offset 不能为负数")
	}
	n, dir, err := m.backupDir(name, backupID)
	if err != nil {
		return BackupArchiveChunk{}, err
	}
	info, serr := os.Stat(dir)
	if serr != nil || !info.IsDir() {
		return BackupArchiveChunk{}, fmt.Errorf("备份 %s 不存在", backupID)
	}

	if maxBytes <= 0 {
		maxBytes = defaultBackupChunkBytes
	}
	if maxBytes > maxBackupChunkBytes {
		maxBytes = maxBackupChunkBytes
	}

	archivePath, total, err := m.ensureBackupArchive(n, backupID, dir, info.ModTime().UnixNano())
	if err != nil {
		return BackupArchiveChunk{}, err
	}
	if offset > total {
		return BackupArchiveChunk{}, fmt.Errorf("offset(%d) 超出归档大小(%d)", offset, total)
	}

	f, err := os.Open(archivePath)
	if err != nil {
		return BackupArchiveChunk{}, fmt.Errorf("打开备份归档失败: %w", err)
	}
	defer func() { _ = f.Close() }()

	if _, err := f.Seek(offset, io.SeekStart); err != nil {
		return BackupArchiveChunk{}, fmt.Errorf("定位备份归档失败: %w", err)
	}
	buf := make([]byte, maxBytes)
	nr, rerr := io.ReadFull(f, buf)
	if rerr != nil && !errors.Is(rerr, io.EOF) && !errors.Is(rerr, io.ErrUnexpectedEOF) {
		return BackupArchiveChunk{}, fmt.Errorf("读取备份归档失败: %w", rerr)
	}
	buf = buf[:nr]
	eof := offset+int64(nr) >= total
	return BackupArchiveChunk{
		BackupID:   backupID,
		Offset:     offset,
		TotalBytes: total,
		DataBase64: base64.StdEncoding.EncodeToString(buf),
		EOF:        eof,
	}, nil
}

func (m *Manager) archiveCacheDir() string {
	return filepath.Join(m.ws.backupsDir(), ".archives")
}

func (m *Manager) removeArchiveCachesFor(project, backupID string) {
	cacheDir := m.archiveCacheDir()
	entries, err := os.ReadDir(cacheDir)
	if err != nil {
		return
	}
	prefix := fmt.Sprintf("%s-%s-", project, backupID)
	for _, e := range entries {
		if strings.HasPrefix(e.Name(), prefix) {
			_ = os.Remove(filepath.Join(cacheDir, e.Name()))
		}
	}
}

func (m *Manager) ensureBackupArchive(project, backupID, srcDir string, mtimeNano int64) (string, int64, error) {
	cacheDir := m.archiveCacheDir()
	if err := os.MkdirAll(cacheDir, 0o700); err != nil {
		return "", 0, fmt.Errorf("创建备份下载缓存目录失败: %w", err)
	}
	m.sweepExpiredArchiveCaches(cacheDir)

	target := filepath.Join(cacheDir, fmt.Sprintf("%s-%s-%d.tar.gz", project, backupID, mtimeNano))
	if info, err := os.Stat(target); err == nil && !info.IsDir() {
		return target, info.Size(), nil
	}

	tmp := commitTempName(target)
	f, err := os.OpenFile(tmp, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return "", 0, fmt.Errorf("创建备份归档失败: %w", err)
	}
	lw := &boundedWriter{dst: f, limit: maxBackupArchiveBytes}
	gz := gzip.NewWriter(lw)
	tw := tar.NewWriter(gz)

	packErr := packBackupDirToTar(tw, srcDir, project+"-"+backupID)
	twErr := tw.Close()
	gzErr := gz.Close()
	closeErr := f.Close()

	if packErr != nil || twErr != nil || gzErr != nil || closeErr != nil {
		_ = os.Remove(tmp)
		if lw.exceeded {
			return "", 0, fmt.Errorf("备份归档超过 %d MiB 下载上限，请在服务器本机备份目录直接提取", maxBackupArchiveBytes>>20)
		}
		for _, e := range []error{packErr, twErr, gzErr, closeErr} {
			if e != nil {
				return "", 0, fmt.Errorf("打包备份归档失败: %w", e)
			}
		}
	}
	if err := os.Rename(tmp, target); err != nil {
		_ = os.Remove(tmp)
		return "", 0, fmt.Errorf("落盘备份归档失败: %w", err)
	}
	info, err := os.Stat(target)
	if err != nil {
		return "", 0, err
	}
	return target, info.Size(), nil
}

func (m *Manager) sweepExpiredArchiveCaches(cacheDir string) {
	entries, err := os.ReadDir(cacheDir)
	if err != nil {
		return
	}
	cutoff := time.Now().Add(-backupArchiveCacheTTL)
	for _, e := range entries {
		if e.IsDir() {
			continue
		}
		if info, ierr := e.Info(); ierr == nil && info.ModTime().Before(cutoff) {
			_ = os.Remove(filepath.Join(cacheDir, e.Name()))
		}
	}
}

func packBackupDirToTar(tw *tar.Writer, srcDir, rootPrefix string) error {
	entries, err := os.ReadDir(srcDir)
	if err != nil {
		return err
	}
	sort.Slice(entries, func(i, j int) bool { return entries[i].Name() < entries[j].Name() })
	for _, e := range entries {
		if e.IsDir() {
			continue
		}
		full := filepath.Join(srcDir, e.Name())
		info, ierr := e.Info()
		if ierr != nil {
			return ierr
		}
		hdr := &tar.Header{
			Name:    rootPrefix + "/" + e.Name(),
			Mode:    int64(info.Mode().Perm()),
			Size:    info.Size(),
			ModTime: info.ModTime(),
		}
		if err := tw.WriteHeader(hdr); err != nil {
			return err
		}
		in, oerr := os.Open(full)
		if oerr != nil {
			return oerr
		}
		_, cerr := io.Copy(tw, in)
		_ = in.Close()
		if cerr != nil {
			return cerr
		}
	}
	return nil
}

type boundedWriter struct {
	dst      io.Writer
	limit    int64
	written  int64
	exceeded bool
}

func (w *boundedWriter) Write(p []byte) (int, error) {
	if w.written+int64(len(p)) > w.limit {
		w.exceeded = true
		return 0, errors.New("超出备份归档大小上限")
	}
	n, err := w.dst.Write(p)
	w.written += int64(n)
	return n, err
}
