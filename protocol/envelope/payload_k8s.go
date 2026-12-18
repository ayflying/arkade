package envelope

// payload_k8s.go 定义 Kubernetes / K3s 集群管理方法的共享载荷。
//
// 所有类型在 Hub 与 Agent 之间共用，确保字段契约一致；
// 只提取运维界面与 MCP 真正需要的白名单字段，避免直接搬运 K8s 庞大的原始对象。

// K8sNamespaceQuery 仅含可选命名空间过滤条件（空字符串表示全部命名空间）。
type K8sNamespaceQuery struct {
	Namespace string `json:"namespace,omitempty"`
}

// K8sClusterSummary 集群概览与命名空间列表。
type K8sClusterSummary struct {
	Distribution     string   `json:"distribution"` // k3s / kubernetes
	Version          string   `json:"version"`
	Namespaces       []string `json:"namespaces"`
	NodeTotal        int      `json:"node_total"`
	NodeReady        int      `json:"node_ready"`
	PodTotal         int      `json:"pod_total"`
	PodRunning       int      `json:"pod_running"`
	MetricsAvailable bool     `json:"metrics_available"`
}

// K8sNodeInfo 描述单个集群节点。
type K8sNodeInfo struct {
	Name             string   `json:"name"`
	Roles            []string `json:"roles"`
	Status           string   `json:"status"` // Ready / NotReady / Unknown
	Unschedulable    bool     `json:"unschedulable,omitempty"`
	InternalIP       string   `json:"internal_ip,omitempty"`
	KubeletVersion   string   `json:"kubelet_version,omitempty"`
	OSImage          string   `json:"os_image,omitempty"`
	KernelVersion    string   `json:"kernel_version,omitempty"`
	ContainerRuntime string   `json:"container_runtime,omitempty"`
	CPUCapacity      string   `json:"cpu_capacity,omitempty"`
	MemoryCapacity   string   `json:"memory_capacity,omitempty"`
	CPUUsageMilli    int64    `json:"cpu_usage_milli,omitempty"`
	CPUCapacityMilli int64    `json:"cpu_capacity_milli,omitempty"`
	MemoryUsageBytes int64    `json:"memory_usage_bytes,omitempty"`
	MemoryCapBytes   int64             `json:"memory_cap_bytes,omitempty"`
	MetricsAvailable bool              `json:"metrics_available"`
	Labels           map[string]string `json:"labels,omitempty"`
	CreatedAt        int64             `json:"created_at"`
}

// K8sNodeRef 唯一定位一个集群节点。
type K8sNodeRef struct {
	Name string `json:"name"`
}

// K8sNodeCordonPayload 是 k8s.node.cordon 的请求（暂停/恢复调度）。
type K8sNodeCordonPayload struct {
	Name          string `json:"name"`
	Unschedulable bool   `json:"unschedulable"`
}

// K8sNodeDrainPayload 是 k8s.node.drain 的请求（排空维护：先暂停调度再优雅驱逐托管 Pod）。
type K8sNodeDrainPayload struct {
	Name           string `json:"name"`
	GracePeriodSec int    `json:"grace_period_sec,omitempty"`
}

// K8sNodeDrainResult 是 k8s.node.drain 的响应。
type K8sNodeDrainResult struct {
	OK      bool   `json:"ok"`
	Evicted int    `json:"evicted"`
	Skipped int    `json:"skipped"`
	Message string `json:"message,omitempty"`
}

// K8sNodeLabelsPayload 是 k8s.node.labels 的请求（null 值表示删除对应标签）。
type K8sNodeLabelsPayload struct {
	Name   string             `json:"name"`
	Labels map[string]*string `json:"labels"`
}

// K8sNodeListResult 是 k8s.node.list 的响应。
type K8sNodeListResult struct {
	Nodes            []K8sNodeInfo `json:"nodes"`
	MetricsAvailable bool          `json:"metrics_available"`
}

// K8sWorkloadSummary 描述一个工作负载（Deployment / StatefulSet / DaemonSet）。
type K8sWorkloadSummary struct {
	Kind      string            `json:"kind"` // Deployment / StatefulSet / DaemonSet
	Namespace string            `json:"namespace"`
	Name      string            `json:"name"`
	Ready     int32             `json:"ready"`
	Desired   int32             `json:"desired"`
	Updated   int32             `json:"updated"`
	Available int32             `json:"available"`
	Images    []string          `json:"images"`
	StackName string            `json:"stack_name,omitempty"`
	Labels    map[string]string `json:"labels,omitempty"`
	CreatedAt int64             `json:"created_at"`
}

// K8sWorkloadListResult 是 k8s.workload.list 的响应。
type K8sWorkloadListResult struct {
	Workloads []K8sWorkloadSummary `json:"workloads"`
}

