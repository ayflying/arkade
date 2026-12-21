<script setup lang="ts">
import { computed } from 'vue'
import type { FleetMetrics } from './fleetMetrics'
import { formatBytes } from '@/utils/formatSize'

const props = defineProps<{ metrics: FleetMetrics }>()

const items = computed(() => {
  const { online, total, average, sampled, memory, disk } = props.metrics
  function usage(label: string, value: FleetMetrics['memory'], color: string) {
    return { label, percent: value.percent, color, text: '', hint: value.total
      ? `${formatBytes(value.used)} / ${formatBytes(value.total)}（${value.count} 台）` : '暂无采样' }
  }
  return [
    { label: '在线服务器', percent: total ? online / total * 100 : null, text: `${online} / ${total}`,
      hint: `共 ${total} 台服务器`, color: 'var(--arkade-success)' },
    { label: '平均 CPU 使用率', percent: average, text: '', hint: sampled ? `${sampled} 台已采样` : '暂无采样', color: 'var(--arkade-primary)' },
    usage('内存使用率', memory, 'light-dark(#118d94, #46c6cc)'),
    usage('监控分区使用率', disk, 'light-dark(#647da7, #9fb6db)')
  ]
})
</script>

<template>
  <section class="metrics" aria-label="全部服务器资源汇总">
    <div v-for="item in items" :key="item.label" class="metric">
      <span>{{ item.label }}</span>
      <div class="metric__value">
        <strong>{{ item.text || (item.percent === null ? '—' : `${item.percent.toFixed(1)}%`) }}</strong>
        <span v-if="item.percent !== null" class="cells" aria-hidden="true" :style="{ color: item.color }">
          <i v-for="index in 24" :key="index" :class="{ full: index <= Math.round(item.percent * 0.24) }" />
        </span>
      </div>
      <small>{{ item.hint }}</small>
    </div>
  </section>
</template>

<style scoped>
.metrics {
  display: grid;
  grid-template-columns: repeat(4, minmax(0, 1fr));
  padding: 24px 0;
  border-block: 1px solid var(--arkade-border-color);
  color: var(--arkade-text-secondary);
  font-variant-numeric: tabular-nums;
}
.metric { padding-inline: 2cqi; container-type: inline-size; }
.metric + .metric { border-inline-start: 1px solid var(--arkade-border-color); }
.metric:first-child { padding-inline-start: 0; }
.metric:last-child { padding-inline-end: 0; }
.metric__value { display: flex; align-items: center; justify-content: space-between; gap: 6px; margin: 6px 0; }
strong { font: 700 clamp(22px, 14cqi, 31px)/1.32 'Segoe UI', sans-serif; color: var(--arkade-text-primary); overflow-wrap: anywhere; }
small { font-size: 13px; }
.cells { width: min(40%, 108px); display: grid; grid-template-columns: repeat(8, 1fr); gap: 3px; flex-shrink: 0; }
i { aspect-ratio: 1; background: var(--arkade-border-color); border-radius: 2px; }
.full { background: currentColor; }
@container (max-width: 820px) {
  .metrics { grid-template-columns: repeat(2, minmax(0, 1fr)); padding: 16px 0; row-gap: 20px; }
  .metric:nth-child(odd) { border: 0; padding-inline-start: 0; }
  .metric:nth-child(even) { padding-inline-end: 0; }
}
@container (max-width: 175px) { .cells { display: none; } }
</style>
