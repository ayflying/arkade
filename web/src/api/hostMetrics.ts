import { httpGet } from './request'
import type { HostMetricHistory } from '@/types/hostMetrics'

export interface HostMetricHistoryQuery {
  from?: number
  to?: number
  signal?: AbortSignal
}

function buildHostMetricHistoryQueryString(query: HostMetricHistoryQuery): string {
  const params = new URLSearchParams()
  if (typeof query.from === 'number' && Number.isFinite(query.from) && query.from > 0) {
    params.set('from', String(Math.floor(query.from)))
  }
  if (typeof query.to === 'number' && Number.isFinite(query.to) && query.to > 0) {
    params.set('to', String(Math.floor(query.to)))
  }
  const qs = params.toString()
  return qs ? `?${qs}` : ''
}

/**
 * 读取全部可访问服务器的每小时宿主机资源与流量聚合历史（默认 24 小时，最多 30 天）。
 */
export async function getAllHostMetricHistory(
  query: HostMetricHistoryQuery = {}
): Promise<HostMetricHistory> {
  const path = `/host-metrics/history${buildHostMetricHistoryQueryString(query)}`
  return httpGet<HostMetricHistory>(path, { signal: query.signal, cache: 'no-store' })
}

/**
 * 读取指定服务器的每小时宿主机资源与流量历史（默认 24 小时，最多 30 天）。
 */
export async function getAgentHostMetricHistory(
  agentId: string,
  query: HostMetricHistoryQuery = {}
): Promise<HostMetricHistory> {
  const path = `/agents/${encodeURIComponent(agentId)}/host-metrics/history${buildHostMetricHistoryQueryString(query)}`
  return httpGet<HostMetricHistory>(path, { signal: query.signal, cache: 'no-store' })
}
