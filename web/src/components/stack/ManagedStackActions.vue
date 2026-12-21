<script setup lang="ts">
/**
 * 编排操作按钮组
 *
 * 所有编辑动作都通过 StackOperationModal 执行：弹窗里展示真实命令与实时输出，
 * 不再用「同步调用接口 + 一个 toast」的黑盒方式——用户看不到到底跑了什么。
 *
 * ## 每个动作一个常驻弹窗实例（关键设计）
 *
 * 起初只渲染「当前动作」的一个弹窗，关闭时把 activeAction 置空。
 * 那会导致弹窗被 unmount，**里面正在进行/已有结果的任务实例一起被销毁**：
 * 用户关掉窗口再打开，组件重新挂载 → 新 request_id → 后端起第二个任务。
 * 对删除、重建这类危险动作，这就是重复执行。
 *
 * 所以改成：每个动作都常驻一个实例，用 `show` 控制可见性。
 * - 关闭 = 只 `pause()` 轮询（任务继续在服务器跑），实例与 request_id 都留着；
 * - 重开同动作 = 原实例 resume()，绝不重新 POST；
 * - 切到别的动作 = 旧实例的状态原样保留，切回来还在。
 *
 * `key` 绑定 agentId/name/action：换服务器或换编排才重建实例（那本来就该是新上下文）。
 *
 * ## 有任务在跑时限制冲突操作
 *
 * 一个编排同时跑两个写操作（比如重建还没结束又去删除）只会互相踩。
 * 有动作进行中时，其它动作按钮明确禁用，而不是让用户排队等一个不存在的队列。
 */
import { computed, onUnmounted, reactive, ref } from 'vue'
import { useRouter } from 'vue-router'
import { NButton } from 'naive-ui'
import StackOperationModal from './StackOperationModal.vue'
import StackMigrateModal from './StackMigrateModal.vue'
import type { StackOperationAction } from '@/types/stackOperationTask'
import { STACK_OPERATION_ACTIONS, STACK_OPERATION_META } from '@/types/stackOperationTask'
import type { StackMigrateTarget } from '@/types/stackMigrate'
import { unmanageStack } from '@/api/stacks'
import { agentDisplayName } from '@/utils/agentDisplay'
import { confirmAction, confirmWithOption } from '@/utils/confirm'
import { toastError, toastSuccess, toastWarning } from '@/utils/feedback'
import { useAgentsStore } from '@/stores/agents'

const props = defineProps<{
  agentId: string
  stackName: string
  online: boolean
  busy: boolean
  unsynced: boolean
  emptyRemote: boolean
}>()
const emit = defineEmits<{ changed: []; removed: [] }>()

const router = useRouter()
const running = ref(false)
let alive = true
onUnmounted(() => { alive = false })

/**
 * 按钮展示顺序：删除单独放最后（红色、危险）。
 * 其余按「常用 → 破坏性递增」排。
 *
 * 「更新部署」(deploy) 取代了原来的「更新镜像」(pull)：
 * 用户看到"更新"按钮，期望的是"帮我更新到最新"，而不是"只把镜像拉下来，
 * 容器还跑着旧版本、还得再点一次重建"。pull 动作本身仍保留在协议里。
 */
const BUTTONS: StackOperationAction[] = ['up', 'stop', 'restart', 'deploy', 'rebuild', 'backup']

/** 未同步时不能启动/重建：会把未登记的内容当成已登记来执行 */
const UNSYNCED_BLOCKED: StackOperationAction[] = ['up', 'rebuild']

/** 弹窗可见性：记录哪个动作当前被打开（null = 都关着） */
const activeAction = ref<StackOperationAction | null>(null)
const modalShow = ref(false)
const autoStart = ref(false)
const removeVolumes = ref(false)

/**
 * 每个动作的任务是否仍在执行中。
 *
 * 由各自弹窗实例上报——任务实例在弹窗内部，父级只关心"是否占用该编排"。
 */
const busyActions = reactive(new Set<StackOperationAction>())

const anyBusy = computed(() => busyActions.size > 0)

/**
 * 某动作按钮是否禁用。
 *
 * 有任务执行中时只允许打开**同一个**动作查看进度；
 * 其它动作一律禁用——同时跑两个写操作会互相破坏，
 * 而"排队等待"是我们没有真实队列支撑的假承诺。
 */
function disabledFor(action: StackOperationAction): boolean {
  if (!props.online || props.busy || running.value) return true
  if (props.unsynced && UNSYNCED_BLOCKED.includes(action)) return true
  if (anyBusy.value && !busyActions.has(action) && activeAction.value !== action) return true
  // 迁移占着编排时，其它动作一律锁住：两个重操作会争抢同一份编排
  if (migrateBusy.value) return true
  return false
}

function busyHint(action: StackOperationAction): string {
  if (disabledFor(action) && anyBusy.value && !busyActions.has(action)) {
    return '已有操作正在执行，请等它结束'
  }
  return ''
}

