import assert from 'node:assert/strict'
import { readFileSync } from 'node:fs'
import { test } from 'node:test'
import { parse, compileScript, compileTemplate } from 'vue/compiler-sfc'
import {
  DAY_SECONDS,
  HOST_HISTORY_MAX_DAYS,
  HOUR_SECONDS,
  hourlyBytesFromRate,
  presetRangeWindow,
  summarizeHostHistory,
  validateCustomRangeMs
} from '../src/utils/hostMetricHistory.ts'

test('快捷时间窗口覆盖 24 小时、3 天、7 天与 30 天', () => {
  const now = 1_800_000_000
  assert.deepEqual(presetRangeWindow('24h', now), { from: now - DAY_SECONDS, to: now })
  assert.deepEqual(presetRangeWindow('3d', now), { from: now - 3 * DAY_SECONDS, to: now })
  assert.deepEqual(presetRangeWindow('7d', now), { from: now - 7 * DAY_SECONDS, to: now })
  assert.deepEqual(presetRangeWindow('30d', now), { from: now - 30 * DAY_SECONDS, to: now })
})

test('自定义查询区间严格限制在最近 30 天内并拒绝倒置时间', () => {
  const nowMs = 1_800_000_000_000
  const ok = validateCustomRangeMs([nowMs - 2 * DAY_SECONDS * 1000, nowMs], nowMs)
  assert.equal(ok.ok, true)
  assert.equal(ok.to - ok.from, 2 * DAY_SECONDS)

  const tooOld = validateCustomRangeMs([nowMs - (HOST_HISTORY_MAX_DAYS + 1) * DAY_SECONDS * 1000, nowMs], nowMs)
  assert.equal(tooOld.ok, false)
  assert.match(tooOld.error, /30 天/)

  const inverted = validateCustomRangeMs([nowMs - 1000, nowMs - 5000], nowMs)
  assert.equal(inverted.ok, false)
})

test('按小时速率换算单小时数据量并汇总统计（缺失值保持 null）', () => {
  assert.equal(hourlyBytesFromRate(1024), 1024 * HOUR_SECONDS)
  assert.equal(hourlyBytesFromRate(null), null)
  assert.equal(hourlyBytesFromRate(undefined), null)

  const summary = summarizeHostHistory([
    {
      at: 1_800_000_000,
      sample_count: 60,
      cpu_percent: 20,
      cpu_max_percent: 55,
      memory_percent: 40,
      network_rx_per_second: 100,
      network_tx_per_second: 50,
      network_rx_max: 250,
      network_tx_max: 120
    },
    {
      at: 1_800_003_600,
      sample_count: 60,
      cpu_percent: 40,
      cpu_max_percent: 80,
      memory_percent: 60,
      network_rx_per_second: 200,
      network_tx_per_second: 150
    }
  ])
  assert.equal(summary.sampledHours, 2)
  assert.equal(summary.estimatedRxBytes, 300 * HOUR_SECONDS)
  assert.equal(summary.estimatedTxBytes, 200 * HOUR_SECONDS)
  assert.equal(summary.peakRxPerSec, 250)
  assert.equal(summary.peakTxPerSec, 150)
  assert.equal(summary.avgCpuPercent, 30)
  assert.equal(summary.peakCpuPercent, 80)
  assert.equal(summary.avgMemoryPercent, 50)

  const empty = summarizeHostHistory([])
  assert.equal(empty.sampledHours, 0)
  assert.equal(empty.estimatedRxBytes, null)
  assert.equal(empty.avgCpuPercent, null)
})

test('仪表盘每小时曲线默认展示全部服务器并保留单机切换能力', () => {
  const overviewSrc = readFileSync(new URL('../src/views/OverviewView.vue', import.meta.url), 'utf8')
  assert.match(overviewSrc, /const trendAgentId = ref\(''\)/)
  assert.doesNotMatch(overviewSrc, /pickDefaultTrendAgent/)

  const panelSrc = readFileSync(new URL('../src/components/overview/HostMetricHistoryPanel.vue', import.meta.url), 'utf8')
  assert.match(panelSrc, /全部服务器/)
  assert.match(panelSrc, /getAllHostMetricHistory/)
  assert.match(panelSrc, /:value="props\.activeAgentId"/)

  const apiSrc = readFileSync(new URL('../src/api/hostMetrics.ts', import.meta.url), 'utf8')
  assert.match(apiSrc, /\/host-metrics\/history/)
})

test('仪表盘历史曲线相关 Vue 组件可真实编译通过', () => {
  const files = [
    'components/overview/FleetSummary.vue',
    'components/overview/RecentOperations.vue',
    'components/overview/HostMetricHistoryPanel.vue',
    'components/overview/ServerHealthCard.vue',
    'views/OverviewView.vue'
  ]
  for (const rel of files) {
    const src = readFileSync(new URL(`../src/${rel}`, import.meta.url), 'utf8')
    const { descriptor, errors } = parse(src)
    assert.deepEqual(errors, [], rel)
    compileScript(descriptor, { id: rel })
    assert.deepEqual(
      compileTemplate({ source: descriptor.template.content, filename: rel, id: rel }).errors,
      [],
      rel
    )
  }
})
