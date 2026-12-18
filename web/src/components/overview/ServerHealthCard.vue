<script setup lang="ts">
/**
 * 仪表盘单台服务器监控卡片
 *
 * 视觉结构对齐高密度运维总览：
 * - 顶部：服务器显示名（点击进编排）+ `[地址/标识]` 副标 + 状态徽章 + 服务器设置图标；
 * - 主体：负载 / 网络（↑ 发送 ↓ 接收）/ CPU / 内存 / 磁盘（无宿主机盘挂载时平滑展示磁盘 IO）；
 * - 离线或引擎异常节点使用柔和危险底色，确保多机同屏时第一时间识别故障机。
 */
import { computed } from 'vue'
import { NTag } from 'naive-ui'
import AppIcon from '@/components/common/AppIcon.vue'
import HostUsage from '@/components/overview/HostUsage.vue'
import { agentDisplayName } from '@/utils/agentDisplay'
import { formatHostSubtitle } from '@/utils/dashboardHealth'
import type { AgentHealthRow } from '@/utils/dashboardHealth'
import { formatBytes } from '@/utils/formatSize'
import { formatAbsoluteTime } from '@/utils/formatTime'

const props = defineProps<{
  row: AgentHealthRow
  errorText: string
  selected?: boolean
}>()

const emit = defineEmits<{
  'select-trend': [agentId: string]
}>()

const displayName = computed(() => agentDisplayName(props.row.agent))
const subtitle = computed(() => formatHostSubtitle(props.row.agent))
const isDangerCard = computed(() => props.row.state.key === 'offline' || props.row.state.key === 'engine-error')
const showMetrics = computed(() => Boolean(props.row.sample) && !props.errorText)

const loadText = computed(() => {
  const load = props.row.sample?.loadAvg
  if (!load) return ''
  return `${load[0].toFixed(2)} / ${load[1].toFixed(2)} / ${load[2].toFixed(2)}`
})

const badgeLabel = computed(() => {
  if (props.row.state.key === 'ready') {
    return props.row.agent.version ? `v${props.row.agent.version}` : '在线'
  }
  return props.row.state.label
})

const badgeType = computed(() => (props.row.state.key === 'ready' ? 'default' : props.row.state.tone))

const fallbackMessage = computed(() => {
  if (props.errorText) return '当前用量未确认，请稍后刷新重试'
  switch (props.row.state.key) {
    case 'offline':
      return '[离线] 节点连接已断开'
    case 'engine-error':
      return '[引擎异常] 容器运行时不可达'
    case 'pending':
      return '待接入：尚未收到节点首次连接'
    case 'upgrading':
      return '节点正在执行版本升级…'
    case 'disabled':
      return '节点已被管理员禁用'
    case 'no-data':
      return props.row.runtimeOk === true ? '在线（引擎可达），等待主机资源采样…' : '在线，暂无有效主机资源采样'
    default:
      return '当前无可用主机资源采样'
  }
})
</script>

