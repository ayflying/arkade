<script setup lang="ts">
/**
 * 服务器（Agent）列表页
 *
 * 职责边界：
 * - 数据来自 useAgentsStore（全局缓存），并每 5 秒静默轮询一次，
 *   让「待接入」在用户部署完 Agent 后能自己变成「在线」；
 * - 行操作：查看容器、编辑、重置密钥、禁用/启用、删除；
 * - 「添加服务器」= 预创建一条 pending 记录 + 生成专属密钥，
 *   用户拿密钥去目标服务器上启动 Agent，连上后由 pending 变 online。
 *
 * 点击行进入容器页的取舍：离线服务器也允许进入（数据是 Hub 缓存的，仍可查看），
 * 只是页内的启停按钮会被禁用；如果连查看都不给，用户就完全看不到离线机器上的容器了。
 * pending 服务器例外：它从未连过，进去必然是空列表，所以行操作里禁用该入口。
 *
 * ## 密钥的持有位置
 * 密钥只在 `pendingEnrollment` 这一个 ref 里，且仅在弹窗打开期间有值。
 * 弹窗关闭（含组件卸载）立即置空。不写 Store、不写 storage、不进 URL。
 */
import { computed, onMounted, onUnmounted, ref } from 'vue'
import { useRouter } from 'vue-router'
import { NAlert, NButton, NDataTable, NTag, NTooltip } from 'naive-ui'
import AddAgentModal from '@/components/agent/AddAgentModal.vue'
import AgentEditModal from '@/components/agent/AgentEditModal.vue'
import EnrollmentTokenModal from '@/components/agent/EnrollmentTokenModal.vue'
import EmptyState from '@/components/common/EmptyState.vue'
import PageHeader from '@/components/common/PageHeader.vue'
import { agentRowProps, createAgentColumns } from '@/composables/agentColumns'
import { usePolling } from '@/composables/usePolling'
import { useResponsiveColumns } from '@/utils/responsiveColumns'
import { deleteAgent, disableAgent, enableAgent, renewAgentEnrollment, getAgentSelfUpdateStatus, listAgents, resetAgentToken, selfUpdateAgent } from '@/api/agents'
import { useAgentsStore } from '@/stores/agents'
import type { Agent, CreateAgentResponse, Enrollment } from '@/types/agent'
import { ApiError } from '@/types/api'
import { agentDisplayName, isAgentDisabled } from '@/utils/agentDisplay'
import {
  executeBatchSelfUpdate,
  formatBatchSelfUpdateConfirm,
  selectBatchSelfUpdateTargets,
  summarizeBatchSelfUpdate,
  type BatchSubmitOutcome,
  type BatchWatchOutcome
} from '@/utils/agentBatchSelfUpdate'
import {
  formatForceRetrySelfUpdateConfirm,
  isSelfUpdateSubmissionUnconfirmed,
  watchAgentSelfUpdate
} from '@/utils/agentSelfUpdate'
import { confirmAction } from '@/utils/confirm'
import { toastError, toastSuccess, toastWarning } from '@/utils/feedback'

const store = useAgentsStore()
const router = useRouter()

/** 正在跳转的 agentId，用于按钮 loading，防止连点重复 push 路由 */
const enteringId = ref('')
/**
 * 正在执行写操作的 agentId（删除/禁用/启用/重置密钥）。
 *
 * 只占用**这一台**服务器的行操作：不同服务器互不影响，可以同时各做各的。
 * 更新用单独的集合（见 updatingIds），因为它的观察期较长，且只应锁住「更新」本身。
 */
const busyId = ref('')
/**
 * 正在更新中的服务器 id 集合。
 *
 * 按 id 记录而不是单一标记：同时更新多台服务器天然互不影响，
 * 只禁用各自那一行的「更新」，原因见 handleSelfUpdate 的说明。
 */
const updatingIds = ref(new Set<string>())
/**
 * 每台服务器自己的观察信号：切走页面时统一中止，不会影响其它服务器。
 *
 * 曾在途的观察只占它自己那一行，不会让别的行进入 loading。
 */
const selfUpdateObservers = new Map<string, AbortController>()

/** 一键批量更新进度（不阻断单行其它操作，但禁止重复触发新一轮批量更新） */
const batchUpdating = ref(false)
const batchTotal = ref(0)
const batchCompleted = ref(0)

/** 当前可一键更新的在线远程 Agent 与跳过统计（不包含 Hub 本机） */
const batchSelection = computed(() =>
  selectBatchSelfUpdateTargets(store.agents, updatingIds.value, busyId.value)
)

const batchUpdateDisabled = computed(
  () => batchUpdating.value || store.loading || batchSelection.value.targets.length === 0
)

const batchUpdateLabel = computed(() => {
  if (batchUpdating.value) return `更新中 (${batchCompleted.value}/${batchTotal.value})`
  const count = batchSelection.value.targets.length
  return count > 0 ? `一键更新 Agent (${count})` : '一键更新 Agent'
})

