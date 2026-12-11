<script setup lang="ts">
import { computed, onMounted, onScopeDispose, ref, shallowRef } from 'vue'
import { useRouter } from 'vue-router'
import { NAlert, NButton, NSkeleton, NTag } from 'naive-ui'
import { listAgents } from '@/api/agents'
import EmptyState from '@/components/common/EmptyState.vue'
import PageHeader from '@/components/common/PageHeader.vue'
import HostMetricHistoryPanel from '@/components/overview/HostMetricHistoryPanel.vue'
import ServerHealthCard from '@/components/overview/ServerHealthCard.vue'
import { usePolling } from '@/composables/usePolling'
import type { Agent } from '@/types/agent'
import { ApiError } from '@/types/api'
import { agentDisplayName } from '@/utils/agentDisplay'
import { getAgentHealth, HEALTH_STATES, sampleExpiresAt } from '@/utils/dashboardHealth'
import { formatAbsoluteTime } from '@/utils/formatTime'

const router = useRouter()
const agents = shallowRef<Agent[] | null>(null)
const receivedAt = ref(0)
const now = ref(Date.now())
const refreshing = ref(false)
const errorText = ref('')
const trendAgentId = ref('')
const historyAnchor = ref<HTMLElement | null>(null)
const rows = computed(() => (agents.value ?? [])
  .map((agent) => getAgentHealth(agent, now.value, receivedAt.value))
  .sort((a, b) => a.rank - b.rank || agentDisplayName(a.agent).localeCompare(agentDisplayName(b.agent), 'zh-CN') || a.agent.id.localeCompare(b.agent.id)))
const breakdown = computed(() => {
  const counts = new Map<string, number>()
  for (const { state } of rows.value) counts.set(state.key, (counts.get(state.key) ?? 0) + 1)
  return HEALTH_STATES.flatMap((state) => counts.has(state.key) ? [{ ...state, count: counts.get(state.key)! }] : [])
})
let listController: AbortController | undefined
let expiryTimer: ReturnType<typeof setTimeout> | undefined

function pickDefaultTrendAgent(list: Agent[]): void {
  if (list.length === 0) {
    trendAgentId.value = ''
    return
  }
  if (trendAgentId.value && list.some((a) => a.id === trendAgentId.value)) return
  const firstOnline = list.find((a) => a.status === 'online' && a.disabled !== true)
  trendAgentId.value = (firstOnline ?? list[0]).id
}

function handleSelectTrend(agentId: string): void {
  trendAgentId.value = agentId
  historyAnchor.value?.scrollIntoView({ behavior: 'smooth', block: 'start' })
}

// One local expiry timer, no extra network requests and no per-row timers.
function updateClock(): void {
  clearTimeout(expiryTimer)
  now.value = Date.now()
  let next = Infinity
  for (const agent of agents.value ?? []) {
    if (agent.status !== 'online' || agent.disabled === true) continue
    const expires = sampleExpiresAt(agent.sampled_at, receivedAt.value)
    if (expires > now.value) next = Math.min(next, expires)
  }
  if (Number.isFinite(next)) expiryTimer = setTimeout(updateClock, next - now.value)
}

async function refresh(): Promise<void> {
  const controller = new AbortController()
  listController = controller
  refreshing.value = true
  try {
    const list = await listAgents({ signal: controller.signal, cache: 'no-store' })
    if (controller.signal.aborted) return
    receivedAt.value = Date.now()
    agents.value = list
    pickDefaultTrendAgent(list)
    updateClock()
    errorText.value = ''
  } catch (err) {
    if (controller.signal.aborted) return
    if (err instanceof ApiError && (err.status === 401 || err.status === 403)) {
      agents.value = null
    }
    errorText.value = err instanceof ApiError ? err.message : '无法读取服务器列表'
    throw err
  } finally {
    if (!controller.signal.aborted) refreshing.value = false
  }
}

const { trigger } = usePolling(refresh, { name: 'dashboard', interval: 30_000, immediate: false })
onMounted(() => { void trigger() })
onScopeDispose(() => {
  listController?.abort()
  clearTimeout(expiryTimer)
})
</script>

