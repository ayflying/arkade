package envelope

// payload_registry_auth.go 定义 Hub 按次下发给 Agent 的镜像仓库短期认证凭据。
//
// 安全边界（02 规格第 5 节）：
//   - Agent 不持久化保存任何仓库密码或令牌；
//   - 凭据仅在当次请求生命周期内于内存透传（独立拉取走 X-Registry-Auth，
//     Compose 拉取/部署走临时 0700 DOCKER_CONFIG 目录并在命令结束后立即删除）；
//   - 凭据绝不写入审计日志、任务事件流、应用日志或宿主机 ~/.docker/config.json。

// RegistryAuth 表示单个镜像仓库的一次性认证凭据。
type RegistryAuth struct {
	// ServerAddress 是仓库主机地址（如 registry.example.com、ghcr.io、index.docker.io）。
	ServerAddress string `json:"server_address"`
	// Username 是仓库账号（令牌模式可为固定用户名或 token 账号）。
	Username string `json:"username,omitempty"`
	// Password 是仓库密码或访问令牌，仅在本次受控通道中一次性下发。
	Password string `json:"password,omitempty"`
}
