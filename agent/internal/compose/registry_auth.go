package compose

// registry_auth.go 为 Compose 子进程（pull / up / rebuild / deploy）提供一次性临时认证目录。
//
// 安全设计（02 规格第 5 节）：
//   - 不写入宿主机 ~/.docker/config.json，不落盘到持久化工作区；
//   - 仅在当次子进程执行前创建 0700 临时目录并写入 0600 config.json，
//     通过环境变量 DOCKER_CONFIG 注入子进程，命令返回后 defer 立即 os.RemoveAll 销毁；
//   - 绝不将任何账号/密码写入日志或任务事件流。

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
)

// RegistryAuth 表示单个镜像仓库的一次性凭据。
type RegistryAuth struct {
	ServerAddress string
	Username      string
	Password      string
}

type registryAuthsKey struct{}

// WithRegistryAuths 将本次操作所需的镜像仓库凭据附着到上下文中。
func WithRegistryAuths(ctx context.Context, auths []RegistryAuth) context.Context {
	if len(auths) == 0 {
		return ctx
	}
	copied := make([]RegistryAuth, 0, len(auths))
	for _, a := range auths {
		addr := strings.TrimSpace(a.ServerAddress)
		if addr == "" || (a.Username == "" && a.Password == "") {
			continue
		}
		copied = append(copied, RegistryAuth{
			ServerAddress: addr,
			Username:      a.Username,
			Password:      a.Password,
		})
	}
	if len(copied) == 0 {
		return ctx
	}
	return context.WithValue(ctx, registryAuthsKey{}, copied)
}

// registryAuthsFrom 从上下文提取一次性仓库凭据。
func registryAuthsFrom(ctx context.Context) []RegistryAuth {
	if ctx == nil {
		return nil
	}
	v, _ := ctx.Value(registryAuthsKey{}).([]RegistryAuth)
	return v
}

// normalizeDockerConfigKey 将仓库主机规范化为 Docker/Podman config.json 识别的键。
// Docker CLI 查找 Docker Hub 凭据时使用固定键 "https://index.docker.io/v1/"。
func normalizeDockerConfigKey(server string) string {
	s := strings.TrimSpace(server)
	s = strings.TrimPrefix(s, "https://")
	s = strings.TrimPrefix(s, "http://")
	s = strings.TrimSuffix(s, "/")
	switch strings.ToLower(s) {
	case "docker.io", "index.docker.io", "registry-1.docker.io", "index.docker.io/v1":
		return "https://index.docker.io/v1/"
	default:
		return s
	}
}

// prepareTempDockerConfig 创建仅当次子进程可见的 0700 DOCKER_CONFIG 临时目录。
// 调用方必须在子进程结束后立即调用 cleanup() 删除目录。
func prepareTempDockerConfig(auths []RegistryAuth) (dir string, cleanup func(), err error) {
	if len(auths) == 0 {
		return "", func() {}, nil
	}
	type authEntry struct {
		Auth string `json:"auth"`
	}
	payload := struct {
		Auths map[string]authEntry `json:"auths"`
	}{
		Auths: make(map[string]authEntry, len(auths)),
	}
	for _, a := range auths {
		key := normalizeDockerConfigKey(a.ServerAddress)
		if key == "" {
			continue
		}
		token := base64.StdEncoding.EncodeToString([]byte(a.Username + ":" + a.Password))
		payload.Auths[key] = authEntry{Auth: token}
	}
	if len(payload.Auths) == 0 {
		return "", func() {}, nil
	}

	raw, err := json.Marshal(payload)
	if err != nil {
		return "", func() {}, err
	}

	tmpDir, err := os.MkdirTemp("", "arkade-docker-cfg-*")
	if err != nil {
		return "", func() {}, err
	}
	if err := os.Chmod(tmpDir, 0o700); err != nil {
		_ = os.RemoveAll(tmpDir)
		return "", func() {}, err
	}
	cfgPath := filepath.Join(tmpDir, "config.json")
	if err := os.WriteFile(cfgPath, raw, 0o600); err != nil {
		_ = os.RemoveAll(tmpDir)
		return "", func() {}, err
	}
	return tmpDir, func() { _ = os.RemoveAll(tmpDir) }, nil
}

// withDockerConfigEnv 在净化后的环境变量列表上覆盖 DOCKER_CONFIG，不修改原切片。
func withDockerConfigEnv(base []string, dockerConfigDir string) []string {
	if dockerConfigDir == "" {
		return base
	}
	out := make([]string, 0, len(base)+1)
	for _, kv := range base {
		if strings.HasPrefix(kv, "DOCKER_CONFIG=") {
			continue
		}
		out = append(out, kv)
	}
	return append(out, "DOCKER_CONFIG="+dockerConfigDir)
}
