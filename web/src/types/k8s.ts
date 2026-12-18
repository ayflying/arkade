/** Kubernetes / K3s 集群管理前端类型定义（与 protocol/envelope/payload_k8s.go 对齐） */

export interface K8sClusterSummary {
  distribution: 'k3s' | 'kubernetes' | string
  version: string
  namespaces: string[]
  node_total: number
  node_ready: number
  pod_total: number
  pod_running: number
  metrics_available: boolean
}

export interface K8sNodeInfo {
  name: string
  roles: string[]
  status: string
  unschedulable?: boolean
  internal_ip?: string
  kubelet_version?: string
  os_image?: string
  kernel_version?: string
  container_runtime?: string
  cpu_capacity?: string
  memory_capacity?: string
  cpu_usage_milli?: number
  cpu_capacity_milli?: number
  memory_usage_bytes?: number
  memory_cap_bytes?: number
  metrics_available: boolean
  labels?: Record<string, string>
  created_at: number
}

export interface K8sNodeDrainResult {
  ok: boolean
  evicted: number
  skipped: number
  message?: string
}

export interface K8sResourceRef {
  api_version: string
  kind: string
  namespace?: string
  name: string
}

export interface K8sAdoptCandidate {
  api_version: string
  kind: string
  namespace: string
  name: string
  app_label?: string
  ready_summary?: string
  images?: string[]
  created_at: number
}

export interface K8sAdoptPreviewResult {
  yaml: string
  count: number
}

export interface K8sWorkloadSummary {
  kind: 'Deployment' | 'StatefulSet' | 'DaemonSet' | string
  namespace: string
  name: string
  ready: number
  desired: number
  updated: number
  available: number
  images: string[]
  stack_name?: string
  labels?: Record<string, string>
  created_at: number
}

export interface K8sContainerSpec {
  name: string
  image: string
}

export interface K8sEventItem {
  namespace: string
  type: string
  reason: string
  message: string
  object_kind: string
  object_name: string
  count: number
  last_seen: number
}

export interface K8sWorkloadDetail extends K8sWorkloadSummary {
  selector?: Record<string, string>
  containers: K8sContainerSpec[]
  yaml: string
  events: K8sEventItem[]
}

export interface K8sPodContainerStatus {
  name: string
  image: string
  ready: boolean
  state: string
  reason?: string
  restart_count: number
}

export interface K8sPodSummary {
  namespace: string
  name: string
  phase: string
  status: string
  ready_count: number
  total_count: number
  restarts: number
  node_name?: string
  pod_ip?: string
  host_ip?: string
  stack_name?: string
  containers: K8sPodContainerStatus[]
  cpu_usage_milli?: number
  memory_bytes?: number
  created_at: number
}

export interface K8sPodDetail extends K8sPodSummary {
  labels?: Record<string, string>
  yaml: string
  events: K8sEventItem[]
}

export interface K8sPodLogsResult {
  lines: string[]
  truncated: boolean
  container?: string
}

export interface K8sPodExecResult {
  exit_code: number
  stdout: string
  stderr: string
  truncated: boolean
  timed_out: boolean
  duration_ms: number
}

export interface K8sServicePort {
  name?: string
  protocol: string
  port: number
  target_port: string
  node_port?: number
}

export interface K8sServiceItem {
  namespace: string
  name: string
  type: string
  cluster_ip?: string
  external_ips?: string[]
  ports: K8sServicePort[]
  selector?: Record<string, string>
  created_at: number
}

export interface K8sIngressRule {
  host: string
  path: string
  path_type?: string
  service_name: string
  service_port: string
}

export interface K8sIngressItem {
  namespace: string
  name: string
  class_name?: string
  tls: boolean
  rules: K8sIngressRule[]
  created_at: number
}

export interface K8sConfigMapSummary {
  namespace: string
  name: string
  keys: string[]
  created_at: number
}

export interface K8sConfigMapDetail {
  namespace: string
  name: string
  data: Record<string, string>
  binary_keys?: string[]
  created_at: number
}

export interface K8sSecretSummary {
  namespace: string
  name: string
  type: string
  keys: string[]
  created_at: number
}

export interface K8sSecretDetail {
  namespace: string
  name: string
  type: string
  data: Record<string, string>
  created_at: number
}

export interface K8sPVCItem {
  namespace: string
  name: string
  status: string
  volume_name?: string
  capacity?: string
  access_modes?: string[]
  storage_class?: string
  created_at: number
}

export interface K8sAppliedResource {
  api_version: string
  kind: string
  namespace?: string
  name: string
  status?: string
}

export interface K8sStackView {
  agent_id: string
  name: string
  namespace: string
  content?: string
  env_content?: string
  version: number
  active_revision: number
  last_status: string
  last_error?: string
  applied_at: number
  created_at: number
  updated_at: number
}

export interface K8sStackRevisionView {
  id: string
  version: number
  namespace: string
  content: string
  env_content?: string
  source: string
  operator_id?: string
  note?: string
  created_at: number
}

export interface K8sStackDetailResponse {
  stack: K8sStackView
  resources: K8sAppliedResource[]
  workloads: K8sWorkloadSummary[]
  pods: K8sPodSummary[]
}