const batchUpdateHint = computed(() => {
  if (batchUpdating.value) {
    return `正在批量更新 ${batchTotal.value} 台远程 Agent（已完成 ${batchCompleted.value}/${batchTotal.value}）`
  }
  const count = batchSelection.value.targets.length
  if (count > 0) {
    return `一键更新 ${count} 台在线且未禁用的远程 Agent（不包含 Hub 本机）`
  }
  if (batchSelection.value.skipped.updating > 0) {
    return '当前所有在线远程 Agent 均已在更新中'
  }
  return '当前没有可更新的在线远程 Agent（一键更新不包含 Hub 本机）'
})

/** 编辑弹窗 */
const editShow = ref(false)
const editingAgent = ref<Agent | null>(null)

/** 添加服务器（预创建）弹窗 */
const addShow = ref(false)

/** 密钥展示弹窗 */
const tokenShow = ref(false)
/**
 * 一次性密钥。
 *
 * 唯一的持久位置就在这个 ref，且弹窗关闭时必须清空（见 handleTokenClosed）。
 * 也不要打印它——一旦进控制台就等于泄漏。
 */
const pendingEnrollment = ref<Enrollment | null>(null)
/** 密钥所属服务器的显示名，用于生成编排里的 AGENT_NAME */
const pendingAgentName = ref('')
/** 本次密钥是「重置」产生的吗（影响文案：旧密钥已失效） */
const tokenIsReset = ref(false)
/**
 * 弹窗里的接入信息是否还能再次查看（即该服务器仍是待接入）。
 *
 * 只影响文案与提示：真正能不能再取，由 Hub 的 pending 判断决定，
 * 前端不据此做任何"缓存"。
 */
const enrollmentRevealable = ref(false)

/**
 * 列定义用 computed 包一层：手机/桌面切换、旋屏时固定列状态要跟着变，
 * 一次性构造的常量在横竖屏切换后仍会保留旧的固定列。
 */
const columns = useResponsiveColumns(computed(() =>
  createAgentColumns({
    onEnter: (agent: Agent) => enterAgent(agent),
    onEdit: (agent: Agent) => openEdit(agent),
    onResetToken: (agent: Agent) => void handleResetToken(agent),
    onToggleDisabled: (agent: Agent) => void handleToggleDisabled(agent),
    onDelete: (agent: Agent) => void handleDelete(agent),
    onSelfUpdate: (agent: Agent) => void handleSelfUpdate(agent),
    onRenewEnrollment: (agent: Agent) => void handleRenewEnrollment(agent),
    isBusy: (agentId: string) => enteringId.value === agentId || busyId.value === agentId,
    isUpdating: (agentId: string) => updatingIds.value.has(agentId)
  })
))

/** 顶部摘要：在线/待接入/禁用/总数，让用户一眼看到整体健康度 */
const summary = computed(() => {
  const total = store.agents.length
  const pending = store.agents.filter((a) => a.status === 'pending').length
  const disabled = store.agents.filter((a) => isAgentDisabled(a)).length
  const pendingText = pending > 0 ? `，待接入 ${pending} 台` : ''
  const disabledText = disabled > 0 ? `，已禁用 ${disabled} 台` : ''
  return `共 ${total} 台，在线 ${store.onlineCount} 台${pendingText}${disabledText}`
})

/**
 * 进入某台服务器：默认落在「容器编排」。
 *
 * 为什么不是容器列表：进服务器通常先看它是怎么部署的（编排定义了所有服务），
 * 再决定要不要进某个容器里翻进程。编排页也顺带是改配置、做自更新的入口。
 *
 * pending 服务器直接拦住：它从未连过，容器与编排都是空的。
 * 光把行内按钮禁用不够——整行可点，用户点名称或空白处照样会进去，
 * 然后看着空列表以为这台机器上什么都没有，其实只是还没接入。
 * 因此这里做最后一道拦截，并给出原因而不是静默无响应。
 */
function enterAgent(agent: Agent): void {
  if (enteringId.value !== '') return
  if (agent.status === 'pending') {
    toastWarning('这台服务器还没有接入过，暂时没有编排信息。请先在服务器上启动 Agent。')
    return
  }
  enteringId.value = agent.id
  const targetRoute = agent.runtime === 'kubernetes' ? 'agent-k8s-stacks' : 'agent-stacks'
  void router.push({ name: targetRoute, params: { id: agent.id } }).finally(() => {
    enteringId.value = ''
  })
}

/** 打开编辑弹窗 */
function openEdit(agent: Agent): void {
  editingAgent.value = agent
  editShow.value = true
}