<template>
  <li
    class="server-card"
    :class="{
      'server-card--danger': isDangerCard,
      'server-card--selected': props.selected === true
    }"
    :data-state="props.row.state.key"
  >
    <header class="server-card__head">
      <div class="server-card__title-group">
        <router-link
          class="server-card__name"
          :to="{ name: props.row.agent.runtime === 'kubernetes' ? 'agent-k8s-stacks' : 'agent-stacks', params: { id: props.row.agent.id } }"
          :title="displayName"
        >
          {{ displayName }}
        </router-link>
        <span class="server-card__sub" :title="subtitle">[{{ subtitle }}]</span>
      </div>
      <div class="server-card__actions">
        <button
          type="button"
          class="server-card__trend-btn"
          :class="{ 'server-card__trend-btn--active': props.selected === true }"
          title="查看该服务器的 24 小时–30 天每小时趋势曲线"
          @click="emit('select-trend', props.row.agent.id)"
        >
          曲线
        </button>
        <n-tag class="server-card__badge" :type="badgeType" size="small" :bordered="false">
          {{ badgeLabel }}
        </n-tag>
        <router-link
          class="server-card__gear"
          :to="{ name: 'agents' }"
          title="前往服务器管理"
          aria-label="前往服务器管理"
        >
          <app-icon name="settings" class="server-card__gear-icon" />
        </router-link>
      </div>
    </header>

    <div v-if="showMetrics && props.row.sample" class="server-card__body">
      <div v-if="props.row.state.key === 'engine-error'" class="server-card__inline-alert">
        [引擎异常] 容器运行时不可达，以下仅为主机采样
      </div>

      <div class="metric-line">
        <span class="metric-line__label">负载：</span>
        <span v-if="loadText" class="metric-line__value">{{ loadText }}</span>
        <span v-else class="metric-line__muted">暂无</span>
      </div>

      <div class="metric-line">
        <span class="metric-line__label">网络：</span>
        <template v-if="props.row.sample.network">
          <span class="rate-chip">
            <span class="rate-arrow rate-arrow--up" aria-label="上传">↑</span>
            {{ formatBytes(props.row.sample.network.tx) }}/s
          </span>
          <span class="rate-chip">
            <span class="rate-arrow rate-arrow--down" aria-label="下载">↓</span>
            {{ formatBytes(props.row.sample.network.rx) }}/s
          </span>
        </template>
        <span v-else class="metric-line__muted">无数据</span>
      </div>

      <host-usage
        label="CPU"
        :cpu-percent="props.row.sample.cpuPercent"
        :cpu-cores="props.row.sample.cpuCores"
      />

      <host-usage label="内存" :usage="props.row.sample.memory" />

      <host-usage
        v-if="props.row.sample.disk"
        label="磁盘"
        :prefix="props.row.sample.disk.scope === 'host_filesystem' ? '[监控分区]' : '[/]'"
        :usage="props.row.sample.disk"
      />
      <div v-else-if="props.row.sample.diskIO" class="metric-line">
        <span class="metric-line__label">磁盘 IO：</span>
        <span class="rate-chip">
          <span class="rate-arrow rate-arrow--down">读</span>
          {{ formatBytes(props.row.sample.diskIO.read) }}/s
        </span>
        <span class="rate-chip">
          <span class="rate-arrow rate-arrow--up">写</span>
          {{ formatBytes(props.row.sample.diskIO.write) }}/s
        </span>
      </div>
      <host-usage v-else label="磁盘" />

      <footer class="server-card__foot">
        <span v-if="props.row.sample.disk && props.row.sample.diskIO" class="server-card__io-mini">
          IO 读 {{ formatBytes(props.row.sample.diskIO.read) }}/s · 写 {{ formatBytes(props.row.sample.diskIO.write) }}/s
        </span>
        <span v-else />
        <span class="server-card__time" :title="`采样时间：${formatAbsoluteTime(props.row.agent.sampled_at)}`">
          {{ formatAbsoluteTime(props.row.agent.sampled_at) }}
        </span>
      </footer>
    </div>

    <div v-else class="server-card__offline">
      <p class="server-card__offline-msg" :class="{ 'server-card__offline-msg--danger': isDangerCard }">
        {{ fallbackMessage }}
      </p>
      <p class="server-card__offline-meta">
        <template v-if="props.row.agent.last_seen > 0">
          最后心跳：{{ formatAbsoluteTime(props.row.agent.last_seen) }}
        </template>
        <template v-else>无心跳记录</template>
      </p>
    </div>
  </li>
</template>

<style scoped>
.server-card {
  display: flex;
  flex-direction: column;
  min-width: 0;
  padding: 14px 16px 12px;
  border-radius: 10px;
  border: 1px solid var(--arkade-border-color);
  background: var(--arkade-surface-bg);
  transition: border-color 0.15s ease, box-shadow 0.15s ease;
}

.server-card:hover {
  border-color: var(--arkade-border-strong);
  box-shadow: 0 2px 10px rgba(0, 0, 0, 0.04);
}

.server-card--selected {
  border-color: var(--arkade-primary);
  box-shadow: 0 0 0 1px color-mix(in srgb, var(--arkade-primary) 26%, transparent);
}

.server-card__trend-btn {
  padding: 2px 7px;
  border-radius: 5px;
  border: 1px solid var(--arkade-border-color);
  background: transparent;
  font-size: 11px;
  line-height: 1.4;
  color: var(--arkade-text-secondary);
  cursor: pointer;
  transition: color 0.15s ease, border-color 0.15s ease, background-color 0.15s ease;
}

