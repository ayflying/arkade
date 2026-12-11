<script setup lang="ts">
/**
 * 仪表盘每小时资源与数据使用量曲线面板（默认 24 小时，支持手动查询最多 30 天）。
 *
 * 复用全站统一的 TimeSeriesChart SVG 折线图：
 * - 空小时桶保持断线（null），不把「离线/未采样」误画成 0；
 * - 支持快捷切换（24 小时 / 3 天 / 7 天 / 30 天）、手动选择起止时间查询、拖拽缩放与重置；
 * - 一次展示四张互补的每小时趋势图：网络每小时数据使用量、CPU 使用率（均值+峰值）、
 *   内存与磁盘使用率、磁盘每小时读写量。
 */
import { computed, onBeforeUnmount, ref, watch } from 'vue'
import { NAlert, NButton, NButtonGroup, NDatePicker, NSelect, NSpin, NTag } from 'naive-ui'
import TimeSeriesChart from '@/components/chart/TimeSeriesChart.vue'
import type { ChartSeries } from '@/components/chart/TimeSeriesChart.vue'
import { getAgentHostMetricHistory, getAllHostMetricHistory } from '@/api/hostMetrics'
import type { Agent } from '@/types/agent'
import { ApiError } from '@/types/api'
import type { HostMetricHistory, HostMetricRangePreset } from '@/types/hostMetrics'
import { agentDisplayName } from '@/utils/agentDisplay'
import { formatBytes } from '@/utils/formatSize'
import { formatAbsoluteTime } from '@/utils/formatTime'
import {
  HOST_HISTORY_MAX_DAYS,
  HOST_HISTORY_MAX_SPAN,
  hourlyBytesFromRate,
  presetRangeWindow,
  summarizeHostHistory,
  validateCustomRangeMs
} from '@/utils/hostMetricHistory'

const props = defineProps<{
  agents: Agent[]
  activeAgentId: string
}>()

const emit = defineEmits<{
  'update:activeAgentId': [agentId: string]
}>()

const PRESETS: { value: Exclude<HostMetricRangePreset, 'custom'>; label: string }[] = [
  { value: '24h', label: '24 小时' },
  { value: '3d', label: '3 天' },
  { value: '7d', label: '7 天' },
  { value: '30d', label: '30 天' }
]

const COLORS = {
  primary: '#2080f0',
  success: '#18a058',
  warning: '#f0a020',
  purple: '#7c5cff'
}

const preset = ref<HostMetricRangePreset>('24h')
const customRange = ref<[number, number] | null>(null)
const zoomWindow = ref<{ from: number; to: number } | null>(null)
const rangeError = ref('')
const data = ref<HostMetricHistory | null>(null)
const loading = ref(false)
const errorText = ref('')
let controller: AbortController | null = null

const agentOptions = computed(() => [
  {
    label: `全部服务器（${props.agents.length} 台）`,
    value: ''
  },
  ...props.agents.map((a) => ({
    label: `${agentDisplayName(a)}${a.status === 'online' ? '' : '（离线）'}`,
    value: a.id
  }))
])

function isDateDisabled(tsMs: number): boolean {
  const nowMs = Date.now()
  const earliestMs = nowMs - HOST_HISTORY_MAX_SPAN * 1000 - 86400_000
  return tsMs > nowMs || tsMs < earliestMs
}

function currentWindow(): { from: number; to: number } | null {
  if (zoomWindow.value) return zoomWindow.value
  if (preset.value === 'custom') {
    const check = validateCustomRangeMs(customRange.value)
    if (!check.ok) {
      rangeError.value = check.error
      return null
    }
    rangeError.value = ''
    return { from: check.from, to: check.to }
  }
  rangeError.value = ''
  return presetRangeWindow(preset.value)
}

async function fetchHistory(): Promise<void> {
  if (props.agents.length === 0) {
    data.value = null
    return
  }
  const agentId = props.activeAgentId
  const win = currentWindow()
  if (!win) return

  controller?.abort()
  const next = new AbortController()
  controller = next
  loading.value = true
  errorText.value = ''
  try {
    const query = {
      from: win.from,
      to: win.to,
      signal: next.signal
    }
    const res = agentId
      ? await getAgentHostMetricHistory(agentId, query)
      : await getAllHostMetricHistory(query)
    if (next.signal.aborted) return
    data.value = res
  } catch (err) {
    if (next.signal.aborted) return
    errorText.value = err instanceof ApiError ? err.message : '加载每小时资源历史失败'
  } finally {
    if (!next.signal.aborted) loading.value = false
  }
}

