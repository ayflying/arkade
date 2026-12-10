import type { Agent, HostByteUsage, HostDiskIOUsage, HostNetworkUsage } from '../types/agent'

// Same validity window as the Hub. The UI also expires already-rendered samples
// when automatic refresh is off or the list cannot be refreshed.
export const SAMPLE_TTL_MS = 60_000

export const HEALTH_STATES = [
  { key: 'offline', label: '离线', tone: 'error' },
  { key: 'engine-error', label: '在线 · 引擎异常', tone: 'error' },
  { key: 'no-data', label: '在线 · 暂无采样', tone: 'warning' },
  { key: 'engine-unknown', label: '在线 · 引擎状态未知', tone: 'warning' },
  { key: 'upgrading', label: '升级中', tone: 'info' },
  { key: 'pending', label: '待接入', tone: 'default' },
  { key: 'disabled', label: '已禁用', tone: 'default' },
  { key: 'unknown', label: '状态未知', tone: 'warning' },
  { key: 'ready', label: '在线 · 引擎可达', tone: 'success' }
] as const

export type HealthState = typeof HEALTH_STATES[number]['key']

const ranks = new Map<HealthState, number>(HEALTH_STATES.map(({ key }, rank) => [key, rank]))

function validBytes(usage: HostByteUsage | undefined): HostByteUsage | undefined {
  if (!usage || !Number.isFinite(usage.used_bytes) || !Number.isFinite(usage.total_bytes)) return
  if (usage.total_bytes <= 0 || usage.used_bytes < 0 || usage.used_bytes > usage.total_bytes) return
  return usage
}

/** 速率只要求「有限且非负」：0 是合法的（真的没有流量），负数和 NaN 不是。 */
function validRate(value: number | undefined): number | undefined {
  return typeof value === 'number' && Number.isFinite(value) && value >= 0 ? value : undefined
}

function validNetwork(network: HostNetworkUsage | undefined) {
  if (!network) return
  const rx = validRate(network.rx_bytes_per_sec)
  const tx = validRate(network.tx_bytes_per_sec)
  if (rx === undefined || tx === undefined) return
  return { rx, tx }
}

function validDiskIO(io: HostDiskIOUsage | undefined) {
  if (!io) return
  const read = validRate(io.read_bytes_per_sec)
  const write = validRate(io.write_bytes_per_sec)
  if (read === undefined || write === undefined) return
  return { read, write }
}

function validCPUCores(cores: number | undefined): number | undefined {
  return typeof cores === 'number' && Number.isInteger(cores) && cores > 0 && cores <= 4096 ? cores : undefined
}

function validLoadAvg(load: [number, number, number] | undefined): [number, number, number] | undefined {
  if (!Array.isArray(load) || load.length !== 3) return
  for (const v of load) {
    if (typeof v !== 'number' || !Number.isFinite(v) || v < 0) return
  }
  return [load[0], load[1], load[2]]
}

/** 按资源占比划分进度条语义色：正常绿、偏高橙、高危红。 */
export function usageBarTone(percent: number): 'success' | 'warning' | 'danger' {
  if (percent >= 90) return 'danger'
  if (percent >= 70) return 'warning'
  return 'success'
}

/**
 * 服务器卡片副标题：优先展示精简后的直连地址（去掉协议与末尾斜杠，形如 `192.168.50.140`），
 * 未配置时回退到原始节点名或运行时版本，避免留空。
 */
export function formatHostSubtitle(agent: Pick<Agent, 'id' | 'name' | 'display_name' | 'direct_address' | 'runtime' | 'runtime_version'>): string {
  const rawAddr = agent.direct_address?.trim()
  if (rawAddr) {
    return rawAddr.replace(/^https?:\/\//i, '').replace(/\/+$/, '')
  }
  const display = agent.display_name?.trim()
  if (display && agent.name && display !== agent.name) {
    return agent.name
  }
  if (agent.runtime && agent.runtime !== 'none') {
    return agent.runtime_version ? `${agent.runtime} ${agent.runtime_version}` : agent.runtime
  }
  return agent.name || agent.id
}

export function sampleExpiresAt(sampledAt: number | undefined, receivedAt: number): number {
  if (typeof sampledAt !== 'number' || !Number.isFinite(sampledAt) || sampledAt <= 0) return 0
  // Allow for a Hub clock ahead of the browser without keeping the sample forever.
  return Math.min(sampledAt * 1000, receivedAt) + SAMPLE_TTL_MS
}

function getHostSample(metrics: Agent['host_metrics']) {
  if (!metrics) return null

  const cpu = metrics.cpu_percent
  const cpuPercent = typeof cpu === 'number' && Number.isFinite(cpu) && cpu >= 0 && cpu <= 100 ? cpu : undefined
  const cpuCores = validCPUCores(metrics.cpu_cores)
  const loadAvg = validLoadAvg(metrics.load_avg)
  const memory = validBytes(metrics.memory)
  const disk = (metrics.disk?.scope === 'host_root' || metrics.disk?.scope === 'host_filesystem') &&
    validBytes(metrics.disk) ? metrics.disk : undefined
  const network = validNetwork(metrics.network)
  const diskIO = validDiskIO(metrics.disk_io)
  if (cpuPercent === undefined && cpuCores === undefined && !loadAvg && !memory && !disk && !network && !diskIO) return null
  return { cpuPercent, cpuCores, loadAvg, memory, disk, network, diskIO }
}

export type AgentHealthRow = ReturnType<typeof getAgentHealth>

export function getAgentHealth(agent: Agent, now: number, receivedAt: number) {
  const fresh = agent.status === 'online' && agent.disabled !== true &&
    sampleExpiresAt(agent.sampled_at, receivedAt) > now
  const sample = fresh ? getHostSample(agent.host_metrics) : null
  const runtimeOk = fresh ? agent.runtime_ok : undefined
  let state: HealthState
  if (agent.disabled === true) state = 'disabled'
  else if (agent.status === 'offline') state = 'offline'
  else if (agent.status === 'pending') state = 'pending'
  else if (agent.status === 'upgrading') state = 'upgrading'
  else if (agent.status !== 'online') state = 'unknown'
  else if (runtimeOk === false) state = 'engine-error'
  else if (!sample) state = 'no-data'
  else if (runtimeOk !== true) state = 'engine-unknown'
  else state = 'ready'

  const rank = ranks.get(state)!
  return { agent, sample, runtimeOk, rank, state: HEALTH_STATES[rank]! }
}
