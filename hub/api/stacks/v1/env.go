package v1

import "github.com/gogf/gf/v2/frame/g"

type GetEnvReq struct {
	g.Meta  `path:"/api/agents/{agentID}/stacks/{name}/env" method:"get"`
	AgentID string `in:"path" json:"agentID"`
	Name    string `in:"path" json:"name"`
}

type GetEnvRes struct {
	Version int64    `json:"version"`
	HasEnv  bool     `json:"has_env"`
	Keys    []string `json:"keys"`
}

type PatchEnvReq struct {
	g.Meta  `path:"/api/agents/{agentID}/stacks/{name}/env" method:"patch"`
	AgentID string `in:"path" json:"agentID"`
	Name    string `in:"path" json:"name"`
}

type PatchEnvInput struct {
	Version int64             `json:"version"`
	Updates map[string]string `json:"updates,omitempty"`
	Deletes []string          `json:"deletes,omitempty"`
}

type PatchEnvRes struct {
	Version     int64    `json:"version"`
	ChangedKeys []string `json:"changed_keys"`
	DeletedKeys []string `json:"deleted_keys"`
}

type ReplaceEnvReq struct {
	g.Meta  `path:"/api/agents/{agentID}/stacks/{name}/env" method:"put"`
	AgentID string `in:"path" json:"agentID"`
	Name    string `in:"path" json:"name"`
}

type ReplaceEnvInput struct {
	Version    int64   `json:"version"`
	EnvContent *string `json:"env_content"`
}

type ReplaceEnvRes struct {
	Version int64    `json:"version"`
	HasEnv  bool     `json:"has_env"`
	Keys    []string `json:"keys"`
}