/**
 * 行点击：整行可点，但需要排除点击按钮/链接自身（它们已 stopPropagation）。
 *
 * pending 行不给 pointer 光标：它点进去只会被 enterAgent 拦下并提示，
 * 光标如果照样变成手型，用户会以为是页面没响应。
 * 用 `not-allowed` 把「这里点了没用」提前表达出来。
 */
function handleRowProps(row: Agent): Record<string, unknown> {
  const isPending = row.status === 'pending'
  return {
    ...agentRowProps(row),
    style: isPending ? 'cursor: not-allowed;' : 'cursor: pointer;',
    title: isPending ? '这台服务器还没有接入，暂时没有容器信息' : undefined,
    onClick: (e: MouseEvent) => {
      // 只在没有阻止冒泡的元素上触发行进入（按钮内部已 stopPropagation）
      const target = e.target
      if (target instanceof Element && target.closest('button, a')) return
      enterAgent(row)
    }
  }
}

/** 手动刷新（本期无 WebSocket 推送，靠用户主动刷新） */
async function handleRefresh(showToast: boolean): Promise<void> {
  const ok = await store.refresh()
  if (ok && showToast) {
    toastSuccess('服务器列表已刷新')
  }
}

/**
 * 删除服务器。
 *
 * 确认文案必须写清「仅移除纳管关系，不删服务器上的任何容器」——
 * 这条不写，用户根本不敢点（这是后端语义，也是最大的误解来源）。
 *
 * ## 关于「删除 vs 禁用」必须讲清楚
 *
 * 删除后会不会重新出现，**取决于这台服务器是用哪种方式接入的**，不能一概而论：
 *
 * - 用**专属密钥**接入的：删掉服务器后密钥即失效，Agent 连不进来，不会自己回来；
 * - 用**旧共享密钥**接入的：共享密钥仍然有效，Agent 断开后会重新注册，
 *   于是「删了又出现」。
 *
 * 前端目前拿不到每台服务器的接入方式（后端列表不返回该字段），
 * 因此这里只能用**条件式表述**把两种情况都说清楚，
 * 而不是像以前那样一律断言「会自动重新连接」——那对专属密钥的场景是错的，
 * 会让用户误以为删不掉，进而反复删除。
 *
 * 真想让某台服务器彻底不能再接入，无论哪种方式都该用**禁用**。
 *
 * 删除后还有两件事必须告诉用户：
 * 1. 后端返回的中文 message（明确说明未删除任何资产），直接展示，不自己重写；
 * 2. `orphan_stacks > 0` 时说明编排配置仍留在 Hub——
 *    注意这与编排列表里的 orphans 方向相反（那边是「Agent 有、Hub 没有」），
 *    不能混用「未纳管」这个词。
 */
async function handleDelete(agent: Agent): Promise<void> {
  if (agent.id === 'agent-local') {
    toastWarning('内置本机不能删除；如需关闭，请修改 Hub 的 local.enabled 配置并重启 Hub。')
    return
  }
  if (busyId.value !== '') return
  const name = agentDisplayName(agent)

  const isOnline = agent.status === 'online'
  const confirmed = await confirmAction({
    title: `确认移除服务器「${name}」？`,
    content: isOnline
      ? '此操作会从 Arkade 移除该服务器，并自动卸载该服务器上的 Arkade Agent（仅删除 Agent 自身容器或工作负载）。\n\n' +
        '服务器上正在运行的业务容器、镜像、网络与数据卷都保持不变，原有的编排配置也会保留在 Hub 服务端。'
      : '此操作会从 Arkade 移除该服务器，不会删除服务器上的任何业务容器、镜像、网络与数据卷。\n\n' +
        '由于该服务器当前离线，不会自动卸载机器上的旧 Agent；若旧 Agent 后续再次启动连接，将因凭据失效直接报异常并停止重试。\n\n' +
        '如果只是想临时暂停纳管，可以改用「禁用」。',
    positiveText: isOnline ? '移除并卸载 Agent' : '移除纳管',
    negativeText: '取消',
    danger: true
  })
  if (!confirmed) return

  busyId.value = agent.id
  try {
    const res = await deleteAgent(agent.id)

    // 优先展示后端给的说明：它才是「到底删了什么」的权威表述
    toastSuccess(res.message || `已移除服务器「${name}」的纳管关系`)

    if (res.orphan_stacks > 0) {
      /*
       * 用词必须区分两种「孤儿」，方向正好相反：
       * - 编排列表里的 orphans = Agent 上有、Hub 里没有（可通过编排页看到并纳管）；
       * - 这里的 orphan_stacks = Hub 里有、但所属服务器已被移除。
       *   删完服务器后界面上已经没有任何入口能访问到这些编排，
       *   所以**不能说「可在编排列表中查看」**——那是骗人的。
       *
       * 也**不能断言「重新接入必然是新身份、旧配置一定恢复不了」**：
       * 这取决于接入方式——共享 token 且 data_dir 持久化时，旧 agent_id 会被复用，
       * 旧配置可能重新关联上；专属密钥接入则基本是新身份。
       * 前端拿不到每台服务器的接入方式，因此只陈述事实（配置仍保留），
       * 把「是否重新关联」交给用户人工确认，不做任何方向的承诺。
       */
      toastWarning(
        `该服务器名下有 ${res.orphan_stacks} 个编排配置仍保留在 Hub 中。` +
        '是否重新关联取决于接入身份：重新添加服务器不会自动认领这些配置，请人工确认。'
      )
    }

    await store.refresh()
  } catch (err) {
    toastError(err instanceof ApiError ? err.message : '移除服务器失败')
  } finally {
    busyId.value = ''
  }
}