function selectPreset(value: Exclude<HostMetricRangePreset, 'custom'>): void {
  preset.value = value
  zoomWindow.value = null
  rangeError.value = ''
  const win = presetRangeWindow(value)
  customRange.value = [win.from * 1000, win.to * 1000]
  void fetchHistory()
}

function queryCustomRange(): void {
  preset.value = 'custom'
  zoomWindow.value = null
  void fetchHistory()
}

function handleZoom(from: number, to: number): void {
  if (to - from < 3600) return
  zoomWindow.value = { from: Math.floor(from), to: Math.floor(to) }
  void fetchHistory()
}

function resetZoom(): void {
  zoomWindow.value = null
  void fetchHistory()
}

watch(
  () => props.activeAgentId,
  () => {
    zoomWindow.value = null
    if (!customRange.value) {
      const win = presetRangeWindow('24h')
      customRange.value = [win.from * 1000, win.to * 1000]
    }
    if (props.agents.length > 0) void fetchHistory()
  },
  { immediate: true }
)

onBeforeUnmount(() => {
  controller?.abort()
  controller = null
})

function num(v: number | null | undefined): number | null {
  return typeof v === 'number' && Number.isFinite(v) ? v : null
}

const points = computed<number[]>(() => (data.value?.points ?? []).map((p) => p.at))
const summary = computed(() => summarizeHostHistory(data.value?.points ?? []))
const chartFrom = computed(() => data.value?.from ?? presetRangeWindow('24h').from)
const chartTo = computed(() => data.value?.to ?? presetRangeWindow('24h').to)

const networkHourlySeries = computed<ChartSeries[]>(() => [
  {
    label: '接收（估算/时）',
    color: COLORS.primary,
    values: (data.value?.points ?? []).map((p) => hourlyBytesFromRate(p.network_rx_per_second))
  },
  {
    label: '发送（估算/时）',
    color: COLORS.warning,
    values: (data.value?.points ?? []).map((p) => hourlyBytesFromRate(p.network_tx_per_second))
  }
])

const cpuSeries = computed<ChartSeries[]>(() => [
  {
    label: 'CPU 均值',
    color: COLORS.primary,
    values: (data.value?.points ?? []).map((p) => num(p.cpu_percent))
  },
  {
    label: 'CPU 峰值',
    color: COLORS.warning,
    dashed: true,
    values: (data.value?.points ?? []).map((p) => num(p.cpu_max_percent))
  }
])

const usageSeries = computed<ChartSeries[]>(() => [
  {
    label: '内存',
    color: COLORS.success,
    values: (data.value?.points ?? []).map((p) => num(p.memory_percent))
  },
  {
    label: '磁盘',
    color: COLORS.purple,
    values: (data.value?.points ?? []).map((p) => num(p.disk_percent))
  }
])

const diskIoHourlySeries = computed<ChartSeries[]>(() => [
  {
    label: '读取（估算/时）',
    color: COLORS.primary,
    values: (data.value?.points ?? []).map((p) => hourlyBytesFromRate(p.disk_read_per_second))
  },
  {
    label: '写入（估算/时）',
    color: COLORS.success,
    values: (data.value?.points ?? []).map((p) => hourlyBytesFromRate(p.disk_write_per_second))
  }
])

function formatPercent(value: number): string {
  return `${Number(value.toFixed(1))}%`
}

function formatHourlyBytes(value: number): string {
  return formatBytes(value)
}

function formatRate(value: number | null): string {
  if (value === null) return '—'
  return `${formatBytes(value)}/s`
}

const emptyHint = '该时间段暂无每小时历史记录（节点上线后系统会按整点小时自动累计，最多保留 30 天）'
</script>

