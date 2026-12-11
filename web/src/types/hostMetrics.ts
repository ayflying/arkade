/**
 * 宿主机每小时历史资源与流量监控契约（对应 GET /api/host-metrics/history 与 GET /api/agents/{id}/host-metrics/history）。
 *
 * 所有指标均允许缺失（undefined/null）：表示该整点小时没有对应指标采样，
 * 折线图据此断线，绝不把「未采集」伪装成 0。
 */
export interface HostMetricPoint {
  /** UTC 整点小时起点（Unix 秒） */
  at: number
  /** 该小时聚合的心跳采样次数 */
  sample_count: number
  cpu_percent?: number | null
  cpu_max_percent?: number | null
  memory_percent?: number | null
  memory_used_bytes?: number | null
  memory_total_bytes?: number | null
  disk_percent?: number | null
  disk_used_bytes?: number | null
  disk_total_bytes?: number | null
  load_1m?: number | null
  network_rx_per_second?: number | null
  network_tx_per_second?: number | null
  network_rx_max?: number | null
  network_tx_max?: number | null
  disk_read_per_second?: number | null
  disk_write_per_second?: number | null
}

export interface HostMetricHistory {
  /** 为空字符串表示「全部可访问服务器」聚合视图 */
  agent_id: string
  /** 参与本次查询的服务器台数 */
  agent_count?: number
  from: number
  to: number
  bucket_seconds: number
  retention_days: number
  points: HostMetricPoint[]
}

export type HostMetricRangePreset = '24h' | '3d' | '7d' | '30d' | 'custom'
