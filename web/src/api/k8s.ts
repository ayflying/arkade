import { httpDelete, httpGet, httpPost, httpPut } from './request'
import type {
  K8sAdoptCandidate,
  K8sAdoptPreviewResult,
  K8sAppliedResource,
  K8sClusterSummary,
  K8sConfigMapDetail,
  K8sConfigMapSummary,
  K8sEventItem,
  K8sIngressItem,
  K8sNodeDrainResult,
  K8sNodeInfo,
  K8sPodDetail,
  K8sPodExecResult,
  K8sPodLogsResult,
  K8sPodSummary,
  K8sPVCItem,
  K8sResourceRef,
  K8sSecretDetail,
  K8sSecretSummary,
  K8sServiceItem,
  K8sStackDetailResponse,
  K8sStackRevisionView,
  K8sStackView,
  K8sWorkloadDetail,
  K8sWorkloadSummary
} from '@/types/k8s'

function k8sBase(agentId: string): string {
  return `/agents/${encodeURIComponent(agentId)}/k8s`
}

function nsQuery(namespace?: string): string {
  const ns = (namespace ?? '').trim()
  return ns === '' ? '' : `?namespace=${encodeURIComponent(ns)}`
}

export async function getK8sSummary(agentId: string): Promise<K8sClusterSummary> {
  const res = await httpGet<{ summary: K8sClusterSummary }>(`${k8sBase(agentId)}/summary`)
  return res.summary
}

export async function listK8sNodes(agentId: string): Promise<{ nodes: K8sNodeInfo[]; metrics_available: boolean }> {
  const res = await httpGet<{ nodes?: K8sNodeInfo[]; metrics_available?: boolean }>(`${k8sBase(agentId)}/nodes`)
  return { nodes: res.nodes ?? [], metrics_available: Boolean(res.metrics_available) }
}

export async function cordonK8sNode(agentId: string, name: string, unschedulable: boolean): Promise<{ ok: boolean; message?: string }> {
  return httpPost(`${k8sBase(agentId)}/nodes/${encodeURIComponent(name)}/cordon`, { unschedulable })
}

export async function drainK8sNode(agentId: string, name: string, gracePeriodSec = 30): Promise<K8sNodeDrainResult> {
  return httpPost(`${k8sBase(agentId)}/nodes/${encodeURIComponent(name)}/drain`, { grace_period_sec: gracePeriodSec })
}

export async function deleteK8sNode(agentId: string, name: string): Promise<{ ok: boolean; message?: string }> {
  return httpDelete(`${k8sBase(agentId)}/nodes/${encodeURIComponent(name)}`)
}

export async function updateK8sNodeLabels(
  agentId: string,
  name: string,
  labels: Record<string, string | null>
): Promise<{ ok: boolean; message?: string }> {
  return httpPut(`${k8sBase(agentId)}/nodes/${encodeURIComponent(name)}/labels`, { labels })
}

export async function listK8sWorkloads(agentId: string, namespace?: string): Promise<K8sWorkloadSummary[]> {
  const res = await httpGet<{ workloads?: K8sWorkloadSummary[] }>(`${k8sBase(agentId)}/workloads${nsQuery(namespace)}`)
  return res.workloads ?? []
}

export async function getK8sWorkload(agentId: string, kind: string, namespace: string, name: string): Promise<K8sWorkloadDetail> {
  const res = await httpGet<{ workload: K8sWorkloadDetail }>(
    `${k8sBase(agentId)}/workloads/${encodeURIComponent(kind)}/${encodeURIComponent(namespace)}/${encodeURIComponent(name)}`
  )
  return res.workload
}

export async function scaleK8sWorkload(agentId: string, kind: string, namespace: string, name: string, replicas: number): Promise<{ ok: boolean; message?: string }> {
  return httpPost(`${k8sBase(agentId)}/workloads/${encodeURIComponent(kind)}/${encodeURIComponent(namespace)}/${encodeURIComponent(name)}/scale`, { replicas })
}

export async function restartK8sWorkload(agentId: string, kind: string, namespace: string, name: string): Promise<{ ok: boolean; message?: string }> {
  return httpPost(`${k8sBase(agentId)}/workloads/${encodeURIComponent(kind)}/${encodeURIComponent(namespace)}/${encodeURIComponent(name)}/restart`, {})
}

