import type { AgentHealthRow } from '../../utils/dashboardHealth'

// 只接收已由健康检查过滤的样本。CPU 按主机平均，内存和磁盘按容量加权；
// 每项独立统计，缺测主机不参与分母，真实的 0 则要保留。
export function fleetMetrics(rows: AgentHealthRow[]) {
  const online = rows.filter(({ agent }) => agent.status === 'online' && !agent.disabled).length
  const cpu = rows.flatMap(({ agent, sample }) => sample?.cpuPercent === undefined
    ? [] : [{ agent, percent: sample.cpuPercent }])
  const average = cpu.length ? cpu.reduce((sum, item) => sum + item.percent, 0) / cpu.length : null
  function capacity(key: 'memory' | 'disk') {
    let used = 0, total = 0, count = 0
    for (const { sample } of rows) {
      const usage = sample?.[key]
      if (!usage) continue
      used += usage.used_bytes
      total += usage.total_bytes
      count++
    }
    return { used, total, count, percent: total ? used / total * 100 : null }
  }
  return {
    online, total: rows.length, average, sampled: cpu.length,
    ranking: cpu.sort((a, b) => b.percent - a.percent).slice(0, 5),
    memory: capacity('memory'), disk: capacity('disk')
  }
}

export type FleetMetrics = ReturnType<typeof fleetMetrics>