/**
 * 提交只代表受理；结合助手结果和服务器版本确认本次更新。
 *
 * ============================ 为什么按 id 而不是单一 busy 标记 ============================
 *
 * 每台服务器是独立的一台机器，更新互不影响；用一个共享标记会让「更新 A」时
 * 整张表的按钮都变成不可用，用户会以为要排队等 A。实际上：
 * - 只有在途的**这台**服务器不能重复点「更新」（防止重复提交同一台）；
 * - 其它服务器、以及本行其它操作都不受影响。
 * 因此这里用 updatingIds 按 id 记录，并在整个观察期（可能一两分钟）结束后才释放。
 */
/** 开始占用某台服务器的更新状态并注册独立观察信号 */
function beginSelfUpdate(agentId: string): AbortController {
  const observer = new AbortController()
  selfUpdateObservers.set(agentId, observer)
  updatingIds.value = new Set(updatingIds.value).add(agentId)
  return observer
}

/** 释放某台服务器的更新状态，不影响其它服务器 */
function releaseSelfUpdate(agentId: string): void {
  selfUpdateObservers.delete(agentId)
  const next = new Set(updatingIds.value)
  next.delete(agentId)
  updatingIds.value = next
}

/** 向单台服务器提交自更新请求（单行与一键更新共用） */
async function submitSingleSelfUpdate(
  agent: Agent,
  signal: AbortSignal,
  force = false
): Promise<BatchSubmitOutcome> {
  let requestId: string | undefined
  try {
    const res = await selfUpdateAgent(agent.id, force ? { force: true } : undefined)
    if (signal.aborted) return { kind: 'cancelled' }
    if (!res.accepted) {
      return {
        kind: 'failed',
        message: res.blockers?.join('；') || res.message || '更新请求未被受理',
        canForceRetry: res.can_force_retry,
        activeHelperName: res.active_helper_name,
        activeHelperState: res.active_helper_state,
        activeHelperAgeSeconds: res.active_helper_age_seconds
      }
    }
    requestId = res.request_id || undefined
    return { kind: 'accepted', requestId }
  } catch (err) {
    if (signal.aborted) return { kind: 'cancelled' }
    if (!(err instanceof ApiError && isSelfUpdateSubmissionUnconfirmed(err.status, err.code))) {
      return {
        kind: 'failed',
        message: err instanceof ApiError ? err.message : '提交更新请求失败'
      }
    }
    // 自更新 Hub 可能打断 POST 应答。没有请求 ID，只观察版本，不能重发写请求。
    return { kind: 'unconfirmed' }
  }
}

/** 持续观察单台服务器的自更新结果并同步刷新该行缓存（单行与一键更新共用） */
async function observeSingleSelfUpdate(
  agent: Agent,
  beforeVersion: string,
  requestId: string | undefined,
  signal: AbortSignal
): Promise<BatchWatchOutcome> {
  const result = await watchAgentSelfUpdate({
    agentId: agent.id,
    beforeVersion,
    requestId,
    signal,
    loadAgents: (readSignal) => listAgents({ signal: readSignal, cache: 'no-store' }),
    loadStatus: (id, readSignal) => getAgentSelfUpdateStatus(agent.id, id, readSignal)
  })
  if (signal.aborted || result.kind === 'cancelled') return { kind: 'cancelled' }
  if (result.kind === 'updated') {
    store.replace(result.agent)
    return { kind: 'updated', agent: result.agent, beforeVersion }
  }
  return result
}