// K8sWorkloadRef 唯一定位一个工作负载。
type K8sWorkloadRef struct {
	Kind      string `json:"kind"` // Deployment / StatefulSet / DaemonSet
	Namespace string `json:"namespace"`
	Name      string `json:"name"`
}

// K8sContainerSpec 描述工作负载模板里的单个容器。
type K8sContainerSpec struct {
	Name  string `json:"name"`
	Image string `json:"image"`
}

// K8sWorkloadDetail 是 k8s.workload.get 的响应。
type K8sWorkloadDetail struct {
	K8sWorkloadSummary
	Selector   map[string]string  `json:"selector,omitempty"`
	Containers []K8sContainerSpec `json:"containers"`
	YAML       string             `json:"yaml"`
	Events     []K8sEventItem     `json:"events"`
}

// K8sWorkloadScalePayload 是 k8s.workload.scale 的请求。
type K8sWorkloadScalePayload struct {
	Kind      string `json:"kind"`
	Namespace string `json:"namespace"`
	Name      string `json:"name"`
	Replicas  int32  `json:"replicas"`
}

// K8sWorkloadSetImagePayload 是 k8s.workload.set_image 的请求。
type K8sWorkloadSetImagePayload struct {
	Kind      string `json:"kind"`
	Namespace string `json:"namespace"`
	Name      string `json:"name"`
	Container string `json:"container"` // 留空时默认修改第一个容器
	Image     string `json:"image"`
}

// K8sActionResult 通用的 K8s 写操作应答。
type K8sActionResult struct {
	OK      bool   `json:"ok"`
	Message string `json:"message,omitempty"`
}

// K8sPodContainerStatus 描述 Pod 内单个容器状态。
type K8sPodContainerStatus struct {
	Name         string `json:"name"`
	Image        string `json:"image"`
	Ready        bool   `json:"ready"`
	State        string `json:"state"` // running / waiting / terminated
	Reason       string `json:"reason,omitempty"`
	RestartCount int32  `json:"restart_count"`
}

// K8sPodSummary 描述 Pod 列表条目。
type K8sPodSummary struct {
	Namespace      string                  `json:"namespace"`
	Name           string                  `json:"name"`
	Phase          string                  `json:"phase"`
	Status         string                  `json:"status"` // 人类可读状态，如 Running / CrashLoopBackOff / Completed
	ReadyCount     int                     `json:"ready_count"`
	TotalCount     int                     `json:"total_count"`
	Restarts       int32                   `json:"restarts"`
	NodeName       string                  `json:"node_name,omitempty"`
	PodIP          string                  `json:"pod_ip,omitempty"`
	HostIP         string                  `json:"host_ip,omitempty"`
	StackName      string                  `json:"stack_name,omitempty"`
	Containers     []K8sPodContainerStatus `json:"containers"`
	CPUUsageMilli  int64                   `json:"cpu_usage_milli,omitempty"`
	MemoryBytes    int64                   `json:"memory_bytes,omitempty"`
	CreatedAt      int64                   `json:"created_at"`
}

// K8sPodListResult 是 k8s.pod.list 的响应。
type K8sPodListResult struct {
	Pods []K8sPodSummary `json:"pods"`
}

// K8sPodRef 唯一定位一个 Pod。
type K8sPodRef struct {
	Namespace string `json:"namespace"`
	Name      string `json:"name"`
}

// K8sPodDetail 是 k8s.pod.get 的响应。
type K8sPodDetail struct {
	K8sPodSummary
	Labels map[string]string `json:"labels,omitempty"`
	YAML   string            `json:"yaml"`
	Events []K8sEventItem    `json:"events"`
}

// K8sPodLogsPayload 是 k8s.pod.logs 的请求。
type K8sPodLogsPayload struct {
	Namespace  string `json:"namespace"`
	Name       string `json:"name"`
	Container  string `json:"container,omitempty"`
	TailLines  int    `json:"tail_lines,omitempty"`
	Previous   bool   `json:"previous,omitempty"`
	Timestamps bool   `json:"timestamps,omitempty"`
}

// K8sPodLogsResult 是 k8s.pod.logs 的响应。
type K8sPodLogsResult struct {
	Lines     []string `json:"lines"`
	Truncated bool     `json:"truncated,omitempty"`
	Container string   `json:"container,omitempty"`
}

// K8sPodExecPayload 是 k8s.pod.exec 的请求（一次性非交互执行）。
type K8sPodExecPayload struct {
	Namespace  string   `json:"namespace"`
	Name       string   `json:"name"`
	Container  string   `json:"container,omitempty"`
	Command    []string `json:"command"`
	TimeoutSec int      `json:"timeout_sec,omitempty"`
}