<template>
  <div class="dashboard">
    <page-header title="仪表盘" subtitle="查看有权访问的服务器、引擎状态和主机资源采样。">
      <template #actions>
        <n-button size="small" :loading="refreshing" @click="trigger()">刷新</n-button>
      </template>
    </page-header>

    <n-alert v-if="errorText" :type="agents ? 'warning' : 'error'" title="未能刷新服务器健康" role="alert">
      {{ errorText }}。{{ agents ? '服务器状态为上次查询结果，不代表当前状态。' : '请点击刷新重试。' }}
    </n-alert>

    <div v-if="agents === null && !errorText" class="fleet__skeleton">
      <n-skeleton v-for="i in 4" :key="i" height="196px" :sharp="false" />
    </div>

    <empty-state v-else-if="agents?.length === 0" description="暂无可访问的服务器。可在服务器页查看接入方式，或联系管理员确认授权。">
      <template #extra><n-button size="small" @click="router.push({ name: 'agents' })">查看服务器</n-button></template>
    </empty-state>

    <template v-if="agents?.length">
      <section class="fleet" aria-labelledby="fleet-heading">
        <header class="fleet__toolbar">
          <div class="fleet__title">
            <h2 id="fleet-heading">服务器健康</h2>
            <span class="fleet__total"><strong>{{ agents.length }}</strong> 台</span>
            <ul class="fleet__summary" aria-label="各健康状态的服务器数量">
              <li v-for="state in breakdown" :key="state.key">
                <n-tag :type="state.tone" :bordered="false" size="small" round>
                  {{ state.label }} <b>{{ state.count }}</b>
                </n-tag>
              </li>
            </ul>
          </div>
          <span class="fleet__updated">
            {{ errorText ? '上次成功查询' : '列表更新' }}：{{ formatAbsoluteTime(receivedAt / 1000) }}
          </span>
        </header>

        <ul class="fleet__grid" aria-label="服务器健康列表，离线与异常优先">
          <server-health-card
            v-for="row in rows"
            :key="row.agent.id"
            :row="row"
            :error-text="errorText"
            :selected="row.agent.id === trendAgentId"
            @select-trend="handleSelectTrend"
          />
        </ul>
      </section>

      <div ref="historyAnchor">
        <host-metric-history-panel
          v-if="agents?.length"
          :agents="agents"
          :active-agent-id="trendAgentId"
          @update:active-agent-id="trendAgentId = $event"
        />
      </div>
    </template>
  </div>
</template>

<style scoped>
.dashboard {
  container-type: inline-size;
}

.dashboard > .n-alert {
  margin-bottom: 14px;
}

.fleet__skeleton {
  display: grid;
  grid-template-columns: repeat(auto-fill, minmax(260px, 1fr));
  gap: 12px;
}

.fleet__toolbar {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 8px 16px;
  flex-wrap: wrap;
  margin-bottom: 12px;
}

.fleet__title {
  display: flex;
  align-items: center;
  gap: 8px 10px;
  flex-wrap: wrap;
}

.fleet__title h2 {
  margin: 0;
  font-size: 15px;
  font-weight: 600;
  color: var(--arkade-text-primary);
}

.fleet__total {
  font-size: 12.5px;
  color: var(--arkade-text-secondary);
  font-variant-numeric: tabular-nums;
}

.fleet__total strong {
  color: var(--arkade-text-primary);
  font-size: 14px;
}

.fleet__summary {
  display: flex;
  align-items: center;
  gap: 6px;
  flex-wrap: wrap;
  list-style: none;
  margin: 0;
  padding: 0;
}

.fleet__summary b {
  margin-inline-start: 4px;
}

.fleet__updated {
  font-size: 12px;
  color: var(--arkade-text-tertiary);
  font-variant-numeric: tabular-nums;
}

.fleet__grid {
  display: grid;
  grid-template-columns: repeat(auto-fill, minmax(260px, 1fr));
  gap: 12px;
  list-style: none;
  margin: 0;
  padding: 0;
}

@container (max-width: 560px) {
  .fleet__grid,
  .fleet__skeleton {
    grid-template-columns: minmax(0, 1fr);
  }
}
</style>
