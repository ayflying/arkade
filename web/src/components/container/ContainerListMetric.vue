<script setup lang="ts">
import { computed, shallowRef, watch } from 'vue'
import type { ContainerMetricSample, ContainerMetricsStatus } from '@/types/containerMetrics'
import { containerMetricsStatusText, formatContainerMetrics } from '@/utils/containerMetrics'

const props = defineProps<{
  group: 'cpu' | 'memory'
  sample?: ContainerMetricSample
  emptyStatus: ContainerMetricsStatus
  stale: boolean
}>()

const values = computed(() => props.sample && formatContainerMetrics(props.sample))
// 仅用本行可见期间收到的真实样本，不逐容器发请求，不把缺失补成 0。
const history = shallowRef<number[]>([])
if (props.group === 'cpu') {
  watch(() => [props.sample?.at, props.stale, props.sample?.stats_available] as const, ([at], prev) => {
    const value = props.sample?.cpu_percent
    if (!at || props.stale || !props.sample?.stats_available || typeof value !== 'number' || !Number.isFinite(value) || value < 0) {
      history.value = []
    } else if (!prev || !prev[0] || at < prev[0]) {
      history.value = [value]
    } else if (at > prev[0] || !history.value.length) {
      history.value = [...history.value.slice(-19), value]
    }
  }, { immediate: true })
}
const points = computed(() => {
  const peak = Math.max(1, ...history.value)
  return history.value.map((value, i, items) => `${i * 54 / (items.length - 1)},${18 - value * 16 / peak}`).join(' ')
})
</script>

<template>
  <small v-if="!values">{{ containerMetricsStatusText[emptyStatus] }}</small>
  <template v-else>
    <small v-if="stale">已过期</small>
    <small v-if="values.resourceNote">暂不可用</small>
    <div v-else class="reading">
      {{ values[group] }}
      <svg v-if="history.length > 1" viewBox="0 0 54 20" aria-hidden="true">
        <polygon :points="`0,20 ${points} 54,20`" fill="currentColor" opacity=".09" />
        <polyline :points="points" stroke="currentColor" stroke-width="1.5" fill="none" />
      </svg>
    </div>
  </template>
</template>

<style scoped>
.reading { display: flex; align-items: center; gap: 8px; white-space: nowrap; font-variant-numeric: tabular-nums; }
svg { width: 54px; min-width: 0; color: var(--arkade-primary); }
small { display: block; font-size: 12px; color: var(--arkade-text-secondary); }
</style>