<template>
  <section class="history-panel" aria-labelledby="host-history-heading">
    <header class="history-panel__head">
      <div class="history-panel__title-row">
        <h2 id="host-history-heading">每小时资源与数据使用量</h2>
        <n-select
          class="history-panel__agent-select"
          size="small"
          filterable
          :value="props.activeAgentId"
          :options="agentOptions"
          placeholder="全部服务器"
          @update:value="(v: string | null) => emit('update:activeAgentId', v ?? '')"
        />
        <n-tag v-if="data" size="small" :bordered="false" type="info">
          按小时聚合 · 最多 {{ data.retention_days || HOST_HISTORY_MAX_DAYS }} 天
        </n-tag>
      </div>

      <div class="history-panel__controls">
        <n-button-group size="small">
          <n-button
            v-for="item in PRESETS"
            :key="item.value"
            :type="preset === item.value && !zoomWindow ? 'primary' : 'default'"
            :secondary="preset === item.value && !zoomWindow"
            @click="selectPreset(item.value)"
          >
            {{ item.label }}
          </n-button>
        </n-button-group>

        <div class="history-panel__custom">
          <n-date-picker
            v-model:value="customRange"
            type="datetimerange"
            size="small"
            clearable
            :is-date-disabled="isDateDisabled"
            start-placeholder="开始时间"
            end-placeholder="结束时间"
          />
          <n-button size="small" type="primary" secondary :loading="loading" @click="queryCustomRange">
            查询
          </n-button>
          <n-button v-if="zoomWindow" size="small" @click="resetZoom">重置缩放</n-button>
          <n-button size="small" :loading="loading" @click="fetchHistory">刷新</n-button>
        </div>
      </div>
    </header>

    <n-alert v-if="rangeError" type="warning" :bordered="false" class="history-panel__alert">
      {{ rangeError }}
    </n-alert>
    <n-alert v-else-if="errorText" type="error" :bordered="false" class="history-panel__alert">
      {{ errorText }}
    </n-alert>

    <div class="history-panel__summary">
      <div class="summary-chip">
        <span class="summary-chip__label">区间估算网络流量</span>
        <strong class="summary-chip__value">
          ↓ {{ summary.estimatedRxBytes !== null ? formatBytes(summary.estimatedRxBytes) : '—' }}
          /
          ↑ {{ summary.estimatedTxBytes !== null ? formatBytes(summary.estimatedTxBytes) : '—' }}
        </strong>
      </div>
      <div class="summary-chip">
        <span class="summary-chip__label">网络峰值速率</span>
        <strong class="summary-chip__value">
          ↓ {{ formatRate(summary.peakRxPerSec) }} / ↑ {{ formatRate(summary.peakTxPerSec) }}
        </strong>
      </div>
      <div class="summary-chip">
        <span class="summary-chip__label">CPU 均值 / 峰值</span>
        <strong class="summary-chip__value">
          {{ summary.avgCpuPercent !== null ? `${summary.avgCpuPercent.toFixed(1)}%` : '—' }}
          /
          {{ summary.peakCpuPercent !== null ? `${summary.peakCpuPercent.toFixed(1)}%` : '—' }}
        </strong>
      </div>
      <div class="summary-chip">
        <span class="summary-chip__label">已采样小时数</span>
        <strong class="summary-chip__value">
          {{ summary.sampledHours }} 小时
          <span v-if="data" class="summary-chip__sub">
            · {{ formatAbsoluteTime(chartFrom) }} ~ {{ formatAbsoluteTime(chartTo) }}
          </span>
        </strong>
      </div>
    </div>

    <n-spin :show="loading">
      <div class="history-grid">
        <article class="chart-card">
          <div class="chart-card__head">
            <h3>网络每小时数据使用量</h3>
            <span class="chart-card__legend">
              <i :style="{ background: COLORS.primary }" />接收
              <i :style="{ background: COLORS.warning }" />发送
            </span>
          </div>
          <time-series-chart
            :points="points"
            :series="networkHourlySeries"
            :from="chartFrom"
            :to="chartTo"
            :format="formatHourlyBytes"
            :empty-text="emptyHint"
            @zoom="handleZoom"
          />
        </article>

        <article class="chart-card">
          <div class="chart-card__head">
            <h3>CPU 每小时使用率</h3>
            <span class="chart-card__legend">
              <i :style="{ background: COLORS.primary }" />均值
              <i :style="{ background: COLORS.warning }" />峰值
            </span>
          </div>
          <time-series-chart
            :points="points"
            :series="cpuSeries"
            :from="chartFrom"
            :to="chartTo"
            :y-max="100"
            :format="formatPercent"
            :empty-text="emptyHint"
            @zoom="handleZoom"
          />
        </article>

        <article class="chart-card">
          <div class="chart-card__head">
            <h3>内存与磁盘每小时使用率</h3>
            <span class="chart-card__legend">
              <i :style="{ background: COLORS.success }" />内存
              <i :style="{ background: COLORS.purple }" />磁盘
            </span>
          </div>
          <time-series-chart
            :points="points"
            :series="usageSeries"
            :from="chartFrom"
            :to="chartTo"
            :y-max="100"
            :format="formatPercent"
            :empty-text="emptyHint"
            @zoom="handleZoom"
          />
        </article>

        <article class="chart-card">
          <div class="chart-card__head">
            <h3>磁盘每小时读写量</h3>
            <span class="chart-card__legend">
              <i :style="{ background: COLORS.primary }" />读取
              <i :style="{ background: COLORS.success }" />写入
            </span>
          </div>
          <time-series-chart
            :points="points"
            :series="diskIoHourlySeries"
            :from="chartFrom"
            :to="chartTo"
            :format="formatHourlyBytes"
            :empty-text="emptyHint"
            @zoom="handleZoom"
          />
        </article>
      </div>
    </n-spin>
  </section>