function openModal(action: StackOperationAction, auto = false): void {
  /*
   * 打开已存在的实例：若该动作已有任务，弹窗内部会 resume() 继续看，
   * 不会重新 POST —— 这正是常驻实例的意义。
   */
  activeAction.value = action
  autoStart.value = auto
  modalShow.value = true
}

async function handleAction(action: StackOperationAction): Promise<void> {
  if (disabledFor(action)) return
  const meta = STACK_OPERATION_META[action]

  if (!meta.dangerous) {
    /*
     * 点击「更新部署」就是启动意图：检查有没有新镜像，有事才更新。
     * 不需要二次确认——它在没有可更新镜像时什么都不做，
     * 而"先弹个框问一遍、确认完发现没更新"正是旧的别扭体验。
     */
    openModal(action, action === 'deploy')
    return
  }

  running.value = true
  try {
    const ok = await confirmAction({
      title: `确认${meta.label}编排？`,
      content: `将对「${props.stackName}」执行${meta.label}。\n\n${meta.description}`,
      positiveText: meta.label,
      danger: true
    })
    if (!ok || !alive) return
    openModal(action, true)
  } finally {
    if (alive) running.value = false
  }
}

/**
 * 删除：确认时带「同时删数据卷」勾选，勾选值**不可丢**。
 * 用户明确勾了删卷却没带上，或没勾却被删了，都是事故。
 */
async function handleRemove(): Promise<void> {
  if (disabledFor('remove')) return
  // 未下发时 Agent 无文件可执行 down。仅在没有远端配置和容器迹象时
  // 引导解除纳管，不能把普通删除超时当成可直接清理记录的依据。
  if (props.unsynced && props.emptyRemote) return handleUnmanage(true)
  running.value = true
  try {
    const meta = STACK_OPERATION_META.remove
    const result = await confirmWithOption({
      title: '确认删除编排？',
      content: `将停止并移除「${props.stackName}」的所有容器。\n\n${meta.description}`,
      optionLabel: '同时删除数据卷（永久丢失且无法恢复）',
      optionDefault: false,
      danger: true,
      positiveText: '删除'
    })
    if (!result.confirmed || !alive) return
    removeVolumes.value = result.optionChecked
    openModal('remove', true)
  } finally {
    if (alive) running.value = false
  }
}

function handleFinished(): void {
  emit('changed')
}

/** Hub 确认记录已删除 → 通知父级并跳回列表 */
function handleRemoved(): void {
  emit('changed')
  emit('removed')
  void router.replace({ name: 'agent-stacks', params: { id: props.agentId } })
}

/** 某动作的任务执行状态变化（用于禁用冲突动作） */
function handleBusy(action: StackOperationAction, busy: boolean): void {
  if (busy) busyActions.add(action)
  else busyActions.delete(action)
}

/**
 * 弹窗关闭：**不清空 activeAction**。
 *
 * 清空会让 `activeAction === action` 的 show 条件失效，进而 unmount 实例、
 * 丢掉任务与 request_id。这里只记 modalShow=false，实例照旧存活。
 */
function handleModalShow(value: boolean): void {
  modalShow.value = value
}

/* ───────── 迁移 ───────── */

/**
 * 迁移是重操作，与其它动作**互斥**。
 *
 * 判据和普通动作同源：只要有任何动作或迁移在跑，就不允许再发起迁移；
 * 反过来 `disabledFor` 也会因为 `migrateBusy` 把其它动作锁住。
 */
const migrateShow = ref(false)
const migrateBusy = ref(false)
const migrateAutoStart = ref(false)

/**
 * 目标服务器候选。
 *
 * 直接用全局 agents store 的缓存，不额外发请求：详情页已经加载过列表，
 * 为打开一个弹窗再拉一遍没有必要，且可能让下拉在打开瞬间闪一下。
 * 只挑出弹窗真正需要的三个字段。
 */
const agentsStore = useAgentsStore()
const migrateTargets = computed<StackMigrateTarget[]>(() =>
  agentsStore.agents.map((a) => ({
    id: a.id,
    name: agentDisplayName(a),
    online: a.status === 'online' && a.disabled !== true
  }))
)

const migrateDisabled = computed(() => {
  if (props.busy || running.value) return true
  if (anyBusy.value) return true
  // 迁移进行中时允许点击「迁移」按钮重新打开弹窗查看进度，不再把用户锁在门外
  if (migrateBusy.value) return false
  return !props.online
})

function migrateHint(): string {
  if (anyBusy.value) return '已有操作正在执行，请等它结束'
  if (migrateBusy.value) return '迁移进行中，点击重新打开查看进度'
  return ''
}

/**
 * 迁移按钮。
 *
 * 只做二次确认，不在这里判断目标服务器——那是弹窗里才有的选择。
 * 若当前已有迁移在进行中，直接重开弹窗继续查看进度，不再重复弹确认框。
 */
