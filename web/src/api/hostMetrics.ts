import { httpGet } from './request'
import type { HostMetricHistory } from '@/types/hostMetrics'

export interface HostMetricHistoryQuery {
  from?: number
  to?: number
  signal?: AbortSignal
}

/**
 * 读取指定服务器的每小时宿主机资源与流量历史（默认 24 小时，最多 30 天）。
 */
export async function getAgentHostMetricHistory(
  agentId: string,
  query: HostMetricHistoryQuery = {}
): Promise<HostMetricHistory> {
  const params = new URLSearchParams()
  if (typeof query.from === 'number' && Number.isFinite(query.from) && query.from > 0) {
    params.set('from', String(Math.floor(query.from)))
  }
  if (typeof query.to === 'number' && Number.isFinite(query.to) && query.to > 0) {
    params.set('to', String(Math.floor(query.to)))
  }
  const qs = params.toString()
  const path = `/agents/${encodeURIComponent(agentId)}/host-metrics/history${qs ? `?${qs}` : ''}`
  return httpGet<HostMetricHistory>(path, { signal: query.signal, cache: 'no-store' })
}