</template>

<style scoped>
.history-panel {
  margin-top: 22px;
  padding-top: 18px;
  border-top: 1px solid var(--arkade-border-color);
}

.history-panel__head {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 10px 14px;
  flex-wrap: wrap;
  margin-bottom: 12px;
}

.history-panel__title-row {
  display: flex;
  align-items: center;
  gap: 10px;
  flex-wrap: wrap;
}

.history-panel__title-row h2 {
  margin: 0;
  font-size: 15px;
  font-weight: 600;
  color: var(--arkade-text-primary);
}

.history-panel__agent-select {
  width: 210px;
}

.history-panel__controls {
  display: flex;
  align-items: center;
  gap: 8px;
  flex-wrap: wrap;
}

.history-panel__custom {
  display: flex;
  align-items: center;
  gap: 6px;
  flex-wrap: wrap;
}

.history-panel__alert {
  margin-bottom: 12px;
}

.history-panel__summary {
  display: grid;
  grid-template-columns: repeat(auto-fit, minmax(210px, 1fr));
  gap: 10px;
  margin-bottom: 12px;
}

.summary-chip {
  padding: 9px 12px;
  border: 1px solid var(--arkade-border-color);
  border-radius: 8px;
  background: var(--arkade-surface-bg);
  display: flex;
  flex-direction: column;
  gap: 3px;
}

.summary-chip__label {
  font-size: 11.5px;
  color: var(--arkade-text-tertiary);
}

.summary-chip__value {
  font-size: 13px;
  font-weight: 600;
  color: var(--arkade-text-primary);
  font-variant-numeric: tabular-nums;
}

.summary-chip__sub {
  font-size: 11px;
  font-weight: 400;
  color: var(--arkade-text-tertiary);
}

.history-grid {
  display: grid;
  grid-template-columns: repeat(2, minmax(0, 1fr));
  gap: 12px;
}

.chart-card {
  padding: 12px 14px 8px;
  border: 1px solid var(--arkade-border-color);
  border-radius: 10px;
  background: var(--arkade-surface-bg);
}

.chart-card__head {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 8px;
  margin-bottom: 6px;
}

.chart-card__head h3 {
  margin: 0;
  font-size: 13px;
  font-weight: 600;
  color: var(--arkade-text-primary);
}

.chart-card__legend {
  display: inline-flex;
  align-items: center;
  gap: 8px;
  font-size: 11.5px;
  color: var(--arkade-text-secondary);
}

.chart-card__legend i {
  display: inline-block;
  width: 8px;
  height: 8px;
  border-radius: 50%;
  margin-right: 3px;
}

@media (max-width: 900px) {
  .history-grid {
    grid-template-columns: minmax(0, 1fr);
  }
}
</style>
