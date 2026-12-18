// Package k8s 实现 Kubernetes / K3s 集群管理与 YAML 编排的 GoFrame 控制器。
package k8s

import (
	"context"
	"log/slog"
	"regexp"
	"strings"

	"arkade/hub/internal/agentlink"
	"arkade/hub/internal/controller"
	"arkade/hub/internal/httpwire"
	"arkade/hub/internal/store"
)

var stackNamePattern = regexp.MustCompile(`^[a-z0-9][a-z0-9_-]{0,63}$`)

// Deps 聚合 K8s 控制器所需的全部依赖。
type Deps struct {
	DB             *store.DB
	Registry       *agentlink.Registry
	TerminalBroker *agentlink.TerminalBroker
	Ops            *agentlink.Ops
	Session        controller.SessionAccessor
	Log            *slog.Logger
}

// Controller 提供 /api/agents/{agentID}/k8s/* 全部接口。
type Controller struct {
	deps   Deps
	access controller.Access
}

// New 构造 K8s 控制器。
func New(d Deps) *Controller {
	if d.Log == nil {
		d.Log = slog.Default()
	}
	return &Controller{
		deps:   d,
		access: controller.Access{DB: d.DB, Session: d.Session, Log: d.Log},
	}
}

func (c *Controller) currentUserID(ctx context.Context) (string, string) {
	if c.deps.Session != nil {
		if u, ok := c.deps.Session.CurrentUser(ctx); ok {
			return u.ID, u.Username
		}
	}
	return "", ""
}

func requireNSAndName(ns, name string) (string, string, error) {
	ns = strings.TrimSpace(ns)
	name = strings.TrimSpace(name)
	if ns == "" || name == "" || len(ns) > 128 || len(name) > 256 {
		return "", "", controller.Failure("bad_request", "命名空间与资源名称不能为空")
	}
	return ns, name, nil
}

// decodeJSON 从 bindNativeModule 隐藏的原始请求体恢复并严格解码 JSON。
// 与 stacks/resources 等原生控制器保持同一约定，避免 GoFrame 跳过 body 绑定导致字段全为空。
func decodeJSON[T any](ctx context.Context, out *T) error {
	r := httpwire.RestoreRawBody(ctx)
	if r == nil {
		return controller.Failure("bad_request", "请求格式错误: EOF")
	}
	if err := httpwire.DecodeJSON(r, out); err != nil {
		return controller.Failure("bad_request", "请求格式错误: "+err.Error())
	}
	return nil
}
