package k8s

import (
	"context"
	"strconv"
	"strings"

	api "arkade/hub/api/k8s/v1"
	"arkade/hub/internal/controller"
	"arkade/hub/internal/user"
	"arkade/protocol/envelope"
	"github.com/gogf/gf/v2/net/ghttp"
)

func (c *Controller) ClusterSummary(ctx context.Context, req *api.ClusterSummaryReq) (*api.ClusterSummaryRes, error) {
	if err := c.access.Require(ctx, req.AgentID, user.PermView); err != nil {
		return nil, err
	}
	out, err := c.deps.Ops.K8sClusterSummary(ctx, req.AgentID)
	if err != nil {
		return nil, controller.ConnectionError(err)
	}
	if out.Namespaces == nil {
		out.Namespaces = []string{}
	}
	return &api.ClusterSummaryRes{AgentID: req.AgentID, Summary: out}, nil
}

func (c *Controller) ListNodes(ctx context.Context, req *api.ListNodesReq) (*api.ListNodesRes, error) {
	if err := c.access.Require(ctx, req.AgentID, user.PermView); err != nil {
		return nil, err
	}
	out, err := c.deps.Ops.K8sListNodes(ctx, req.AgentID)
	if err != nil {
		return nil, controller.ConnectionError(err)
	}
	if out.Nodes == nil {
		out.Nodes = []envelope.K8sNodeInfo{}
	}
	return &api.ListNodesRes{AgentID: req.AgentID, Nodes: out.Nodes, MetricsAvailable: out.MetricsAvailable}, nil
}

func (c *Controller) ListWorkloads(ctx context.Context, req *api.ListWorkloadsReq) (*api.ListWorkloadsRes, error) {
	if err := c.access.Require(ctx, req.AgentID, user.PermView); err != nil {
		return nil, err
	}
	out, err := c.deps.Ops.K8sListWorkloads(ctx, req.AgentID, strings.TrimSpace(req.Namespace))
	if err != nil {
		return nil, controller.ConnectionError(err)
	}
	if out.Workloads == nil {
		out.Workloads = []envelope.K8sWorkloadSummary{}
	}
	return &api.ListWorkloadsRes{AgentID: req.AgentID, Workloads: out.Workloads}, nil
}

func (c *Controller) WorkloadDetail(ctx context.Context, req *api.WorkloadDetailReq) (*api.WorkloadDetailRes, error) {
	if err := c.access.Require(ctx, req.AgentID, user.PermView); err != nil {
		return nil, err
	}
	ns, name, verr := requireNSAndName(req.Namespace, req.Name)
	if verr != nil {
		return nil, verr
	}
	out, err := c.deps.Ops.K8sGetWorkload(ctx, req.AgentID, envelope.K8sWorkloadRef{
		Kind: strings.TrimSpace(req.Kind), Namespace: ns, Name: name,
	})
	if err != nil {
		return nil, controller.ConnectionError(err)
	}
	if out.Events == nil {
		out.Events = []envelope.K8sEventItem{}
	}
	if out.Containers == nil {
		out.Containers = []envelope.K8sContainerSpec{}
	}
	return &api.WorkloadDetailRes{Workload: out}, nil
}

func (c *Controller) ListPods(ctx context.Context, req *api.ListPodsReq) (*api.ListPodsRes, error) {
	if err := c.access.Require(ctx, req.AgentID, user.PermView); err != nil {
		return nil, err
	}
	out, err := c.deps.Ops.K8sListPods(ctx, req.AgentID, strings.TrimSpace(req.Namespace))
	if err != nil {
		return nil, controller.ConnectionError(err)
	}
	if out.Pods == nil {
		out.Pods = []envelope.K8sPodSummary{}
	}
	return &api.ListPodsRes{AgentID: req.AgentID, Pods: out.Pods}, nil
}

func (c *Controller) PodDetail(ctx context.Context, req *api.PodDetailReq) (*api.PodDetailRes, error) {
	if err := c.access.Require(ctx, req.AgentID, user.PermView); err != nil {
		return nil, err
	}
	ns, name, verr := requireNSAndName(req.Namespace, req.Name)
	if verr != nil {
		return nil, verr
	}
	out, err := c.deps.Ops.K8sGetPod(ctx, req.AgentID, envelope.K8sPodRef{Namespace: ns, Name: name})
	if err != nil {
		return nil, controller.ConnectionError(err)
	}
	if out.Events == nil {
		out.Events = []envelope.K8sEventItem{}
	}
	return &api.PodDetailRes{Pod: out}, nil
}

func (c *Controller) PodLogs(ctx context.Context, req *api.PodLogsReq) (*api.PodLogsRes, error) {
	if err := c.access.Require(ctx, req.AgentID, user.PermView); err != nil {
		return nil, err
	}
	ns, name, verr := requireNSAndName(req.Namespace, req.Name)
	if verr != nil {
		return nil, verr
	}
	tail := 200
	if raw := strings.TrimSpace(req.Tail); raw != "" {
		if n, err := strconv.Atoi(raw); err == nil && n > 0 {
			tail = n
		}
	}
	out, err := c.deps.Ops.K8sPodLogs(ctx, req.AgentID, envelope.K8sPodLogsPayload{
		Namespace:  ns,
		Name:       name,
		Container:  strings.TrimSpace(req.Container),
		TailLines:  tail,
		Previous:   strings.EqualFold(strings.TrimSpace(req.Previous), "true"),
		Timestamps: strings.EqualFold(strings.TrimSpace(req.Timestamps), "true"),
	})
	if err != nil {
		return nil, controller.ConnectionError(err)
	}
	if out.Lines == nil {
		out.Lines = []string{}
	}
	return &api.PodLogsRes{Lines: out.Lines, Truncated: out.Truncated, Container: out.Container}, nil
}

