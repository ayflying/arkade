package runtime

// pull_auth.go 封装独立镜像拉取时的一次性 X-Registry-Auth 透传。
//
// 安全约束：
//   - 凭据只随当次 context 在内存中透传到引擎 /images/create 的 X-Registry-Auth 头；
//   - 绝不写盘、绝不进日志、绝不混入错误信息。

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"strings"
)

// PullAuth 是单次镜像拉取的一次性仓库认证凭据。
type PullAuth struct {
	ServerAddress string
	Username      string
	Password      string
}

type pullAuthContextKey struct{}

// WithPullAuth 把一次性拉取凭据附着到上下文中。
func WithPullAuth(ctx context.Context, auth PullAuth) context.Context {
	if strings.TrimSpace(auth.ServerAddress) == "" && strings.TrimSpace(auth.Username) == "" && auth.Password == "" {
		return ctx
	}
	return context.WithValue(ctx, pullAuthContextKey{}, auth)
}

// PullAuthFromContext 从上下文取出一次性拉取凭据。
func PullAuthFromContext(ctx context.Context) (PullAuth, bool) {
	if ctx == nil {
		return PullAuth{}, false
	}
	v, ok := ctx.Value(pullAuthContextKey{}).(PullAuth)
	return v, ok
}

// encodeRegistryAuthHeader 按 Docker / Podman Engine API 规范编码 X-Registry-Auth 请求头。
// 规范要求为 Base64URL 编码的 JSON 对象：{"username":"...","password":"...","serveraddress":"..."}。
func encodeRegistryAuthHeader(auth PullAuth) (string, error) {
	payload := struct {
		Username      string `json:"username,omitempty"`
		Password      string `json:"password,omitempty"`
		ServerAddress string `json:"serveraddress,omitempty"`
	}{
		Username:      auth.Username,
		Password:      auth.Password,
		ServerAddress: strings.TrimSpace(auth.ServerAddress),
	}
	raw, err := json.Marshal(payload)
	if err != nil {
		return "", err
	}
	return base64.URLEncoding.EncodeToString(raw), nil
}
