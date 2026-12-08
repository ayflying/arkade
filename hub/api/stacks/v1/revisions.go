package v1

import "github.com/gogf/gf/v2/frame/g"

// DiffLineView 描述统一 Diff 中的一行。
type DiffLineView struct {
	Kind    string `json:"kind"` // context | add | remove
	OldLine int    `json:"old_line,omitempty"`
	NewLine int    `json:"new_line,omitempty"`
	Text    string `json:"text"`
}

// TextDiffView 是两份文本的对比结果。
type TextDiffView struct {
	Changed      bool           `json:"changed"`
	AddedLines   int            `json:"added_lines"`
	RemovedLines int            `json:"removed_lines"`
	Truncated    bool           `json:"truncated,omitempty"`
	Lines        []DiffLineView `json:"lines"`
}

// EnvDiffItemView 描述单个环境变量键的差异。
type EnvDiffItemView struct {
	Key        string `json:"key"`
	Status     string `json:"status"` // added | removed | changed
	OldPreview string `json:"old_preview,omitempty"`
	NewPreview string `json:"new_preview,omitempty"`
}

// EnvDiffView 是两份 .env 的键级对比摘要。
type EnvDiffView struct {
	Changed bool              `json:"changed"`
	Items   []EnvDiffItemView `json:"items"`
}

// DriftDiffReq 对比 Hub 当前记录与 Agent 本机实时落盘配置。
type DriftDiffReq struct {
	g.Meta  `path:"/api/agents/{agentID}/stacks/{name}/drift-diff" method:"get"`
	AgentID string `json:"-" in:"path" name:"agentID"`
	Name    string `json:"-" in:"path" name:"name"`
}

// DriftDiffRes 返回两端完整内容与结构化 Diff（仅管理权限可见，禁止缓存）。
type DriftDiffRes struct {
	Name          string       `json:"name"`
	InSync        bool         `json:"in_sync"`
	LiveExists    bool         `json:"live_exists"`
	HubVersion    int64        `json:"hub_version"`
	HubHash       string       `json:"hub_hash"`
	LiveHash      string       `json:"live_hash"`
	HubHasEnv     bool         `json:"hub_has_env"`
	LiveHasEnv    bool         `json:"live_has_env"`
	LiveUpdatedAt int64        `json:"live_updated_at,omitempty"`
	ComposeDiff   TextDiffView `json:"compose_diff"`
	EnvDiff       EnvDiffView  `json:"env_diff"`
}

// DriftResolveReq 显式解决配置漂移（二选一，绝不自动合并）。
type DriftResolveReq struct {
	g.Meta  `path:"/api/agents/{agentID}/stacks/{name}/drift-resolve" method:"post"`
	AgentID string `json:"-" in:"path" name:"agentID"`
	Name    string `json:"-" in:"path" name:"name"`
}

// DriftResolveInput 指定漂移解决策略：adopt_live（以服务器为准同步到 Hub）或 push_hub（以 Hub 为准覆盖服务器并部署）。
type DriftResolveInput struct {
	Strategy string `json:"strategy"`
	Version  int64  `json:"version"`
}

// DriftResolveRes 返回漂移解决结果。
type DriftResolveRes struct {
	Name       string `json:"name"`
	Strategy   string `json:"strategy"`
	Version    int64  `json:"version"`
	ConfigHash string `json:"config_hash"`
	SyncOK     bool   `json:"sync_ok"`
	SyncHint   string `json:"sync_hint,omitempty"`
}

// RevisionsReq 列出编排最近的配置历史版本（最多 20 版）。
type RevisionsReq struct {
	g.Meta  `path:"/api/agents/{agentID}/stacks/{name}/revisions" method:"get"`
	AgentID string `json:"-" in:"path" name:"agentID"`
	Name    string `json:"-" in:"path" name:"name"`
}

// RevisionSummaryView 是单个历史版本的列表摘要（不含大正文与密钥）。
type RevisionSummaryView struct {
	Version    int64  `json:"version"`
	ConfigHash string `json:"config_hash"`
	Source     string `json:"source"`
	Note       string `json:"note,omitempty"`
	HasEnv     bool   `json:"has_env"`
	CreatedAt  int64  `json:"created_at"`
	IsCurrent  bool   `json:"is_current"`
}

// RevisionsRes 返回历史版本列表。
type RevisionsRes struct {
	Name           string                `json:"name"`
	CurrentVersion int64                 `json:"current_version"`
	ActiveVersion  int64                 `json:"active_version,omitempty"`
	Revisions      []RevisionSummaryView `json:"revisions"`
}

// RevisionDetailReq 查看某历史版本内容及与当前版本的对比 Diff。
type RevisionDetailReq struct {
	g.Meta          `path:"/api/agents/{agentID}/stacks/{name}/revisions/{revisionVersion}" method:"get"`
	AgentID         string `json:"-" in:"path" name:"agentID"`
	Name            string `json:"-" in:"path" name:"name"`
	RevisionVersion string `json:"-" in:"path" name:"revisionVersion"`
}

// RevisionDetailRes 返回历史版本详情及与当前 Hub 版本的 Diff。
type RevisionDetailRes struct {
	Name               string       `json:"name"`
	Version            int64        `json:"version"`
	CurrentVersion     int64        `json:"current_version"`
	ActiveVersion      int64        `json:"active_version,omitempty"`
	ConfigHash         string       `json:"config_hash"`
	Source             string              `json:"source"`
	Note               string              `json:"note,omitempty"`
	HasEnv             bool                `json:"has_env"`
	CreatedAt          int64               `json:"created_at"`
	Content            string       `json:"content"`
	ComposeDiffCurrent TextDiffView `json:"compose_diff_current"`
	EnvDiffCurrent     EnvDiffView  `json:"env_diff_current"`
}

// RevisionRollbackReq 将编排配置回滚到指定历史版本（将当前标记切回目标历史版本，不新建重复快照）。
type RevisionRollbackReq struct {
	g.Meta          `path:"/api/agents/{agentID}/stacks/{name}/revisions/{revisionVersion}/rollback" method:"post"`
	AgentID         string `json:"-" in:"path" name:"agentID"`
	Name            string `json:"-" in:"path" name:"name"`
	RevisionVersion string `json:"-" in:"path" name:"revisionVersion"`
}

// RevisionRollbackInput 是回滚请求体。
type RevisionRollbackInput struct {
	CurrentVersion int64 `json:"current_version"`
	Deploy         bool  `json:"deploy"`
}

// RevisionRollbackRes 是回滚响应。
type RevisionRollbackRes struct {
	Name          string `json:"name"`
	FromVersion   int64  `json:"from_version"`
	TargetVersion int64  `json:"target_version"`
	NewVersion    int64  `json:"new_version"`
	ActiveVersion int64  `json:"active_version,omitempty"`
	ConfigHash    string `json:"config_hash"`
	Deployed      bool   `json:"deployed"`
	SyncOK        bool   `json:"sync_ok"`
	SyncHint      string `json:"sync_hint,omitempty"`
}
