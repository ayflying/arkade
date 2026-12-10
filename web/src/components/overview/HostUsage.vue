<script setup lang="ts">
/**
 * 紧凑型资源占比读数与进度条（CPU / 内存 / 磁盘）。
 *
 * 视觉形式：单行「标签：摘要文本（占比）」+ 紧贴下方的细进度条，
 * 颜色按 70% / 90% 阈值切换绿/橙/红，方便在一屏多卡中快速扫读热点主机。
 * 缺失采样时显示「无数据」而不伪造 0%。
 */
import { computed } from 'vue'
import type { HostByteUsage } from '@/types/agent'
import { usageBarTone } from '@/utils/dashboardHealth'
import { formatBytes } from '@/utils/formatSize'

const props = defineProps<{
  label: string
  cpuPercent?: number
  cpuCores?: number
  usage?: HostByteUsage
  /** 可选前缀，例如磁盘挂载标识 `[/]` 或 `[监控分区]` */
  prefix?: string
}>()

const percent = computed(() => {
  if (props.usage) return (props.usage.used_bytes / props.usage.total_bytes) * 100
  return props.cpuPercent
})

const clampedPercent = computed(() => {
  if (percent.value === undefined) return 0
  return Math.max(0, Math.min(100, percent.value))
})

const percentText = computed(() => {
  if (percent.value === undefined) return ''
  return `${Number(percent.value.toFixed(1))}%`
})

const tone = computed(() => (percent.value === undefined ? 'success' : usageBarTone(percent.value)))

const summaryText = computed(() => {
  if (props.usage && percent.value !== undefined) {
    const cap = `${formatBytes(props.usage.used_bytes)} / ${formatBytes(props.usage.total_bytes)} (${percentText.value})`
    return props.prefix ? `${props.prefix} ${cap}` : cap
  }
  if (percent.value !== undefined) {
    if (props.cpuCores !== undefined) {
      return `${props.cpuCores}核 (${percentText.value})`
    }
    return percentText.value
  }
  if (props.cpuCores !== undefined) {
    return `${props.cpuCores}核（等待采样）`
  }
  return ''
})
</script>

<template>
  <div class="host-usage">
    <div class="host-usage__reading">
      <span class="host-usage__label">{{ props.label }}：</span>
      <span v-if="summaryText" class="host-usage__value" :title="summaryText">{{ summaryText }}</span>
      <span v-else class="host-usage__empty">无数据</span>
    </div>
    <div class="host-usage__track" aria-hidden="true">
      <div
        v-if="percent !== undefined"
        class="host-usage__fill"
        :class="`host-usage__fill--${tone}`"
        :style="{ width: `${clampedPercent}%` }"
      />
    </div>
  </div>
</template>

<style scoped>
.host-usage {
  min-width: 0;
  font-size: 12px;
  line-height: 1.4;
  font-variant-numeric: tabular-nums;
}

.host-usage__reading {
  display: flex;
  align-items: baseline;
  gap: 2px;
  margin-bottom: 5px;
  white-space: nowrap;
  overflow: hidden;
}

.host-usage__label {
  flex-shrink: 0;
  color: var(--arkade-text-secondary);
}

.host-usage__value {
  min-width: 0;
  overflow: hidden;
  text-overflow: ellipsis;
  color: var(--arkade-text-primary);
}

.host-usage__empty {
  color: var(--arkade-text-tertiary);
}

.host-usage__track {
  overflow: hidden;
  height: 5px;
  border-radius: 999px;
  background: var(--arkade-border-color);
}

.host-usage__fill {
  height: 100%;
  border-radius: 999px;
  transition: width 0.25s ease;
}

.host-usage__fill--success {
  background: var(--arkade-success);
}

.host-usage__fill--warning {
  background: var(--arkade-warning);
}

.host-usage__fill--danger {
  background: var(--arkade-danger);
}
</style>