async function handleSelfUpdate(agent: Agent): Promise<void> {
  const name = agentDisplayName(agent)
  if (updatingIds.value.has(agent.id)) return
  if (agent.status !== 'online') {
    toastWarning('服务器当前离线，恢复在线后才能更新。')
    return
  }

  const isK8s = agent.runtime === 'kubernetes'
  const confirmed = await confirmAction({
    title: `确认更新服务器「${name}」的 Arkade 组件？`,
    content: isK8s
      ? '将触发集群内 Arkade Agent 工作负载的滚动更新，拉取最新镜像并替换 Agent Pod。\n\n' +
        '过程中与这台集群的连接可能短暂中断，新 Pod 上线后页面会自动确认更新结果。\n\n' +
        '集群中的业务工作负载、数据卷与编排配置都不会受影响；如果新镜像拉取失败，旧 Agent Pod 会保持运行。'
      : '将拉取该服务器编排文件中声明的镜像，并重建 Arkade 自己的容器。\n\n' +
        '过程中与这台服务器的连接可能短暂中断，恢复后页面会继续检查更新结果。\n\n' +
        '你的容器、数据卷与编排配置都不会被删除；如果镜像拉取失败，旧容器会保持原样不动。',
    positiveText: '开始更新',
    negativeText: '取消'
  })
  if (!confirmed || updatingIds.value.has(agent.id)) return

  // 点下「更新」后立刻进入「更新中」：按钮即刻不可点，观察期结束才恢复。
  // 同一个 id 再进来会命中上面的判断，因此不可能重复提交这一台。
  const observer = new AbortController()
  selfUpdateObservers.set(agent.id, observer)
  updatingIds.value = new Set(updatingIds.value).add(agent.id)
  const signal = observer.signal
  const beforeVersion = store.findById(agent.id)?.version || agent.version
  try {
    let submitted = await submitSingleSelfUpdate(agent, signal)
    if (submitted.kind === 'cancelled') return
    if (submitted.kind === 'failed' && submitted.canForceRetry) {
      const retryConfirmed = await confirmAction({
        title: `「${name}」已有未结束的更新助手`,
        content: formatForceRetrySelfUpdateConfirm(name, submitted),
        positiveText: '清理并重试',
        negativeText: '先等等',
        danger: true
      })
      if (!retryConfirmed || signal.aborted) return
      submitted = await submitSingleSelfUpdate(agent, signal, true)
      if (submitted.kind === 'cancelled') return
    }
    if (submitted.kind === 'failed') {
      toastError(submitted.message)
      return
    }
    let requestId: string | undefined
    if (submitted.kind === 'accepted') {
      requestId = submitted.requestId
      toastSuccess(`「${name}」的更新请求已受理，正在确认结果。`)
    } else {
      toastWarning(`「${name}」的更新请求未收到确认，正在检查运行版本。`)
    }

    const result = await observeSingleSelfUpdate(agent, beforeVersion, requestId, signal)
    if (signal.aborted || result.kind === 'cancelled') return
    switch (result.kind) {
      case 'updated':
        toastSuccess(`「${name}」已更新：${beforeVersion} → ${result.agent.version}`)
        break
      case 'failed':
        toastError(`「${name}」更新失败：${result.message || '更新助手执行失败，请查看更新日志。'}`)
        break
      case 'unconfirmed': {
        const detail = result.helperSucceeded ? '更新助手已执行完毕，但' : ''
        const version = result.lastObservedVersion ? `（最后一次观测到的在线版本：${result.lastObservedVersion}）` : ''
        toastWarning(`「${name}」${detail}5 分钟内未确认新版本上线${version}，请刷新页面查看。`)
        break
      }
    }
  } finally {
    // 只释放这一台；别的服务器各自的观察继续，互不取消。
    releaseSelfUpdate(agent.id)
  }
}

/**
 * 一键更新所有当前在线且未禁用的远程 Agent（跳过内置本机 Hub）。
 *
 * 复用与单行更新完全一致的提交/观察逻辑，互不重复提交。
 */
async function handleBatchSelfUpdate(): Promise<void> {
  if (batchUpdating.value) return
  const { targets, skipped } = selectBatchSelfUpdateTargets(
    store.agents,
    updatingIds.value,
    busyId.value
  )
  if (targets.length === 0) {
    toastWarning('当前没有可更新的在线远程 Agent。')
    return
  }

  const confirmed = await confirmAction({
    title: `确认一键更新 ${targets.length} 台远程 Agent？`,
    content: formatBatchSelfUpdateConfirm(targets, skipped),
    positiveText: `开始更新 (${targets.length})`,
    negativeText: '取消'
  })
  if (!confirmed || batchUpdating.value) return

  // 确认后再按最新状态复核一次，剔除确认期间离线或已被单行触发的节点
  const latest = selectBatchSelfUpdateTargets(store.agents, updatingIds.value, busyId.value).targets
  const confirmedIds = new Set(targets.map((a) => a.id))
  const finalTargets = latest.filter((a) => confirmedIds.has(a.id))
  if (finalTargets.length === 0) {
    toastWarning('目标 Agent 状态已变化，当前没有可更新的在线远程 Agent。')
    return
  }

  // 预先为本批所有目标占位并记录更新前版本，防止排队等待期间被单行重复触发
  const observers = new Map<string, AbortController>()
  const beforeVersions = new Map<string, string>()
  for (const agent of finalTargets) {
    observers.set(agent.id, beginSelfUpdate(agent.id))
    beforeVersions.set(agent.id, store.findById(agent.id)?.version || agent.version)
  }

  batchUpdating.value = true
  batchTotal.value = finalTargets.length
  batchCompleted.value = 0
  toastSuccess(`已开始一键更新 ${finalTargets.length} 台远程 Agent，正在下发并确认结果。`)

  try {
    const results = await executeBatchSelfUpdate(finalTargets, {
      submit: (agent) => {
        const signal = observers.get(agent.id)!.signal
        return submitSingleSelfUpdate(agent, signal)
      },
      watch: (agent, requestId) => {
        const signal = observers.get(agent.id)!.signal
        const beforeVersion = beforeVersions.get(agent.id) || agent.version
        return observeSingleSelfUpdate(agent, beforeVersion, requestId, signal)
      },
      onSettled: ({ agent }) => {
        releaseSelfUpdate(agent.id)
        batchCompleted.value++
      }
    })

    const summaryResult = summarizeBatchSelfUpdate(results)
    if (summaryResult !== null) {
      if (summaryResult.level === 'success') toastSuccess(summaryResult.message)
      else if (summaryResult.level === 'error') toastError(summaryResult.message)
      else toastWarning(summaryResult.message)
    }
    void store.refresh(true)
  } finally {
    for (const agent of finalTargets) {
      if (updatingIds.value.has(agent.id)) {
        releaseSelfUpdate(agent.id)
      }
    }
    batchUpdating.value = false
    batchTotal.value = 0
    batchCompleted.value = 0
  }
}