export async function setK8sWorkloadImage(agentId: string, kind: string, namespace: string, name: string, container: string, image: string): Promise<{ ok: boolean; message?: string }> {
  return httpPost(`${k8sBase(agentId)}/workloads/${encodeURIComponent(kind)}/${encodeURIComponent(namespace)}/${encodeURIComponent(name)}/image`, { container, image })
}

export async function listK8sPods(agentId: string, namespace?: string): Promise<K8sPodSummary[]> {
  const res = await httpGet<{ pods?: K8sPodSummary[] }>(`${k8sBase(agentId)}/pods${nsQuery(namespace)}`)
  return res.pods ?? []
}

export async function getK8sPod(agentId: string, namespace: string, name: string): Promise<K8sPodDetail> {
  const res = await httpGet<{ pod: K8sPodDetail }>(`${k8sBase(agentId)}/pods/${encodeURIComponent(namespace)}/${encodeURIComponent(name)}`)
  return res.pod
}

export async function getK8sPodLogs(
  agentId: string,
  namespace: string,
  name: string,
  opts: { container?: string; tail?: number; previous?: boolean; timestamps?: boolean } = {}
): Promise<K8sPodLogsResult> {
  const q = new URLSearchParams()
  if (opts.container) q.set('container', opts.container)
  if (opts.tail) q.set('tail', String(opts.tail))
  if (opts.previous) q.set('previous', 'true')
  if (opts.timestamps) q.set('timestamps', 'true')
  const qs = q.toString()
  return httpGet<K8sPodLogsResult>(
    `${k8sBase(agentId)}/pods/${encodeURIComponent(namespace)}/${encodeURIComponent(name)}/logs${qs ? `?${qs}` : ''}`
  )
}

export async function deleteK8sPod(agentId: string, namespace: string, name: string): Promise<{ ok: boolean; message?: string }> {
  return httpDelete(`${k8sBase(agentId)}/pods/${encodeURIComponent(namespace)}/${encodeURIComponent(name)}`)
}

export async function execK8sPod(
  agentId: string,
  namespace: string,
  name: string,
  body: { container?: string; command: string[]; timeout_sec?: number }
): Promise<K8sPodExecResult> {
  const res = await httpPost<{ result: K8sPodExecResult }>(
    `${k8sBase(agentId)}/pods/${encodeURIComponent(namespace)}/${encodeURIComponent(name)}/exec`,
    body
  )
  return res.result
}

export function k8sPodTerminalWsUrl(
  agentId: string,
  namespace: string,
  name: string,
  opts: { container?: string; shell?: string; cols?: number; rows?: number } = {}
): string {
  const proto = window.location.protocol === 'https:' ? 'wss:' : 'ws:'
  const q = new URLSearchParams()
  if (opts.container) q.set('container', opts.container)
  if (opts.shell) q.set('shell', opts.shell)
  if (opts.cols) q.set('cols', String(opts.cols))
  if (opts.rows) q.set('rows', String(opts.rows))
  const qs = q.toString()
  return `${proto}//${window.location.host}/api${k8sBase(agentId)}/pods/${encodeURIComponent(namespace)}/${encodeURIComponent(name)}/terminal${qs ? `?${qs}` : ''}`
}

export async function listK8sServices(agentId: string, namespace?: string): Promise<K8sServiceItem[]> {
  const res = await httpGet<{ services?: K8sServiceItem[] }>(`${k8sBase(agentId)}/services${nsQuery(namespace)}`)
  return res.services ?? []
}

export async function listK8sIngresses(agentId: string, namespace?: string): Promise<K8sIngressItem[]> {
  const res = await httpGet<{ ingresses?: K8sIngressItem[] }>(`${k8sBase(agentId)}/ingresses${nsQuery(namespace)}`)
  return res.ingresses ?? []
}

export async function listK8sConfigMaps(agentId: string, namespace?: string): Promise<K8sConfigMapSummary[]> {
  const res = await httpGet<{ configmaps?: K8sConfigMapSummary[] }>(`${k8sBase(agentId)}/configmaps${nsQuery(namespace)}`)
  return res.configmaps ?? []
}

export async function getK8sConfigMap(agentId: string, namespace: string, name: string): Promise<K8sConfigMapDetail> {
  const res = await httpGet<{ configmap: K8sConfigMapDetail }>(
    `${k8sBase(agentId)}/configmaps/${encodeURIComponent(namespace)}/${encodeURIComponent(name)}`
  )
  return res.configmap
}

