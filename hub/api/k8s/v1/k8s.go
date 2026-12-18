// Package v1 声明 Kubernetes / K3s 集群管理 HTTP API 契约。
package v1

import (
	"arkade/protocol/envelope"
	"github.com/gogf/gf/v2/frame/g"
)

type ClusterSummaryReq struct {
	g.Meta  `path:"/api/agents/{agentID}/k8s/summary" method:"get" tags:"K8s"`
	AgentID string `json:"-" in:"path"`
}
type ClusterSummaryRes struct {
	AgentID string                     `json:"agent_id"`
	Summary envelope.K8sClusterSummary `json:"summary"`
}

type ListNodesReq struct {
	g.Meta  `path:"/api/agents/{agentID}/k8s/nodes" method:"get" tags:"K8s"`
	AgentID string `json:"-" in:"path"`
}
type ListNodesRes struct {
	AgentID          string                 `json:"agent_id"`
	Nodes            []envelope.K8sNodeInfo `json:"nodes"`
	MetricsAvailable bool                   `json:"metrics_available"`
}

type CordonNodeReq struct {
	g.Meta        `path:"/api/agents/{agentID}/k8s/nodes/{name}/cordon" method:"post" tags:"K8s"`
	AgentID       string `json:"-" in:"path"`
	Name          string `json:"-" in:"path"`
	Unschedulable bool   `json:"unschedulable"`
}

type DrainNodeReq struct {
	g.Meta         `path:"/api/agents/{agentID}/k8s/nodes/{name}/drain" method:"post" tags:"K8s"`
	AgentID        string `json:"-" in:"path"`
	Name           string `json:"-" in:"path"`
	GracePeriodSec int    `json:"grace_period_sec,omitempty"`
}
type DrainNodeRes struct {
	OK      bool   `json:"ok"`
	Evicted int    `json:"evicted"`
	Skipped int    `json:"skipped"`
	Message string `json:"message,omitempty"`
}

type DeleteNodeReq struct {
	g.Meta  `path:"/api/agents/{agentID}/k8s/nodes/{name}" method:"delete" tags:"K8s"`
	AgentID string `json:"-" in:"path"`
	Name    string `json:"-" in:"path"`
}

type UpdateNodeLabelsReq struct {
	g.Meta  `path:"/api/agents/{agentID}/k8s/nodes/{name}/labels" method:"put" tags:"K8s"`
	AgentID string             `json:"-" in:"path"`
	Name    string             `json:"-" in:"path"`
	Labels  map[string]*string `json:"labels"`
}

type ListWorkloadsReq struct {
	g.Meta    `path:"/api/agents/{agentID}/k8s/workloads" method:"get" tags:"K8s"`
	AgentID   string `json:"-" in:"path"`
	Namespace string `json:"namespace" in:"query"`
}
type ListWorkloadsRes struct {
	AgentID   string                        `json:"agent_id"`
	Workloads []envelope.K8sWorkloadSummary `json:"workloads"`
}

type WorkloadDetailReq struct {
	g.Meta    `path:"/api/agents/{agentID}/k8s/workloads/{kind}/{namespace}/{name}" method:"get" tags:"K8s"`
	AgentID   string `json:"-" in:"path"`
	Kind      string `json:"-" in:"path"`
	Namespace string `json:"-" in:"path"`
	Name      string `json:"-" in:"path"`
}
type WorkloadDetailRes struct {
	Workload envelope.K8sWorkloadDetail `json:"workload"`
}

type ScaleWorkloadReq struct {
	g.Meta    `path:"/api/agents/{agentID}/k8s/workloads/{kind}/{namespace}/{name}/scale" method:"post" tags:"K8s"`
	AgentID   string `json:"-" in:"path"`
	Kind      string `json:"-" in:"path"`
	Namespace string `json:"-" in:"path"`
	Name      string `json:"-" in:"path"`
	Replicas  int32  `json:"replicas"`
}
type ActionRes struct {
	OK      bool   `json:"ok"`
	Message string `json:"message,omitempty"`
}

type RestartWorkloadReq struct {
	g.Meta    `path:"/api/agents/{agentID}/k8s/workloads/{kind}/{namespace}/{name}/restart" method:"post" tags:"K8s"`
	AgentID   string `json:"-" in:"path"`
	Kind      string `json:"-" in:"path"`
	Namespace string `json:"-" in:"path"`
	Name      string `json:"-" in:"path"`
}

type SetWorkloadImageReq struct {
	g.Meta    `path:"/api/agents/{agentID}/k8s/workloads/{kind}/{namespace}/{name}/image" method:"post" tags:"K8s"`
	AgentID   string `json:"-" in:"path"`
	Kind      string `json:"-" in:"path"`
	Namespace string `json:"-" in:"path"`
	Name      string `json:"-" in:"path"`
	Container string `json:"container"`
	Image     string `json:"image"`
}

type ListPodsReq struct {
	g.Meta    `path:"/api/agents/{agentID}/k8s/pods" method:"get" tags:"K8s"`
	AgentID   string `json:"-" in:"path"`
	Namespace string `json:"namespace" in:"query"`
}
type ListPodsRes struct {
	AgentID string                   `json:"agent_id"`
	Pods    []envelope.K8sPodSummary `json:"pods"`
}

type PodDetailReq struct {
	g.Meta    `path:"/api/agents/{agentID}/k8s/pods/{namespace}/{name}" method:"get" tags:"K8s"`
	AgentID   string `json:"-" in:"path"`
	Namespace string `json:"-" in:"path"`
	Name      string `json:"-" in:"path"`
}
type PodDetailRes struct {
	Pod envelope.K8sPodDetail `json:"pod"`
}

