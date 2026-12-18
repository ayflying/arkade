package v1

import (
	"arkade/protocol/envelope"
	"github.com/gogf/gf/v2/frame/g"
)

// K8sStackView 是接口返回的 K8s YAML 应用编排摘要/详情视图。
type K8sStackView struct {
	AgentID        string `json:"agent_id"`
	Name           string `json:"name"`
	Namespace      string `json:"namespace"`
	Content        string `json:"content,omitempty"`
	EnvContent     string `json:"env_content,omitempty"`
	Version        int64  `json:"version"`
	ActiveRevision int64  `json:"active_revision"`
	LastStatus     string `json:"last_status"`
	LastError      string `json:"last_error,omitempty"`
	AppliedAt      int64  `json:"applied_at"`
	CreatedAt      int64  `json:"created_at"`
	UpdatedAt      int64  `json:"updated_at"`
}

// K8sStackRevisionView 是历史快照条目。
type K8sStackRevisionView struct {
	ID         string `json:"id"`
	Version    int64  `json:"version"`
	Namespace  string `json:"namespace"`
	Content    string `json:"content"`
	EnvContent string `json:"env_content,omitempty"`
	Source     string `json:"source"`
	OperatorID string `json:"operator_id,omitempty"`
	Note       string `json:"note,omitempty"`
	CreatedAt  int64  `json:"created_at"`
}

type ListStacksReq struct {
	g.Meta  `path:"/api/agents/{agentID}/k8s/stacks" method:"get" tags:"K8sStacks"`
	AgentID string `json:"-" in:"path"`
}
type ListStacksRes struct {
	AgentID string         `json:"agent_id"`
	Stacks  []K8sStackView `json:"stacks"`
}

type StackDetailReq struct {
	g.Meta  `path:"/api/agents/{agentID}/k8s/stacks/{name}" method:"get" tags:"K8sStacks"`
	AgentID string `json:"-" in:"path"`
	Name    string `json:"-" in:"path"`
}
type StackDetailRes struct {
	Stack     K8sStackView                  `json:"stack"`
	Resources []envelope.K8sAppliedResource `json:"resources"`
	Workloads []envelope.K8sWorkloadSummary `json:"workloads"`
	Pods      []envelope.K8sPodSummary      `json:"pods"`
}

type CreateStackReq struct {
	g.Meta     `path:"/api/agents/{agentID}/k8s/stacks" method:"post" tags:"K8sStacks"`
	AgentID    string `json:"-" in:"path"`
	Name       string `json:"name"`
	Namespace  string `json:"namespace,omitempty"`
	Content    string `json:"content"`
	EnvContent string `json:"env_content,omitempty"`
	Apply      bool   `json:"apply,omitempty"`
	Note       string `json:"note,omitempty"`
}
type StackMutationRes struct {
	Stack   K8sStackView                  `json:"stack"`
	Applied []envelope.K8sAppliedResource `json:"applied,omitempty"`
}

type UpdateStackReq struct {
	g.Meta     `path:"/api/agents/{agentID}/k8s/stacks/{name}" method:"put" tags:"K8sStacks"`
	AgentID    string `json:"-" in:"path"`
	Name       string `json:"-" in:"path"`
	Namespace  string `json:"namespace,omitempty"`
	Content    string `json:"content"`
	EnvContent string `json:"env_content,omitempty"`
	Version    int64  `json:"version"`
	Apply      bool   `json:"apply,omitempty"`
	Note       string `json:"note,omitempty"`
}

type ApplyStackReq struct {
	g.Meta  `path:"/api/agents/{agentID}/k8s/stacks/{name}/apply" method:"post" tags:"K8sStacks"`
	AgentID string `json:"-" in:"path"`
	Name    string `json:"-" in:"path"`
}

type ListStackRevisionsReq struct {
	g.Meta  `path:"/api/agents/{agentID}/k8s/stacks/{name}/revisions" method:"get" tags:"K8sStacks"`
	AgentID string `json:"-" in:"path"`
	Name    string `json:"-" in:"path"`
}
type ListStackRevisionsRes struct {
	Revisions []K8sStackRevisionView `json:"revisions"`
}

type RollbackStackReq struct {
	g.Meta  `path:"/api/agents/{agentID}/k8s/stacks/{name}/rollback" method:"post" tags:"K8sStacks"`
	AgentID string `json:"-" in:"path"`
	Name    string `json:"-" in:"path"`
	Version int64  `json:"version"`
	Apply   bool   `json:"apply,omitempty"`
}

type DeleteStackReq struct {
	g.Meta  `path:"/api/agents/{agentID}/k8s/stacks/{name}" method:"delete" tags:"K8sStacks"`
	AgentID string `json:"-" in:"path"`
	Name    string `json:"-" in:"path"`
	Purge   string `json:"purge" in:"query"` // "true" 时同步卸载集群内资源
}
type DeleteStackRes struct {
	Deleted []envelope.K8sAppliedResource `json:"deleted,omitempty"`
}

type AdoptCandidatesReq struct {
	g.Meta    `path:"/api/agents/{agentID}/k8s/adopt/candidates" method:"get" tags:"K8sStacks"`
	AgentID   string `json:"-" in:"path"`
	Namespace string `json:"namespace" in:"query"`
}
type AdoptCandidatesRes struct {
	AgentID string                       `json:"agent_id"`
	Items   []envelope.K8sAdoptCandidate `json:"items"`
}

type AdoptPreviewReq struct {
	g.Meta    `path:"/api/agents/{agentID}/k8s/adopt/preview" method:"post" tags:"K8sStacks"`
	AgentID   string                    `json:"-" in:"path"`
	Namespace string                    `json:"namespace,omitempty"`
	Resources []envelope.K8sResourceRef `json:"resources"`
}
type AdoptPreviewRes struct {
	YAML  string `json:"yaml"`
	Count int    `json:"count"`
}

type AdoptStackReq struct {
	g.Meta     `path:"/api/agents/{agentID}/k8s/adopt" method:"post" tags:"K8sStacks"`
	AgentID    string                    `json:"-" in:"path"`
	Name       string                    `json:"name"`
	Namespace  string                    `json:"namespace,omitempty"`
	Content    string                    `json:"content"`
	EnvContent string                    `json:"env_content,omitempty"`
	Note       string                    `json:"note,omitempty"`
	Resources  []envelope.K8sResourceRef `json:"resources"`
}