export async function listK8sSecrets(agentId: string, namespace?: string): Promise<K8sSecretSummary[]> {
  const res = await httpGet<{ secrets?: K8sSecretSummary[] }>(`${k8sBase(agentId)}/secrets${nsQuery(namespace)}`)
  return res.secrets ?? []
}

export async function getK8sSecret(agentId: string, namespace: string, name: string): Promise<K8sSecretDetail> {
  const res = await httpGet<{ secret: K8sSecretDetail }>(
    `${k8sBase(agentId)}/secrets/${encodeURIComponent(namespace)}/${encodeURIComponent(name)}`
  )
  return res.secret
}

export async function listK8sPVCs(agentId: string, namespace?: string): Promise<K8sPVCItem[]> {
  const res = await httpGet<{ pvcs?: K8sPVCItem[] }>(`${k8sBase(agentId)}/pvcs${nsQuery(namespace)}`)
  return res.pvcs ?? []
}

export async function listK8sEvents(agentId: string, namespace?: string): Promise<K8sEventItem[]> {
  const res = await httpGet<{ events?: K8sEventItem[] }>(`${k8sBase(agentId)}/events${nsQuery(namespace)}`)
  return res.events ?? []
}

// ───────────────────────── K8s YAML 应用编排 ─────────────────────────

export async function listK8sStacks(agentId: string): Promise<K8sStackView[]> {
  const res = await httpGet<{ stacks?: K8sStackView[] }>(`${k8sBase(agentId)}/stacks`)
  return res.stacks ?? []
}

export async function getK8sStack(agentId: string, name: string): Promise<K8sStackDetailResponse> {
  return httpGet<K8sStackDetailResponse>(`${k8sBase(agentId)}/stacks/${encodeURIComponent(name)}`)
}

export async function createK8sStack(
  agentId: string,
  body: { name: string; namespace?: string; content: string; env_content?: string; apply?: boolean; note?: string }
): Promise<{ stack: K8sStackView; applied?: K8sAppliedResource[] }> {
  return httpPost(`${k8sBase(agentId)}/stacks`, body)
}

export async function updateK8sStack(
  agentId: string,
  name: string,
  body: { namespace?: string; content: string; env_content?: string; version: number; apply?: boolean; note?: string }
): Promise<{ stack: K8sStackView; applied?: K8sAppliedResource[] }> {
  return httpPut(`${k8sBase(agentId)}/stacks/${encodeURIComponent(name)}`, body)
}

export async function applyK8sStack(agentId: string, name: string): Promise<{ stack: K8sStackView; applied?: K8sAppliedResource[] }> {
  return httpPost(`${k8sBase(agentId)}/stacks/${encodeURIComponent(name)}/apply`, {})
}

export async function listK8sStackRevisions(agentId: string, name: string): Promise<K8sStackRevisionView[]> {
  const res = await httpGet<{ revisions?: K8sStackRevisionView[] }>(`${k8sBase(agentId)}/stacks/${encodeURIComponent(name)}/revisions`)
  return res.revisions ?? []
}

export async function rollbackK8sStack(
  agentId: string,
  name: string,
  body: { version: number; apply?: boolean }
): Promise<{ stack: K8sStackView; applied?: K8sAppliedResource[] }> {
  return httpPost(`${k8sBase(agentId)}/stacks/${encodeURIComponent(name)}/rollback`, body)
}

export async function deleteK8sStack(agentId: string, name: string, purge: boolean): Promise<{ deleted?: K8sAppliedResource[] }> {
  return httpDelete(`${k8sBase(agentId)}/stacks/${encodeURIComponent(name)}${purge ? '?purge=true' : ''}`)
}

export async function listK8sAdoptCandidates(agentId: string, namespace?: string): Promise<K8sAdoptCandidate[]> {
  const res = await httpGet<{ items?: K8sAdoptCandidate[] }>(`${k8sBase(agentId)}/adopt/candidates${nsQuery(namespace)}`)
  return res.items ?? []
}

export async function previewK8sAdoptYAML(
  agentId: string,
  body: { namespace?: string; resources: K8sResourceRef[] }
): Promise<K8sAdoptPreviewResult> {
  return httpPost(`${k8sBase(agentId)}/adopt/preview`, body)
}

export async function adoptK8sStack(
  agentId: string,
  body: { name: string; namespace?: string; content: string; env_content?: string; note?: string; resources: K8sResourceRef[] }
): Promise<{ stack: K8sStackView; applied?: K8sAppliedResource[] }> {
  return httpPost(`${k8sBase(agentId)}/adopt`, body)
}