type PodLogsReq struct {
	g.Meta     `path:"/api/agents/{agentID}/k8s/pods/{namespace}/{name}/logs" method:"get" tags:"K8s"`
	AgentID    string `json:"-" in:"path"`
	Namespace  string `json:"-" in:"path"`
	Name       string `json:"-" in:"path"`
	Container  string `json:"container" in:"query"`
	Tail       string `json:"tail" in:"query"`
	Previous   string `json:"previous" in:"query"`
	Timestamps string `json:"timestamps" in:"query"`
}
type PodLogsRes struct {
	Lines     []string `json:"lines"`
	Truncated bool     `json:"truncated"`
	Container string   `json:"container,omitempty"`
}

type DeletePodReq struct {
	g.Meta    `path:"/api/agents/{agentID}/k8s/pods/{namespace}/{name}" method:"delete" tags:"K8s"`
	AgentID   string `json:"-" in:"path"`
	Namespace string `json:"-" in:"path"`
	Name      string `json:"-" in:"path"`
}

type PodExecReq struct {
	g.Meta     `path:"/api/agents/{agentID}/k8s/pods/{namespace}/{name}/exec" method:"post" tags:"K8s"`
	AgentID    string   `json:"-" in:"path"`
	Namespace  string   `json:"-" in:"path"`
	Name       string   `json:"-" in:"path"`
	Container  string   `json:"container,omitempty"`
	Command    []string `json:"command"`
	TimeoutSec int      `json:"timeout_sec,omitempty"`
}
type PodExecRes struct {
	Result envelope.K8sPodExecResult `json:"result"`
}

type PodTerminalReq struct {
	g.Meta    `path:"/api/agents/{agentID}/k8s/pods/{namespace}/{name}/terminal" method:"get" tags:"K8s" raw:"true"`
	AgentID   string `json:"-" in:"path"`
	Namespace string `json:"-" in:"path"`
	Name      string `json:"-" in:"path"`
	Container string `json:"container" in:"query"`
	Shell     string `json:"shell" in:"query"`
	Cols      string `json:"cols" in:"query"`
	Rows      string `json:"rows" in:"query"`
}
type PodTerminalRes struct{}

type ListServicesReq struct {
	g.Meta    `path:"/api/agents/{agentID}/k8s/services" method:"get" tags:"K8s"`
	AgentID   string `json:"-" in:"path"`
	Namespace string `json:"namespace" in:"query"`
}
type ListServicesRes struct {
	AgentID  string                    `json:"agent_id"`
	Services []envelope.K8sServiceItem `json:"services"`
}

type ListIngressesReq struct {
	g.Meta    `path:"/api/agents/{agentID}/k8s/ingresses" method:"get" tags:"K8s"`
	AgentID   string `json:"-" in:"path"`
	Namespace string `json:"namespace" in:"query"`
}
type ListIngressesRes struct {
	AgentID   string                    `json:"agent_id"`
	Ingresses []envelope.K8sIngressItem `json:"ingresses"`
}

type ListConfigMapsReq struct {
	g.Meta    `path:"/api/agents/{agentID}/k8s/configmaps" method:"get" tags:"K8s"`
	AgentID   string `json:"-" in:"path"`
	Namespace string `json:"namespace" in:"query"`
}
type ListConfigMapsRes struct {
	AgentID    string                         `json:"agent_id"`
	ConfigMaps []envelope.K8sConfigMapSummary `json:"configmaps"`
}

type ConfigMapDetailReq struct {
	g.Meta    `path:"/api/agents/{agentID}/k8s/configmaps/{namespace}/{name}" method:"get" tags:"K8s"`
	AgentID   string `json:"-" in:"path"`
	Namespace string `json:"-" in:"path"`
	Name      string `json:"-" in:"path"`
}
type ConfigMapDetailRes struct {
	ConfigMap envelope.K8sConfigMapDetail `json:"configmap"`
}

type ListSecretsReq struct {
	g.Meta    `path:"/api/agents/{agentID}/k8s/secrets" method:"get" tags:"K8s"`
	AgentID   string `json:"-" in:"path"`
	Namespace string `json:"namespace" in:"query"`
}
type ListSecretsRes struct {
	AgentID string                      `json:"agent_id"`
	Secrets []envelope.K8sSecretSummary `json:"secrets"`
}

type SecretDetailReq struct {
	g.Meta    `path:"/api/agents/{agentID}/k8s/secrets/{namespace}/{name}" method:"get" tags:"K8s"`
	AgentID   string `json:"-" in:"path"`
	Namespace string `json:"-" in:"path"`
	Name      string `json:"-" in:"path"`
}
type SecretDetailRes struct {
	Secret envelope.K8sSecretDetail `json:"secret"`
}

type ListPVCsReq struct {
	g.Meta    `path:"/api/agents/{agentID}/k8s/pvcs" method:"get" tags:"K8s"`
	AgentID   string `json:"-" in:"path"`
	Namespace string `json:"namespace" in:"query"`
}
type ListPVCsRes struct {
	AgentID string                `json:"agent_id"`
	PVCs    []envelope.K8sPVCItem `json:"pvcs"`
}

type ListEventsReq struct {
	g.Meta    `path:"/api/agents/{agentID}/k8s/events" method:"get" tags:"K8s"`
	AgentID   string `json:"-" in:"path"`
	Namespace string `json:"namespace" in:"query"`
}
type ListEventsRes struct {
	AgentID string                  `json:"agent_id"`
	Events  []envelope.K8sEventItem `json:"events"`
}