async function handleMigrate(): Promise<void> {
  if (migrateDisabled.value) return
  if (migrateBusy.value) {
    migrateShow.value = true
    return
  }
  running.value = true
  try {
    const ok = await confirmAction({
      title: `确认迁移编排？`,
      content:
        `将把「${props.stackName}」的配置与镜像复制到另一台服务器。\n\n` +
        '迁移是复制不是移动：源服务器上的容器不会停止，也不会被删除。\n' +
        '目标服务器上如果已有同名编排会被拒绝。',
      positiveText: '选择目标服务器',
      danger: true
    })
    if (!ok || !alive) return
    migrateAutoStart.value = false
    migrateShow.value = true
  } finally {
    if (alive) running.value = false
  }
}

function handleMigrateShow(value: boolean): void {
  migrateShow.value = value
}

/* ───────── 解除纳管（不触碰运行中的容器） ───────── */

const unmanageDisabled = computed(() =>
  props.busy || running.value || anyBusy.value || migrateBusy.value
)

function unmanageHint(): string {
  if (anyBusy.value || migrateBusy.value) return '已有操作正在执行，请等它结束'
  return '仅从 Arkade 移出纳管记录并停止自动接管，不会停止或删除任何运行中的容器和数据卷'
}

async function handleUnmanage(fromRemove = false): Promise<void> {
  if (unmanageDisabled.value) return
  running.value = true
  try {
    const ok = await confirmAction({
      title: fromRemove ? '编排尚未同步，确认只删除纳管记录？' : '确认解除纳管？',
      content:
        `将把「${props.stackName}」从 Arkade 纳管列表中移出，并标记为不再自动重新接管。\n\n` +
        '此操作不会停止、重启或删除任何运行中的容器、网络或数据卷。',
      positiveText: fromRemove ? '删除纳管记录' : '解除纳管',
      danger: fromRemove
    })
    if (!ok || !alive) return
    const res = await unmanageStack(props.agentId, props.stackName)
    if (!alive) return
    if (!res.workspace_cleaned && res.sync_hint) {
      toastWarning(res.sync_hint)
    } else {
      toastSuccess('已解除纳管，运行中的容器与数据卷未受影响')
    }
    handleRemoved()
  } catch (err) {
    if (alive) {
      toastError(err instanceof Error ? err.message : '解除纳管失败')
    }
  } finally {
    if (alive) running.value = false
  }
}
</script>

<template>
  <div class="stack-actions">
    <n-button
      v-for="action in BUTTONS"
      :key="action"
      size="small"
      :disabled="disabledFor(action)"
      :title="busyHint(action)"
      @click="handleAction(action)"
    >
      {{ STACK_OPERATION_META[action].label }}
    </n-button>

    <!-- 迁移独立成按钮：它作用于「源编排 → 另一台服务器」，不是编辑本编排 -->
    <n-button
      size="small"
      :disabled="migrateDisabled"
      :title="migrateHint()"
      @click="handleMigrate"
    >
      迁移
    </n-button>

    <n-button
      size="small"
      type="warning"
      secondary
      :disabled="unmanageDisabled"
      :title="unmanageHint()"
      @click="handleUnmanage()"
    >
      解除纳管
    </n-button>

    <n-button
      size="small"
      type="error"
      secondary
      :disabled="disabledFor('remove')"
      :title="busyHint('remove')"
      @click="handleRemove"
    >
      删除
    </n-button>
  </div>

  <!--
    每个动作一个常驻实例（不 v-if）：关闭只隐藏，任务实例与 request_id 保留。
    show 由 modalShow + activeAction 共同决定；key 只随 agent/编排/动作变化。
  -->
  <stack-operation-modal
    v-for="action in STACK_OPERATION_ACTIONS"
    :key="`${agentId}/${stackName}/${action}`"
    :show="modalShow && activeAction === action"
    :agent-id="agentId"
    :stack-name="stackName"
    :action="action"
    :online="online"
    :remove-volumes="removeVolumes"
    :auto-start="autoStart && activeAction === action"
    @finished="handleFinished"
    @removed="handleRemoved"
    @busy="(v: boolean) => handleBusy(action, v)"
    @update:show="handleModalShow"
  />

  <!--
    迁移弹窗同样常驻（不 v-if）：关闭只隐藏，任务与 request_id 保留。
    key 绑定 agent/编排：换服务器或换编排才是新上下文。
  -->
  <stack-migrate-modal
    :key="`${agentId}/${stackName}/migrate`"
    :show="migrateShow"
    :agent-id="agentId"
    :stack-name="stackName"
    :online="online"
    :agents="migrateTargets"
    @finished="handleFinished"
    @busy="migrateBusy = $event"
    @update:show="handleMigrateShow"
  />
</template>

<style scoped>
.stack-actions { display: flex; gap: 8px; flex-wrap: wrap; }
</style>
