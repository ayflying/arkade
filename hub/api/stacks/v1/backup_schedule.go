package v1

import "github.com/gogf/gf/v2/frame/g"

// BackupScheduleGetReq 查询指定编排的定时备份策略。
type BackupScheduleGetReq struct {
	g.Meta  `path:"/api/agents/{agentID}/stacks/{name}/backup-schedule" method:"get"`
	AgentID string `json:"-" in:"path" name:"agentID"`
	Name    string `json:"-" in:"path" name:"name"`
}

// BackupSchedulePutReq 新增或更新指定编排的定时备份策略。
type BackupSchedulePutReq struct {
	g.Meta  `path:"/api/agents/{agentID}/stacks/{name}/backup-schedule" method:"put"`
	AgentID string `json:"-" in:"path" name:"agentID"`
	Name    string `json:"-" in:"path" name:"name"`
}

// BackupScheduleDeleteReq 删除指定编排的定时备份策略。
type BackupScheduleDeleteReq struct {
	g.Meta  `path:"/api/agents/{agentID}/stacks/{name}/backup-schedule" method:"delete"`
	AgentID string `json:"-" in:"path" name:"agentID"`
	Name    string `json:"-" in:"path" name:"name"`
}

// BackupSchedulePreviewReq 预览指定 Cron 表达式在 Hub 服务器时区下的未来执行时间。
type BackupSchedulePreviewReq struct {
	g.Meta   `path:"/api/agents/{agentID}/stacks/{name}/backup-schedule/preview" method:"get"`
	AgentID  string `json:"-" in:"path" name:"agentID"`
	Name     string `json:"-" in:"path" name:"name"`
	CronExpr string `json:"-" in:"query" name:"cron_expr"`
	Count    int    `json:"-" in:"query" name:"count"`
}

// BackupSchedulePreviewRes 是定时备份执行时间预览响应。
type BackupSchedulePreviewRes struct {
	Valid               bool    `json:"valid"`
	Error               string  `json:"error,omitempty"`
	CronExpr            string  `json:"cron_expr"`
	ServerTimezone      string  `json:"server_timezone"`
	ServerOffsetSeconds int     `json:"server_offset_seconds"`
	UpcomingRuns        []int64 `json:"upcoming_runs"`
}

// BackupScheduleInput 是保存定时备份策略的 JSON 请求体。
type BackupScheduleInput struct {
	Enabled        bool   `json:"enabled"`
	CronExpr       string `json:"cron_expr"`
	IncludeVolumes bool   `json:"include_volumes"`
}

// BackupScheduleRes 是定时备份策略的视图响应。
type BackupScheduleRes struct {
	Configured          bool   `json:"configured"`
	Enabled             bool   `json:"enabled"`
	CronExpr            string `json:"cron_expr"`
	IncludeVolumes      bool   `json:"include_volumes"`
	LastRunAt           int64  `json:"last_run_at"`
	LastStatus          string `json:"last_status"`
	LastError           string `json:"last_error,omitempty"`
	NextRunAt           int64  `json:"next_run_at"`
	UpdatedAt           int64  `json:"updated_at"`
	ServerTimezone      string `json:"server_timezone"`
	ServerOffsetSeconds int    `json:"server_offset_seconds"`
}

// BackupScheduleDeleteRes 是删除定时备份策略的响应。
type BackupScheduleDeleteRes struct {
	Deleted bool `json:"deleted"`
}