// K8sPodExecResult 是 k8s.pod.exec 的响应。
type K8sPodExecResult struct {
	ExitCode   int    `json:"exit_code"`
	Stdout     string `json:"stdout"`
	Stderr     string `json:"stderr"`
	Truncated  bool   `json:"truncated"`
	TimedOut   bool   `json:"timed_out"`
	DurationMS int64  `json:"duration_ms"`
}

// K8sPodTerminalOpenPayload 是 k8s.pod.terminal.open 的请求。
// 复用与容器终端相同的独立 /agent/terminal WebSocket 隧道。
type K8sPodTerminalOpenPayload struct {
	Namespace string   `json:"namespace"`
	Name      string   `json:"name"`
	Container string   `json:"container,omitempty"`
	SessionID string   `json:"session_id"`
	Token     string   `json:"token"`
	Command   []string `json:"command,omitempty"`
	Cols      int      `json:"cols,omitempty"`
	Rows      int      `json:"rows,omitempty"`
}

// K8sServicePort 描述 Service 的单个端口映射。
type K8sServicePort struct {
	Name       string `json:"name,omitempty"`
	Protocol   string `json:"protocol"`
	Port       int32  `json:"port"`
	TargetPort string `json:"target_port"`
	NodePort   int32  `json:"node_port,omitempty"`
}

// K8sServiceItem 描述一个 Service。
type K8sServiceItem struct {
	Namespace   string            `json:"namespace"`
	Name        string            `json:"name"`
	Type        string            `json:"type"`
	ClusterIP   string            `json:"cluster_ip,omitempty"`
	ExternalIPs []string          `json:"external_ips,omitempty"`
	Ports       []K8sServicePort  `json:"ports"`
	Selector    map[string]string `json:"selector,omitempty"`
	CreatedAt   int64             `json:"created_at"`
}

// K8sServiceListResult 是 k8s.service.list 的响应。
type K8sServiceListResult struct {
	Services []K8sServiceItem `json:"services"`
}

// K8sIngressRule 描述单条 Ingress 路由。
type K8sIngressRule struct {
	Host        string `json:"host"`
	Path        string `json:"path"`
	PathType    string `json:"path_type,omitempty"`
	ServiceName string `json:"service_name"`
	ServicePort string `json:"service_port"`
}

// K8sIngressItem 描述一个 Ingress。
type K8sIngressItem struct {
	Namespace string           `json:"namespace"`
	Name      string           `json:"name"`
	ClassName string           `json:"class_name,omitempty"`
	TLS       bool             `json:"tls"`
	Rules     []K8sIngressRule `json:"rules"`
	CreatedAt int64            `json:"created_at"`
}

// K8sIngressListResult 是 k8s.ingress.list 的响应。
type K8sIngressListResult struct {
	Ingresses []K8sIngressItem `json:"ingresses"`
}

// K8sConfigMapSummary 描述 ConfigMap 列表项（不回传大正文）。
type K8sConfigMapSummary struct {
	Namespace string   `json:"namespace"`
	Name      string   `json:"name"`
	Keys      []string `json:"keys"`
	CreatedAt int64    `json:"created_at"`
}

// K8sConfigMapListResult 是 k8s.configmap.list 的响应。
type K8sConfigMapListResult struct {
	ConfigMaps []K8sConfigMapSummary `json:"configmaps"`
}

// K8sConfigMapDetail 是 k8s.configmap.get 的响应。
type K8sConfigMapDetail struct {
	Namespace  string            `json:"namespace"`
	Name       string            `json:"name"`
	Data       map[string]string `json:"data"`
	BinaryKeys []string          `json:"binary_keys,omitempty"`
	CreatedAt  int64             `json:"created_at"`
}

// K8sSecretSummary 描述 Secret 列表项（绝不包含密文值）。
type K8sSecretSummary struct {
	Namespace string   `json:"namespace"`
	Name      string   `json:"name"`
	Type      string   `json:"type"`
	Keys      []string `json:"keys"`
	CreatedAt int64    `json:"created_at"`
}

// K8sSecretListResult 是 k8s.secret.list 的响应。
type K8sSecretListResult struct {
	Secrets []K8sSecretSummary `json:"secrets"`
}

// K8sSecretDetail 是 k8s.secret.get 的响应（由 Hub 侧强制管理员权限保护）。
type K8sSecretDetail struct {
	Namespace string            `json:"namespace"`
	Name      string            `json:"name"`
	Type      string            `json:"type"`
	Data      map[string]string `json:"data"`
	CreatedAt int64             `json:"created_at"`
}

