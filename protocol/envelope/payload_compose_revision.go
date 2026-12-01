package envelope

// payload_compose_revision.go 定义读取 Agent 工作区当前编排配置的协议载荷（用于漂移 Diff 对比与显式接管同步）。

// ComposeConfigReadPayload 是 compose.config.read 的请求载荷。
type ComposeConfigReadPayload struct {
	Name string `json:"name"`
}

// ComposeConfigReadResult 是 compose.config.read 的应答载荷。
type ComposeConfigReadResult struct {
	Name       string `json:"name"`
	Exists     bool   `json:"exists"`
	Content    string `json:"content"`
	EnvContent string `json:"env_content,omitempty"`
	HasEnv     bool   `json:"has_env"`
	ConfigHash string `json:"config_hash,omitempty"`
	UpdatedAt  int64  `json:"updated_at,omitempty"`
}