/**
 * 禁用 / 启用切换。
 *
 * 禁用涉及「之后无法操作这台服务器」，属于有影响的操作，因此要确认；
 * 启用是恢复性操作，无需确认直接执行。
 */
async function handleToggleDisabled(agent: Agent): Promise<void> {
  if (busyId.value !== '') return
  const name = agentDisplayName(agent)
  const disabled = isAgentDisabled(agent)
  if (agent.id === 'agent-local') {
    toastWarning('内置本机的启用状态由 Hub 的 local.enabled 配置管理，请修改配置并重启 Hub。')
    return
  }

  if (!disabled) {
    const confirmed = await confirmAction({
      title: `确认禁用服务器「${name}」？`,
      content:
        '禁用后，该服务器的所有操作入口将不可用，无法在 Arkade 中管理其容器与编排。\n\n' +
        '不会删除任何容器，Agent 仍会保持运行；随时可以重新启用。',
      positiveText: '禁用',
      negativeText: '取消'
    })
    if (!confirmed) return
  }

  busyId.value = agent.id
  try {
    // 后端返回更新后的 Agent，直接替换本地那一行，不必重拉整表
    const updated = disabled ? await enableAgent(agent.id) : await disableAgent(agent.id)
    if (!store.replace(updated)) {
      // 本地没有这一行（异常情况），退回全量刷新保证界面正确
      await store.refresh()
    }
    toastSuccess(disabled ? `已启用服务器「${name}」` : `已禁用服务器「${name}」`)
  } catch (err) {
    toastError(err instanceof ApiError ? err.message : `${disabled ? '启用' : '禁用'}服务器失败`)
  } finally {
    busyId.value = ''
  }
}

/**
 * 编辑保存成功。
 *
 * PATCH 已经返回了更新后的完整对象，因此直接替换本地那一行即可，
 * 不重新拉整表——省一次请求，也避免列表「闪一下重新加载」的观感。
 * 若本地找不到该行（理论上不会），退化成一次全量刷新兜底。
 */
function handleSaved(updated: Agent): void {
  // replace 返回 false 说明本地没有这一行，此时靠刷新补齐
  if (!store.replace(updated)) {
    void handleRefresh(false)
  }
}

/**
 * 创建成功：插入列表 + 打开密钥弹窗。
 *
 * 顺序很重要：先把 agent 放进列表（用户能立刻看到「待接入」那一行），
 * 再把密钥交给弹窗。创建成功**不等于**服务器接入了，
 * 因此这里给的是「先提示、再展示密钥」的路径，而不是一个「创建成功」就完事的 toast。
 */
function handleCreated(payload: CreateAgentResponse): void {
  store.insert(payload.agent)
  pendingAgentName.value = agentDisplayName(payload.agent)
  tokenIsReset.value = false
  // 刚创建必然是 pending：此后在列表里还能反复查看这些接入信息。
  enrollmentRevealable.value = true
  pendingEnrollment.value = payload.enrollment
  tokenShow.value = true
}

/**
 * 重新获取「待接入」服务器的接入信息（密钥 + 编排示例）。
 *
 * 这里不是"查看历史"：Hub 数据库只存摘要，没有任何可回看的明文，
 * 所以每次点开都会换发一把新密钥、旧密钥立即作废。
 * 因为是换密钥，必须先二次确认；好在这台机器从未接入，
 * 旧密钥作废不会打断任何正在运行的连接（已接入的服务器没有这个入口，
 * 那种情况必须走「重置密钥」，确认框会明确说明会断开）。
 */