// K8sPVCItem 描述一个 PersistentVolumeClaim。
type K8sPVCItem struct {
	Namespace    string   `json:"namespace"`
	Name         string   `json:"name"`
	Status       string   `json:"status"`
	VolumeName   string   `json:"volume_name,omitempty"`
	Capacity     string   `json:"capacity,omitempty"`
	AccessModes  []string `json:"access_modes,omitempty"`
	StorageClass string   `json:"storage_class,omitempty"`
	CreatedAt    int64    `json:"created_at"`
}

// K8sPVCListResult 是 k8s.pvc.list 的响应。
type K8sPVCListResult struct {
	PVCs []K8sPVCItem `json:"pvcs"`
}

// K8sEventItem 描述一条集群事件。
type K8sEventItem struct {
	Namespace  string `json:"namespace"`
	Type       string `json:"type"` // Normal / Warning
	Reason     string `json:"reason"`
	Message    string `json:"message"`
	ObjectKind string `json:"object_kind"`
	ObjectName string `json:"object_name"`
	Count      int32  `json:"count"`
	LastSeen   int64  `json:"last_seen"`
}

// K8sEventListResult 是 k8s.event.list 的响应。
type K8sEventListResult struct {
	Events []K8sEventItem `json:"events"`
}

// K8sApplyPayload 是 k8s.apply 的请求（多文档 YAML Server-Side Apply）。
type K8sApplyPayload struct {
	StackName string `json:"stack_name,omitempty"` // 非空时自动注入 arkade.io/stack 标签
	Namespace string `json:"namespace,omitempty"`  // 清单未写 namespace 时的默认命名空间
	Content   string `json:"content"`              // 完整多文档 YAML
}

// K8sAppliedResource 描述单条被应用或关联的 K8s 资源对象。
type K8sAppliedResource struct {
	APIVersion string `json:"api_version"`
	Kind       string `json:"kind"`
	Namespace  string `json:"namespace,omitempty"`
	Name       string `json:"name"`
	Status     string `json:"status,omitempty"` // applied / deleted / active
}

// K8sApplyResult 是 k8s.apply 的响应。
type K8sApplyResult struct {
	Applied []K8sAppliedResource `json:"applied"`
}

// K8sStackQuery 定位某个 Arkade K8s 编排关联的集群资源。
type K8sStackQuery struct {
	StackName string `json:"stack_name"`
	Namespace string `json:"namespace,omitempty"`
	Content   string `json:"content,omitempty"` // 卸载时可附带清单，便于精确覆盖自定义资源
}

// K8sStackResourcesResult 是 k8s.stack.resources 的响应。
type K8sStackResourcesResult struct {
	Resources []K8sAppliedResource `json:"resources"`
	Workloads []K8sWorkloadSummary `json:"workloads"`
	Pods      []K8sPodSummary      `json:"pods"`
}

// K8sStackDeleteResult 是 k8s.stack.delete 的响应。
type K8sStackDeleteResult struct {
	Deleted []K8sAppliedResource `json:"deleted"`
}

// K8sResourceRef 唯一定位集群内一个待接管或已关联的资源对象。
type K8sResourceRef struct {
	APIVersion string `json:"api_version"`
	Kind       string `json:"kind"`
	Namespace  string `json:"namespace,omitempty"`
	Name       string `json:"name"`
}

// K8sAdoptCandidate 描述集群中尚未归属任何 Arkade 编排、可被接管的资源。
type K8sAdoptCandidate struct {
	APIVersion   string   `json:"api_version"`
	Kind         string   `json:"kind"`
	Namespace    string   `json:"namespace"`
	Name         string   `json:"name"`
	AppLabel     string   `json:"app_label,omitempty"`
	ReadySummary string   `json:"ready_summary,omitempty"`
	Images       []string `json:"images,omitempty"`
	CreatedAt    int64    `json:"created_at"`
}

// K8sAdoptCandidatesResult 是 k8s.stack.adopt_candidates 的响应。
type K8sAdoptCandidatesResult struct {
	Items []K8sAdoptCandidate `json:"items"`
}

// K8sAdoptExportPayload 是 k8s.stack.adopt_preview 的请求。
type K8sAdoptExportPayload struct {
	Namespace string           `json:"namespace,omitempty"`
	Resources []K8sResourceRef `json:"resources"`
}

// K8sAdoptPreviewResult 是 k8s.stack.adopt_preview 的响应（清洗掉运行时只读字段后的干净 YAML）。
type K8sAdoptPreviewResult struct {
	YAML  string `json:"yaml"`
	Count int    `json:"count"`
}

// K8sAdoptLabelPayload 是 k8s.stack.adopt_label 的请求（仅无感打标，不重建 Pod）。
type K8sAdoptLabelPayload struct {
	StackName string           `json:"stack_name"`
	Namespace string           `json:"namespace,omitempty"`
	Resources []K8sResourceRef `json:"resources"`
}
