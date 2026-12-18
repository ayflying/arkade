package k8s

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"strings"
)

const (
	defaultAgentNamespace = "arkade-system"
	defaultAgentWorkload  = "arkade-agent"
	defaultAgentCRB       = "arkade-agent-admin"
)

// SelfUninstallPlan 描述已精准定位的集群内 Agent 卸载计划。
type SelfUninstallPlan struct {
	Kind             string
	Namespace        string
	Name             string
	DeleteNamespace  bool
	ClusterRoleBind  string
}

// Describe 返回供回执与日志展示的可读卸载目标说明。
func (p SelfUninstallPlan) Describe() string {
	if p.DeleteNamespace {
		return fmt.Sprintf("Namespace/%s（含 %s/%s 与集群权限绑定 %s）", p.Namespace, p.Kind, p.Name, p.ClusterRoleBind)
	}
	return fmt.Sprintf("%s/%s（命名空间 %s）", p.Kind, p.Name, p.Namespace)
}

// ResolveSelfUninstall 定位集群内当前 Agent Pod 所属工作负载，并生成安全的最小清理范围：
//   - 若部署在官方默认命名空间 arkade-system 且工作负载名为 arkade-agent：
//     删除 arkade-system 命名空间及 arkade-agent-admin 集群角色绑定，彻底清理；
//   - 若部署在其他自定义命名空间：仅删除该工作负载本身，绝不误删用户业务命名空间。
func (c *Client) ResolveSelfUninstall(ctx context.Context) (SelfUninstallPlan, error) {
	return c.resolveSelfUninstallWithIdentity(ctx, detectSelfIdentity())
}

func (c *Client) resolveSelfUninstallWithIdentity(ctx context.Context, id SelfIdentity) (SelfUninstallPlan, error) {
	if id.Namespace == "" || id.PodName == "" {
		return SelfUninstallPlan{}, errors.New("当前 Kubernetes Agent 非集群内 Pod 部署（未检测到 Pod 命名空间或名称），无法自动卸载")
	}
	target, blocker, err := c.resolveSelfWorkload(ctx, id)
	if err != nil {
		return SelfUninstallPlan{}, err
	}
	if blocker != "" {
		return SelfUninstallPlan{}, errors.New(blocker)
	}
	plan := SelfUninstallPlan{
		Kind:      target.Kind,
		Namespace: target.Namespace,
		Name:      target.Name,
	}
	if target.Namespace == defaultAgentNamespace && target.Name == defaultAgentWorkload {
		plan.DeleteNamespace = true
		plan.ClusterRoleBind = defaultAgentCRB
	}
	return plan, nil
}

// ExecuteSelfUninstall 执行集群内 Agent 自身资源卸载。
//
// 删除顺序很关键：必须先提交工作负载或命名空间删除请求，再删除 ClusterRoleBinding，
// 否则提前删掉权限绑定会导致后续删除命名空间的 API 请求返回 403。
func (c *Client) ExecuteSelfUninstall(ctx context.Context, plan SelfUninstallPlan) error {
	if strings.TrimSpace(plan.Namespace) == "" || strings.TrimSpace(plan.Name) == "" {
		return errors.New("缺少待卸载的 Kubernetes 工作负载信息")
	}
	if plan.DeleteNamespace {
		nsPath := "/api/v1/namespaces/" + url.PathEscape(plan.Namespace)
		if err := c.deleteJSON(ctx, nsPath); err != nil && !errors.Is(err, ErrNotFound) {
			return fmt.Errorf("删除命名空间 %s 失败: %w", plan.Namespace, err)
		}
		if plan.ClusterRoleBind != "" {
			crbPath := "/apis/rbac.authorization.k8s.io/v1/clusterrolebindings/" + url.PathEscape(plan.ClusterRoleBind)
			if err := c.deleteJSON(ctx, crbPath); err != nil && !errors.Is(err, ErrNotFound) {
				return fmt.Errorf("删除集群角色绑定 %s 失败: %w", plan.ClusterRoleBind, err)
			}
		}
		return nil
	}

	_, resource, err := normalizeWorkloadKind(plan.Kind)
	if err != nil {
		return err
	}
	wlPath := fmt.Sprintf("/apis/apps/v1/namespaces/%s/%s/%s",
		url.PathEscape(plan.Namespace), resource, url.PathEscape(plan.Name))
	if err := c.deleteJSON(ctx, wlPath); err != nil && !errors.Is(err, ErrNotFound) {
		return fmt.Errorf("删除工作负载 %s/%s 失败: %w", plan.Kind, plan.Name, err)
	}
	return nil
}
