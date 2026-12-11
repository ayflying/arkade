import type { HostMetricPoint, HostMetricRangePreset } from '@/types/hostMetrics'

export const HOUR_SECONDS = 3600
export const DAY_SECONDS = 86400
export const HOST_HISTORY_MAX_DAYS = 30
export const HOST_HISTORY_MAX_SPAN = HOST_HISTORY_MAX_DAYS * DAY_SECONDS

export interface TimeWindow {
  from: number
  to: number
}

export interface CustomRangeResult {
  ok: boolean
  from: number
  to: number
  error: string
}

export interface HostHistorySummary {
  sampledHours: number
  estimatedRxBytes: number | null
  estimatedTxBytes: number | null
  peakRxPerSec: number | null
  peakTxPerSec: number | null
  avgCpuPercent: number | null
  peakCpuPercent: number | null
  avgMemoryPercent: number | null
}

/** 根据快捷预设生成查询窗口（Unix 秒）。 */
export function presetRangeWindow(
  preset: Exclude<HostMetricRangePreset, 'custom'>,
  nowSec = Math.floor(Date.now() / 1000)
): TimeWindow {
  const days = preset === '30d' ? 30 : preset === '7d' ? 7 : preset === '3d' ? 3 : 1
  return { from: nowSec - days * DAY_SECONDS, to: nowSec }
}

/** 校验自定义起止毫秒区间，限制在最近 30 天内且跨度不超过 30 天。 */
export function validateCustomRangeMs(
  range: [number, number] | null,
  nowMs = Date.now()
): CustomRangeResult {
  if (!range || !Number.isFinite(range[0]) || !Number.isFinite(range[1])) {
    return { ok: false, from: 0, to: 0, error: '请选择有效的开始与结束时间' }
  }
  const nowSec = Math.floor(nowMs / 1000)
  const earliestSec = nowSec - HOST_HISTORY_MAX_SPAN
  let from = Math.floor(range[0] / 1000)
  let to = Math.floor(range[1] / 1000)
  if (to > nowSec) to = nowSec
  if (from < earliestSec) {
    return { ok: false, from: 0, to: 0, error: `最多仅支持查询最近 ${HOST_HISTORY_MAX_DAYS} 天内的历史数据` }
  }
  if (to <= from) {
    return { ok: false, from: 0, to: 0, error: '开始时间必须早于结束时间' }
  }
  if (to - from > HOST_HISTORY_MAX_SPAN) {
    return { ok: false, from: 0, to: 0, error: `单次查询时间跨度不能超过 ${HOST_HISTORY_MAX_DAYS} 天` }
  }
  return { ok: true, from, to, error: '' }
}

/** 将每秒速率换算为单小时估算数据使用量（字节/小时）；无采样保持 null。 */
export function hourlyBytesFromRate(ratePerSec: number | null | undefined): number | null {
  if (typeof ratePerSec !== 'number' || !Number.isFinite(ratePerSec) || ratePerSec < 0) return null
  return ratePerSec * HOUR_SECONDS
}

/** 汇总当前查询区间内的估算流量、CPU 与内存统计，供顶部概览条展示。 */
export function summarizeHostHistory(points: HostMetricPoint[]): HostHistorySummary {
  let rxTotal = 0
  let txTotal = 0
  let netCount = 0
  let peakRx = 0
  let peakTx = 0

  let cpuSum = 0
  let cpuCount = 0
  let peakCpu = 0

  let memSum = 0
  let memCount = 0

  for (const p of points) {
    if (typeof p.network_rx_per_second === 'number' && Number.isFinite(p.network_rx_per_second)) {
      rxTotal += p.network_rx_per_second * HOUR_SECONDS
      const rxPeak = typeof p.network_rx_max === 'number' && Number.isFinite(p.network_rx_max)
        ? p.network_rx_max
        : p.network_rx_per_second
      if (rxPeak > peakRx) peakRx = rxPeak
      netCount += 1
    }
    if (typeof p.network_tx_per_second === 'number' && Number.isFinite(p.network_tx_per_second)) {
      txTotal += p.network_tx_per_second * HOUR_SECONDS
      const txPeak = typeof p.network_tx_max === 'number' && Number.isFinite(p.network_tx_max)
        ? p.network_tx_max
        : p.network_tx_per_second
      if (txPeak > peakTx) peakTx = txPeak
    }
    if (typeof p.cpu_percent === 'number' && Number.isFinite(p.cpu_percent)) {
      cpuSum += p.cpu_percent
      cpuCount += 1
      const cPeak = typeof p.cpu_max_percent === 'number' && Number.isFinite(p.cpu_max_percent)
        ? p.cpu_max_percent
        : p.cpu_percent
      if (cPeak > peakCpu) peakCpu = cPeak
    }
    if (typeof p.memory_percent === 'number' && Number.isFinite(p.memory_percent)) {
      memSum += p.memory_percent
      memCount += 1
    }
  }

  return {
    sampledHours: points.length,
    estimatedRxBytes: netCount > 0 ? rxTotal : null,
    estimatedTxBytes: netCount > 0 ? txTotal : null,
    peakRxPerSec: netCount > 0 ? peakRx : null,
    peakTxPerSec: netCount > 0 ? peakTx : null,
    avgCpuPercent: cpuCount > 0 ? cpuSum / cpuCount : null,
    peakCpuPercent: cpuCount > 0 ? peakCpu : null,
    avgMemoryPercent: memCount > 0 ? memSum / memCount : null
  }
}
