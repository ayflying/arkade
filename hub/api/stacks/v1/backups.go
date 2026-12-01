package v1

import "github.com/gogf/gf/v2/frame/g"

// BackupsReq 列出编排的历史备份。
type BackupsReq struct {
	g.Meta  `path:"/api/agents/{agentID}/stacks/{name}/backups" method:"get"`
	AgentID string `json:"-" in:"path" name:"agentID"`
	Name    string `json:"-" in:"path" name:"name"`
}

// BackupItemView 是单份历史备份的前端展示视图。
type BackupItemView struct {
	ID           string   `json:"id"`
	Name         string   `json:"name"`
	CreatedAt    int64    `json:"created_at"`
	SizeBytes    int64    `json:"size_bytes"`
	Files        []string `json:"files"`
	Volumes      []string `json:"volumes"`
	HasEnv       bool     `json:"has_env"`
	ConfigHash   string   `json:"config_hash,omitempty"`
	VolumeFailed bool     `json:"volume_failed,omitempty"`
}

// BackupsRes 是历史备份列表响应。
type BackupsRes struct {
	Name    string           `json:"name"`
	Backups []BackupItemView `json:"backups"`
}

// BackupDownloadReq 下载指定历史备份的 .tar.gz 归档（需要 manage 权限，因归档含 .env）。
type BackupDownloadReq struct {
	g.Meta   `path:"/api/agents/{agentID}/stacks/{name}/backups/{backupID}/download" method:"get"`
	AgentID  string `json:"-" in:"path" name:"agentID"`
	Name     string `json:"-" in:"path" name:"name"`
	BackupID string `json:"-" in:"path" name:"backupID"`
}

type BackupDownloadRes struct{}

// BackupRestoreReq 从历史备份恢复编排配置（及可选数据卷）。
type BackupRestoreReq struct {
	g.Meta   `path:"/api/agents/{agentID}/stacks/{name}/backups/{backupID}/restore" method:"post"`
	AgentID  string `json:"-" in:"path" name:"agentID"`
	Name     string `json:"-" in:"path" name:"name"`
	BackupID string `json:"-" in:"path" name:"backupID"`
}

// BackupRestoreInput 是恢复备份的 JSON 请求体。
type BackupRestoreInput struct {
	RestoreVolumes    bool `json:"restore_volumes"`
	StopBeforeRestore bool `json:"stop_before_restore"`
	Confirmation      bool `json:"confirmation"`
}

// BackupRestoreRes 是恢复备份的结果响应。
type BackupRestoreRes struct {
	Name            string   `json:"name"`
	BackupID        string   `json:"backup_id"`
	ConfigHash      string   `json:"config_hash"`
	Version         int64    `json:"version,omitempty"`
	HubSynced       bool     `json:"hub_synced"`
	RestoredFiles   []string `json:"restored_files"`
	RestoredVolumes []string `json:"restored_volumes"`
	Warnings        []string `json:"warnings,omitempty"`
}

// BackupDeleteReq 删除指定的历史备份。
type BackupDeleteReq struct {
	g.Meta   `path:"/api/agents/{agentID}/stacks/{name}/backups/{backupID}" method:"delete"`
	AgentID  string `json:"-" in:"path" name:"agentID"`
	Name     string `json:"-" in:"path" name:"name"`
	BackupID string `json:"-" in:"path" name:"backupID"`
}

// BackupDeleteRes 是删除备份的响应。
type BackupDeleteRes struct {
	Name     string `json:"name"`
	BackupID string `json:"backup_id"`
	Deleted  bool   `json:"deleted"`
}
