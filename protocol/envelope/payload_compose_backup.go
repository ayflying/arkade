package envelope

// payload_compose_backup.go 定义编排历史备份生命周期管理（列表/删除/恢复/分片下载）的协议载荷。
//
// 所有载荷均走控制通道信令传输：
//   - 列表与删除只传元数据；
//   - 备份下载使用小分片（单片 256 KiB Base64）流式透传，绝不一次性把整包塞入单条 WebSocket 帧；
//   - 恢复由 Agent 原子落盘并回传恢复后的 compose.yml / .env / 哈希，供 Hub 同步数据库。

// ComposeBackupRecord 描述 Agent 本机的一份编排历史备份。
type ComposeBackupRecord struct {
	ID           string   `json:"id"`
	Name         string   `json:"name"`
	CreatedAt    int64    `json:"created_at"`
	SizeBytes    int64    `json:"size_bytes"`
	Files        []string `json:"files,omitempty"`
	Volumes      []string `json:"volumes,omitempty"`
	HasEnv       bool     `json:"has_env"`
	ConfigHash   string   `json:"config_hash,omitempty"`
	VolumeFailed bool     `json:"volume_failed,omitempty"`
}

// ComposeBackupListPayload 是 compose.backup.list 的请求载荷。
type ComposeBackupListPayload struct {
	Name string `json:"name"`
}

// ComposeBackupListResult 是 compose.backup.list 的应答载荷。
type ComposeBackupListResult struct {
	Name    string                `json:"name"`
	Backups []ComposeBackupRecord `json:"backups"`
}

// ComposeBackupDeletePayload 是 compose.backup.delete 的请求载荷。
type ComposeBackupDeletePayload struct {
	Name     string `json:"name"`
	BackupID string `json:"backup_id"`
}

// ComposeBackupDeleteResult 是 compose.backup.delete 的应答载荷。
type ComposeBackupDeleteResult struct {
	Name     string `json:"name"`
	BackupID string `json:"backup_id"`
	Deleted  bool   `json:"deleted"`
}

// ComposeBackupRestorePayload 是 compose.backup.restore 的请求载荷。
type ComposeBackupRestorePayload struct {
	Name              string `json:"name"`
	BackupID          string `json:"backup_id"`
	RestoreVolumes    bool   `json:"restore_volumes,omitempty"`
	StopBeforeRestore bool   `json:"stop_before_restore,omitempty"`
	// Confirmation 必须为 true，防止调用方误触发覆盖写回。
	Confirmation bool `json:"confirmation"`
}

// ComposeBackupRestoreResult 是 compose.backup.restore 的应答载荷。
type ComposeBackupRestoreResult struct {
	Name            string   `json:"name"`
	BackupID        string   `json:"backup_id"`
	ConfigHash      string   `json:"config_hash"`
	Content         string   `json:"content"`
	EnvContent      string   `json:"env_content,omitempty"`
	RestoredFiles   []string `json:"restored_files,omitempty"`
	RestoredVolumes []string `json:"restored_volumes,omitempty"`
	Warnings        []string `json:"warnings,omitempty"`
}

// ComposeBackupArchiveChunkPayload 是 compose.backup.archive 的分片下载请求载荷。
type ComposeBackupArchiveChunkPayload struct {
	Name     string `json:"name"`
	BackupID string `json:"backup_id"`
	Offset   int64  `json:"offset"`
	MaxBytes int64  `json:"max_bytes,omitempty"`
}

// ComposeBackupArchiveChunkResult 是 compose.backup.archive 的分片下载应答载荷。
type ComposeBackupArchiveChunkResult struct {
	BackupID   string `json:"backup_id"`
	Offset     int64  `json:"offset"`
	TotalBytes int64  `json:"total_bytes"`
	DataBase64 string `json:"data_base64"`
	EOF        bool   `json:"eof"`
}

// ComposeBackupImportInitPayload 是 compose.backup.import.init 的请求载荷。
type ComposeBackupImportInitPayload struct {
	Name       string `json:"name"`
	TotalBytes int64  `json:"total_bytes"`
}

// ComposeBackupImportInitResult 是 compose.backup.import.init 的应答载荷。
type ComposeBackupImportInitResult struct {
	ImportID      string `json:"import_id"`
	Name          string `json:"name"`
	TotalBytes    int64  `json:"total_bytes"`
	MaxChunkBytes int64  `json:"max_chunk_bytes"`
}

// ComposeBackupImportChunkPayload 是 compose.backup.import.chunk 的分片写入载荷。
type ComposeBackupImportChunkPayload struct {
	ImportID   string `json:"import_id"`
	Offset     int64  `json:"offset"`
	DataBase64 string `json:"data_base64"`
}

// ComposeBackupImportChunkResult 是 compose.backup.import.chunk 的应答载荷。
type ComposeBackupImportChunkResult struct {
	ImportID      string `json:"import_id"`
	ReceivedBytes int64  `json:"received_bytes"`
}

// ComposeBackupImportCommitPayload 是 compose.backup.import.commit 的提交解包/恢复载荷。
type ComposeBackupImportCommitPayload struct {
	ImportID          string `json:"import_id"`
	Name              string `json:"name"`
	RestoreNow        bool   `json:"restore_now"`
	RestoreVolumes    bool   `json:"restore_volumes,omitempty"`
	StopBeforeRestore bool   `json:"stop_before_restore,omitempty"`
	Confirmation      bool   `json:"confirmation,omitempty"`
}

// ComposeBackupImportCommitResult 是 compose.backup.import.commit 的应答载荷。
type ComposeBackupImportCommitResult struct {
	Name            string              `json:"name"`
	Backup          ComposeBackupRecord `json:"backup"`
	Restored        bool                `json:"restored"`
	ConfigHash      string              `json:"config_hash,omitempty"`
	Content         string              `json:"content,omitempty"`
	EnvContent      string              `json:"env_content,omitempty"`
	RestoredFiles   []string            `json:"restored_files,omitempty"`
	RestoredVolumes []string            `json:"restored_volumes,omitempty"`
	Warnings        []string            `json:"warnings,omitempty"`
}

// ComposeBackupImportAbortPayload 是 compose.backup.import.abort 的清理载荷。
type ComposeBackupImportAbortPayload struct {
	ImportID string `json:"import_id"`
}

// ComposeBackupImportAbortResult 是 compose.backup.import.abort 的应答载荷。
type ComposeBackupImportAbortResult struct {
	ImportID string `json:"import_id"`
	Aborted  bool   `json:"aborted"`
}