.server-card__trend-btn:hover,
.server-card__trend-btn--active {
  color: var(--arkade-primary);
  border-color: color-mix(in srgb, var(--arkade-primary) 45%, var(--arkade-border-color));
  background: color-mix(in srgb, var(--arkade-primary) 8%, transparent);
}

.server-card--danger {
  background: var(--arkade-danger-soft-bg);
  border-color: color-mix(in srgb, var(--arkade-danger) 28%, var(--arkade-border-color));
}

.server-card--danger:hover {
  border-color: color-mix(in srgb, var(--arkade-danger) 48%, var(--arkade-border-color));
}

.server-card__head {
  display: flex;
  align-items: flex-start;
  justify-content: space-between;
  gap: 8px;
  margin-bottom: 12px;
}

.server-card__title-group {
  min-width: 0;
  display: flex;
  flex-direction: column;
  gap: 2px;
}

.server-card__name {
  font-size: 14px;
  font-weight: 600;
  line-height: 1.35;
  color: var(--arkade-text-primary);
  text-decoration: none;
  white-space: nowrap;
  overflow: hidden;
  text-overflow: ellipsis;
}

.server-card__name:hover {
  color: var(--arkade-primary);
}

.server-card__sub {
  font-size: 11.5px;
  line-height: 1.3;
  font-family: var(--arkade-mono-font);
  color: var(--arkade-text-tertiary);
  white-space: nowrap;
  overflow: hidden;
  text-overflow: ellipsis;
}

.server-card__actions {
  flex-shrink: 0;
  display: flex;
  align-items: center;
  gap: 6px;
}

.server-card__badge {
  font-size: 11px;
}

.server-card__gear {
  display: inline-flex;
  align-items: center;
  justify-content: center;
  width: 22px;
  height: 22px;
  border-radius: 5px;
  color: var(--arkade-primary);
  opacity: 0.78;
  transition: opacity 0.15s ease, background-color 0.15s ease;
}

.server-card__gear:hover {
  opacity: 1;
  background: var(--arkade-surface-bg-hover);
}

.server-card__gear-icon {
  width: 15px;
  height: 15px;
}

.server-card__body {
  display: flex;
  flex-direction: column;
  gap: 8px;
  flex: 1;
}

.server-card__inline-alert {
  padding: 4px 8px;
  border-radius: 5px;
  font-size: 11.5px;
  color: var(--arkade-danger);
  background: var(--arkade-danger-soft-bg);
}

.metric-line {
  display: flex;
  align-items: baseline;
  flex-wrap: wrap;
  gap: 2px 10px;
  font-size: 12px;
  line-height: 1.45;
  font-variant-numeric: tabular-nums;
}

.metric-line__label {
  color: var(--arkade-text-secondary);
}

.metric-line__value {
  color: var(--arkade-text-primary);
}

.metric-line__muted {
  color: var(--arkade-text-tertiary);
}

.rate-chip {
  display: inline-flex;
  align-items: baseline;
  gap: 3px;
  color: var(--arkade-text-primary);
}

.rate-arrow {
  font-weight: 600;
}

.rate-arrow--up {
  color: var(--arkade-warning);
}

.rate-arrow--down {
  color: var(--arkade-primary);
}

.server-card__foot {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 8px;
  margin-top: auto;
  padding-top: 6px;
  border-top: 1px solid var(--arkade-border-color);
  font-size: 11px;
  color: var(--arkade-text-tertiary);
  font-variant-numeric: tabular-nums;
}

.server-card__io-mini {
  min-width: 0;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}

.server-card__time {
  flex-shrink: 0;
}

.server-card__offline {
  display: flex;
  flex-direction: column;
  gap: 6px;
  padding-top: 4px;
  font-size: 12px;
  line-height: 1.5;
}

.server-card__offline-msg {
  margin: 0;
  color: var(--arkade-text-secondary);
}

.server-card__offline-msg--danger {
  color: var(--arkade-danger);
  font-weight: 500;
}

.server-card__offline-meta {
  margin: 0;
  font-size: 11.5px;
  color: var(--arkade-text-tertiary);
  font-variant-numeric: tabular-nums;
}
</style>