async function handleRenewEnrollment(agent: Agent): Promise<void> {
  if (busyId.value !== '') return
  const name = agentDisplayName(agent)
  const confirmed = await confirmAction({
    title: `重新获取「${name}」的接入信息？`,
    content:
      'Arkade 不保存密钥原文，重新获取时会生成一把新密钥，之前给你的那一把立即失效。\n\n' +
      '这台服务器还没有接入，所以不会断开任何正在运行的连接；' +
      '如果你之前已经把旧密钥填进了那台机器的配置，需要换成新的再启动。',
    positiveText: '生成新密钥并查看',
    negativeText: '取消'
  })
  if (!confirmed) return

  busyId.value = agent.id
  try {
    const res = await renewAgentEnrollment(agent.id)
    pendingAgentName.value = agentDisplayName(res.agent)
    // 旧密钥已作废，文案要按"新密钥"来讲。
    tokenIsReset.value = true
    enrollmentRevealable.value = res.agent.status === 'pending'
    pendingEnrollment.value = res.enrollment
    tokenShow.value = true
  } catch (err) {
    // 409 说明这期间它已经接入：提示用户走重置，而不是让弹窗空白。
    toastError(err instanceof ApiError ? err.message : '获取接入信息失败')
    void store.refresh()
  } finally {
    busyId.value = ''
  }
}

/**
 * 重置密钥。
 *
 * 这是有破坏性的操作：旧密钥立即失效，Hub 会断开该 Agent 的连接，
 * 那台机器会一直连不上，直到用户把新密钥更新到部署配置里。
 * 因此必须二次确认并写清后果——尤其对在线服务器，用户很可能不在那台机器旁边。
 */
async function handleResetToken(agent: Agent): Promise<void> {
  if (agent.id === 'agent-local') {
    toastWarning('内置本机不使用网络接入密钥，无需重置。')
    return
  }
  if (busyId.value !== '') return
  const name = agentDisplayName(agent)
  const online = agent.status === 'online'

  const confirmed = await confirmAction({
    title: `确认重置「${name}」的专属密钥？`,
    content:
      '旧密钥会立即失效' +
      (online
        ? '，这台服务器上的 Agent 会马上断开，并且在它更新配置之前无法重新连接。\n\n'
        : '。\n\n') +
      '新的密钥只显示一次，请准备好把它更新到那台机器的部署配置里。\n\n' +
      '如果只是想查看密钥：待接入的服务器可以直接点「接入信息」再次查看；' +
      '已经接入成功的服务器不再保留明文，只能重置。',
    positiveText: '重置密钥',
    negativeText: '取消',
    danger: true
  })
  if (!confirmed) return

  busyId.value = agent.id
  try {
    const res = await resetAgentToken(agent.id)
    // 用后端返回的最新对象更新那一行（状态可能因断连变为 offline）
    if (!store.replace(res.agent)) await store.refresh()
    pendingAgentName.value = agentDisplayName(res.agent)
    tokenIsReset.value = true
    // 重置后服务器必然要重新接入，因此这批信息同样可以反复查看。
    enrollmentRevealable.value = res.agent.status === 'pending'
    pendingEnrollment.value = res.enrollment
    tokenShow.value = true
    toastSuccess('已生成新的专属密钥')
  } catch (err) {
    toastError(err instanceof ApiError ? err.message : '重置密钥失败')
  } finally {
    busyId.value = ''
  }
}

/**
 * 密钥弹窗已关闭：立刻丢弃引用。
 *
 * 这是「不持久化」要求的最后一道闸。弹窗自己也清了一遍，
 * 但父组件持有可能让密钥在内存里活得更久，所以两处都清。
 */
function handleTokenClosed(): void {
  pendingEnrollment.value = null
  pendingAgentName.value = ''
  tokenIsReset.value = false
  // 与密钥一起复位：这个标记只描述"当前这份密钥还能不能再看"。
  enrollmentRevealable.value = false
}

onMounted(() => {
  void handleRefresh(false)
})

/**
 * 状态自动刷新：每 5 秒静默拉一次服务器列表。
 *
 * 为什么必须有：预创建的服务器是 pending，用户部署完 Agent 后要靠**状态变成在线**
 * 才知道自己搞成了。之前列表只有手刷，用户得反复点「刷新」才看得到变化，
 * 很容易误判「部署没成功」。
 *
 * 间隔与容器列表一致（5 秒）：服务器状态变化不算高频，
 * 但「等它变绿」是用户此刻唯一关心的事，5 秒的等待感可以接受。
 *
 * 直接复用仓库里已有的 usePolling（含全局「自动刷新」开关、页面隐藏暂停、
 * 连续失败退避、卸载清理），**不另写 setInterval**——
 * 各页一套定时器早晚会出现「某个页面忘了清、切走后还在刷」的问题。
 */