func (c *Controller) ListServices(ctx context.Context, req *api.ListServicesReq) (*api.ListServicesRes, error) {
	if err := c.access.Require(ctx, req.AgentID, user.PermView); err != nil {
		return nil, err
	}
	out, err := c.deps.Ops.K8sListServices(ctx, req.AgentID, strings.TrimSpace(req.Namespace))
	if err != nil {
		return nil, controller.ConnectionError(err)
	}
	if out.Services == nil {
		out.Services = []envelope.K8sServiceItem{}
	}
	return &api.ListServicesRes{AgentID: req.AgentID, Services: out.Services}, nil
}

func (c *Controller) ListIngresses(ctx context.Context, req *api.ListIngressesReq) (*api.ListIngressesRes, error) {
	if err := c.access.Require(ctx, req.AgentID, user.PermView); err != nil {
		return nil, err
	}
	out, err := c.deps.Ops.K8sListIngresses(ctx, req.AgentID, strings.TrimSpace(req.Namespace))
	if err != nil {
		return nil, controller.ConnectionError(err)
	}
	if out.Ingresses == nil {
		out.Ingresses = []envelope.K8sIngressItem{}
	}
	return &api.ListIngressesRes{AgentID: req.AgentID, Ingresses: out.Ingresses}, nil
}

func (c *Controller) ListConfigMaps(ctx context.Context, req *api.ListConfigMapsReq) (*api.ListConfigMapsRes, error) {
	if err := c.access.Require(ctx, req.AgentID, user.PermView); err != nil {
		return nil, err
	}
	out, err := c.deps.Ops.K8sListConfigMaps(ctx, req.AgentID, strings.TrimSpace(req.Namespace))
	if err != nil {
		return nil, controller.ConnectionError(err)
	}
	if out.ConfigMaps == nil {
		out.ConfigMaps = []envelope.K8sConfigMapSummary{}
	}
	return &api.ListConfigMapsRes{AgentID: req.AgentID, ConfigMaps: out.ConfigMaps}, nil
}

func (c *Controller) ConfigMapDetail(ctx context.Context, req *api.ConfigMapDetailReq) (*api.ConfigMapDetailRes, error) {
	if err := c.access.Require(ctx, req.AgentID, user.PermManage); err != nil {
		return nil, err
	}
	ns, name, verr := requireNSAndName(req.Namespace, req.Name)
	if verr != nil {
		return nil, verr
	}
	out, err := c.deps.Ops.K8sGetConfigMap(ctx, req.AgentID, ns, name)
	if err != nil {
		return nil, controller.ConnectionError(err)
	}
	return &api.ConfigMapDetailRes{ConfigMap: out}, nil
}

func (c *Controller) ListSecrets(ctx context.Context, req *api.ListSecretsReq) (*api.ListSecretsRes, error) {
	if err := c.access.Require(ctx, req.AgentID, user.PermView); err != nil {
		return nil, err
	}
	out, err := c.deps.Ops.K8sListSecrets(ctx, req.AgentID, strings.TrimSpace(req.Namespace))
	if err != nil {
		return nil, controller.ConnectionError(err)
	}
	if out.Secrets == nil {
		out.Secrets = []envelope.K8sSecretSummary{}
	}
	return &api.ListSecretsRes{AgentID: req.AgentID, Secrets: out.Secrets}, nil
}

// SecretDetail 返回解码后的 Secret 内容，强制要求管理员权限并禁止浏览器缓存。
func (c *Controller) SecretDetail(ctx context.Context, req *api.SecretDetailReq) (*api.SecretDetailRes, error) {
	if _, err := c.access.Admin(ctx); err != nil {
		return nil, err
	}
	ns, name, verr := requireNSAndName(req.Namespace, req.Name)
	if verr != nil {
		return nil, verr
	}
	out, err := c.deps.Ops.K8sGetSecret(ctx, req.AgentID, ns, name)
	if err != nil {
		return nil, controller.ConnectionError(err)
	}
	if r := ghttp.RequestFromCtx(ctx); r != nil {
		r.Response.Header().Set("Cache-Control", "no-store, no-cache, must-revalidate, max-age=0")
		r.Response.Header().Set("Pragma", "no-cache")
	}
	return &api.SecretDetailRes{Secret: out}, nil
}

func (c *Controller) ListPVCs(ctx context.Context, req *api.ListPVCsReq) (*api.ListPVCsRes, error) {
	if err := c.access.Require(ctx, req.AgentID, user.PermView); err != nil {
		return nil, err
	}
	out, err := c.deps.Ops.K8sListPVCs(ctx, req.AgentID, strings.TrimSpace(req.Namespace))
	if err != nil {
		return nil, controller.ConnectionError(err)
	}
	if out.PVCs == nil {
		out.PVCs = []envelope.K8sPVCItem{}
	}
	return &api.ListPVCsRes{AgentID: req.AgentID, PVCs: out.PVCs}, nil
}

func (c *Controller) ListEvents(ctx context.Context, req *api.ListEventsReq) (*api.ListEventsRes, error) {
	if err := c.access.Require(ctx, req.AgentID, user.PermView); err != nil {
		return nil, err
	}
	out, err := c.deps.Ops.K8sListEvents(ctx, req.AgentID, strings.TrimSpace(req.Namespace))
	if err != nil {
		return nil, controller.ConnectionError(err)
	}
	if out.Events == nil {
		out.Events = []envelope.K8sEventItem{}
	}
	return &api.ListEventsRes{AgentID: req.AgentID, Events: out.Events}, nil
}