usePolling(
  async () => {
    // 走静默路径：不显示 loading、不写 errorText，失败交给 usePolling 退避重试
    await store.refresh(true)
  },
  { name: 'agent-list', interval: 5000, immediate: false }
)

/**
 * 卸载时停止自更新观察，并清空密钥。
 *
 * 用户可能在密钥还显示着的时候切走页面（前进/后退/点别的菜单），
 * 此时组件被销毁但内存里的 ref 仍可能被闭包引用住，
 * 显式置空是零成本保险。
 */
onUnmounted(() => {
  // 只停止观察（已提交的更新照常执行），每台一个信号，互不牵连。
  for (const observer of selfUpdateObservers.values()) observer.abort()
  selfUpdateObservers.clear()
  handleTokenClosed()
})
</script>

<template>
  <div class="agent-list-page">
    <page-header title="服务器" :subtitle="summary">
      <template #actions>
        <n-tooltip trigger="hover" placement="bottom">
          <template #trigger>
            <n-button
              size="small"
              secondary
              :loading="batchUpdating"
              :disabled="batchUpdateDisabled"
              @click="handleBatchSelfUpdate"
            >
              {{ batchUpdateLabel }}
            </n-button>
          </template>
          {{ batchUpdateHint }}
        </n-tooltip>
        <n-button size="small" type="primary" @click="addShow = true">添加服务器</n-button>
        <n-button size="small" :loading="store.loading" @click="handleRefresh(true)">刷新</n-button>
      </template>
    </page-header>

    <!-- 加载失败：保留旧数据，用内联提示 + 可重试 -->
    <div v-if="store.errorText !== ''" class="page-alert">
      <n-alert type="error" closable>
        {{ store.errorText }}
      </n-alert>
      <n-button size="small" quaternary class="page-alert__retry" @click="handleRefresh(false)">
        重试
      </n-button>
    </div>

    <!--
      表格容器：窄屏（手机/平板）下表格列宽总和会超出视口，
      由 NDataTable 的 scroll-x 在内部横向滚动，容器负责兜住宽度。
      class 里的 min-width: 0 见 global.css 的 .arkade-table-scroll 说明。
    -->
    <div class="table-card arkade-table-scroll">
      <n-data-table
        v-if="store.agents.length > 0 || store.loading"
        :columns="columns"
        :data="store.agents"
        :loading="store.loading"
        :row-key="(row: Agent) => row.id"
        :row-props="handleRowProps"
        :bordered="false"
        :single-line="false"
        size="medium"
        :scroll-x="1330"
      />
      <empty-state
        v-else-if="store.loaded"
        description="还没有任何服务器。点击「添加服务器」创建一台，然后在目标机器上用专属密钥启动 Agent。"
      >
        <template #extra>
          <n-button size="small" type="primary" @click="addShow = true">添加服务器</n-button>
        </template>
      </empty-state>
      <!-- 首次加载完成前不显示空态，避免「闪一下没有数据」 -->
      <div v-else class="table-skeleton">
        <n-tag :bordered="false" size="small">正在加载服务器列表…</n-tag>
      </div>
    </div>

    <agent-edit-modal v-model:show="editShow" :agent="editingAgent" @saved="handleSaved" />
    <add-agent-modal v-model:show="addShow" @created="handleCreated" />
    <!--
      密钥弹窗：v-if 而不是 v-show——关闭时真的销毁组件，
      让它的局部 token ref 随组件一起消失，不留残余引用。
    -->
    <enrollment-token-modal
      v-if="tokenShow"
      v-model:show="tokenShow"
      :enrollment="pendingEnrollment"
      :agent-name="pendingAgentName"
      :is-reset="tokenIsReset"
      :reopenable="enrollmentRevealable"
      @closed="handleTokenClosed"
    />
  </div>
</template>

<style scoped>
.page-alert {
  display: flex;
  align-items: center;
  gap: 8px;
  margin-bottom: 16px;
}

.page-alert :deep(.n-alert) {
  flex: 1;
}

.page-alert__retry {
  flex-shrink: 0;
}

.table-card {
  background: var(--arkade-surface-bg);
  border-radius: 8px;
  padding: 8px 8px 0;
  box-shadow: 0 1px 2px rgba(31, 34, 37, 0.04);
}

.table-skeleton {
  padding: 48px 0;
  text-align: center;
}

/* 离线行整行置灰：仅做视觉弱化，拦截逻辑在 AgentRowActions 里 */
:deep(.agent-row--offline) {
  opacity: 0.55;
}

/* 名称列的可点击链接样式 */
:deep(.agent-name-link) {
  color: var(--arkade-primary);
  cursor: pointer;
  text-decoration: none;
}

:deep(.agent-name-link:hover) {
  text-decoration: underline;
}

:deep(.runtime-cell__version) {
  color: var(--arkade-text-tertiary);
  font-size: 12px;
}
</style>
