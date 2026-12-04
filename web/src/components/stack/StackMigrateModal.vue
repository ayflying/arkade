<script setup lang="ts">
/**
 * 迁移编排到另一台服务器（全量迁移）
 *
 * ## 为什么单独一个弹窗，而不是复用 StackOperationModal
 *
 * 迁移是「源编排 → 目标服务器」，和编辑本编排的动作不是一个维度：
 * 它需要「目标服务器」「是否含数据卷」「是否自动启动」三个专属入参，
 * 任务的 name 仍是源编排名但 action 是新值 migrate。
 * 硬塞进 `StackOperationAction` 会让所有其它动作的按钮循环、禁用判断、
 * 动作校验都被迫处理一个它们不认识的动​作。
 *
 * 但**进度展示完全复用**：任务体结构与增量读取接口和操作任务一模一样，
 * 状态机就是 `useStackOperationTask`（经 `useStackMigrateTask` 接到迁移端点）。
 *
 * ## 界面必须讲清的四件事
 *
 * 见 `STACK_MIGRATE_NOTES`：不含数据卷 / bind 挂载不迁移 /
 * 目标同名会被拒 / 复制不是移动。这四条每一条被误解都会让用户
 * 得到与预期相反的结果，所以不藏进帮助文档。
 */
import { computed, ref, watch } from 'vue'
import ExecutionTerminal from '@/components/common/ExecutionTerminal.vue'
import { NAlert, NButton, NCheckbox, NModal, NSelect, NSpin, NTag } from 'naive-ui'
import type { SelectOption } from 'naive-ui'
import { useStackMigrateTask } from '@/composables/useStackMigrateTask'
import type { StackMigrateTarget } from '@/types/stackMigrate'
import type { StackMigratePreflightReport } from '@/types/stackOperationTask'
import { STACK_MIGRATE_NOTES } from '@/types/stackOperationTask'
import { cleanupStackMigrateResidual, preflightStackMigrate } from '@/api/stackOperationTasks'
import { useAgentsStore } from '@/stores/agents'
import { confirmAction } from '@/utils/confirm'
import { formatBytes } from '@/utils/formatSize'
import { toastError, toastSuccess, toastWarning } from '@/utils/feedback'

const props = withDefaults(
  defineProps<{
    show: boolean
    /** 源服务器 id */
    agentId: string
    /** 源编排名 */
    stackName: string
    /** 源服务器是否在线 */
    online: boolean
    /** 全部服务器（含源），用于渲染目标下拉 */
    agents: StackMigrateTarget[]
  }>(),
  {}
)

const emit = defineEmits<{
  (e: 'update:show', value: boolean): void
  /** 迁移任务进入终态（成功或失败都会发，父级据此刷新） */
  (e: 'finished'): void
  /** 该动作是否正在执行（父级据此锁住其它动作） */
  (e: 'busy', value: boolean): void
}>()

const targetAgentId = ref('')
/**
 * 两个勾选**默认都不勾**。
 *
 * 都是「做了会带来额外后果」的选择：不带卷目标上是空的，
 * 带卷会传大量数据；自动启动会在目标上直接跑起容器。
 * 让用户显式选择，比替他决定安全。
 */
const includeVolumes = ref(false)
const stopSourceBeforeVolumes = ref(false)
const startAfter = ref(false)

const preflightLoading = ref(false)
const preflightError = ref('')
const preflight = ref<StackMigratePreflightReport | null>(null)
const cleaningResidual = ref(false)
const residualCleanedLocal = ref(false)

const runner = useStackMigrateTask(
  { agentId: props.agentId, stackName: props.stackName },
  {
    targetAgentId: () => targetAgentId.value,
    includeVolumes: () => includeVolumes.value,
    stopSourceBeforeVolumes: () => includeVolumes.value && stopSourceBeforeVolumes.value,
    startAfter: () => startAfter.value
  }
)

watch([targetAgentId, includeVolumes, startAfter], () => {
  preflight.value = null
  preflightError.value = ''
})
watch(includeVolumes, (v) => {
  if (!v) stopSourceBeforeVolumes.value = false
})

async function runPreflight(): Promise<void> {
  if (!canStart.value) return
  preflightLoading.value = true
  preflightError.value = ''
  try {
    preflight.value = await preflightStackMigrate(props.agentId, props.stackName, {
      target_agent_id: targetAgentId.value,
      include_volumes: includeVolumes.value,
      start_after: startAfter.value
    })
  } catch (err) {
    preflight.value = null
    preflightError.value = err instanceof Error ? err.message : '迁移预检失败'
  } finally {
    preflightLoading.value = false
  }
}

const canCleanupResidual = computed(() => {
  const t = task.value
  if (t === null || t.status !== 'failed') return false
  if (residualCleanedLocal.value || t.residual?.cleaned_up) return false
  return t.residual?.compose_written === true || (t.residual?.restored_volume_names?.length ?? 0) > 0
})

async function handleCleanupResidual(): Promise<void> {
  const t = task.value
  if (t === null) return
  const ok = await confirmAction({
    title: '清理目标端失败残留',
    content: '将仅清理本次失败迁移在目标服务器上写入的编排与已恢复数据卷，绝不触碰源服务器或目标端其它项目。确认清理吗？',
    positiveText: '确认清理',
    negativeText: '取消',
    danger: true
  })
  if (!ok) return
  cleaningResidual.value = true
  try {
    const res = await cleanupStackMigrateResidual(props.agentId, props.stackName, t.task_id)
    residualCleanedLocal.value = true
    if (res.warnings && res.warnings.length > 0) {
      toastWarning(`残留清理已执行：${res.warnings.join('；')}`)
    } else {
      toastSuccess(`已清理目标端残留（移除编排：${res.compose_removed ? '是' : '否'}，移除卷：${res.volumes_removed.length} 个）`)
    }
    emit('finished')
  } catch (err) {
    toastError(err instanceof Error ? err.message : '清理失败残留出错')
  } finally {
    cleaningResidual.value = false
  }
}

const {
  task,
  segments,
  commandCount,
  phase,
  starting,
  uncertain,
  permanentError,
  errorText,
  dropped,
  droppedReasons,
  notDeployed
} = runner

/** 目标候选：排除源服务器本身（迁移到自己没有意义） */
const options = computed<SelectOption[]>(() =>
  props.agents
    .filter((a) => a.id !== props.agentId)
    .map((a) => ({
      label: a.online ? a.name : `${a.name}（离线）`,
      value: a.id,
      // 离线目标不可选：后端也会拒绝，但先让用户看到而不是点了才报错
      disabled: !a.online
    }))
)

/** 是否正在刷新服务器列表。
 *
 * 必须和「确实没有其它服务器」区分开：空态显示成「暂无其它服务器」
 * 会让用户以为功能坏了（实际只是还没加载出来），而 loading 至少说明在建。
 */
const agentsStore = useAgentsStore()
const refreshingAgents = ref(false)
/** 其它服务器数量（不含源）：用于判断空态 */
const otherAgentCount = computed(() => options.value.length)

/** 选中的目标服务器名，用于摘要展示 */
const targetName = computed(() => {
  const hit = props.agents.find((a) => a.id === targetAgentId.value)
  return hit === undefined ? '' : hit.name
})

/** 执行期间锁定选择：中途改目标等于让任务执行的东西和界面显示的不一致 */
const confirming = ref(false)
const locked = computed(() => task.value !== null || starting.value || confirming.value || runner.hasStartAttempted())

const canStart = computed(
  () =>
    props.online &&
    !starting.value &&
    !uncertain.value &&
    !locked.value &&
    props.agents.some((agent) => agent.id === targetAgentId.value && agent.online) &&
    targetAgentId.value !== props.agentId
)

const phaseType = computed<'default' | 'success' | 'error' | 'warning' | 'info'>(() => {
  switch (phase.value) {
    case 'done':
      return 'success'
    case 'failed':
      return 'error'
    case 'interrupted':
    case 'blocked':
      return 'warning'
    case 'running':
    case 'queued':
      return 'info'
    default:
      return 'default'
  }
})

const phaseText = computed(() => {
  switch (phase.value) {
    case 'idle':
      return '尚未开始'
    case 'starting':
      return '正在提交…'
    case 'queued':
      return '已排队'
    case 'running':
      return commandCount.value > 1 ? '正在执行（多步）…' : '正在执行…'
    case 'done':
      return '迁移完成'
    case 'failed':
      return '迁移失败'
    case 'interrupted':
      return '连接中断'
    case 'blocked':
      return '状态未知'
    default:
      return '—'
  }
})

const exitText = computed(() => {
  const t = task.value
  if (t === null || t.exit_code === null) return ''
  return `退出码 ${String(t.exit_code)}`
})

const emptyHint = computed(() => {
  if (task.value === null) return '还没有开始迁移。'
  return '正在等待服务器输出…'
})

/**
 * 日志底部结束横幅。
 *
 * 迁移的失败还可能伴随不确定性（目标端可能已有残留改动），
 * 因此失败文案不写"已回滚"之类它并不保证的事，只要求用户先看日志。
 */
const completion = computed<{ text: string; ok: boolean } | null>(() => {
  if (phase.value === 'done') return { text: '迁移完成，如日志无异常再关闭此窗口！', ok: true }
  if (phase.value === 'failed') return { text: '迁移失败，请先按上面的日志排查后再关闭此窗口。', ok: false }
  return null
})

/* ───────── 生命周期 ───────── */

/**
 * 上报「是否有任务在执行」，父级用它锁住其它动作。
 *
 * 迁移是重操作，不允许和启动/重建/删除同时跑——两个动作会争抢同一份编排。
 */
watch(
  () => phase.value,
  (next) => {
    emit('busy', next === 'starting' || next === 'queued' || next === 'running' ||
      next === 'blocked' || next === 'interrupted')
  },
  { immediate: true }
)

/** 终态通知父级刷新（成功失败都要，列表状态可能都变了） */
watch(
  () => phase.value,
  (next) => {
    if (next !== 'done' && next !== 'failed') return
    emit('finished')
  }
)

/** 开窗入口：已有任务继续看，没有等用户点开始 */
function onShow(): void {
  if (!props.show) return
  void ensureAgents()
  if (task.value !== null && !runner.finished.value) {
    // 关窗再打开：接着读，绝不重新提交
    void runner.resume()
  }
}

/**
 * 兜底加载服务器列表。
 *
 * 详情页可能被直接打开（没经过列表页），此时全局 store 还没数据，
 * 下拉会是空的——用户会理解成「没有其它服务器可迁移」，把功能当成坏的。
 *
 * 失败**静默忽略**：迁移弹窗的主职责是发起迁移，不是汇报列表加载失败；
 * 弹出一条"加载服务器列表失败"只会让用户困惑，而且现有列表仍可用于选择。
 */
async function ensureAgents(): Promise<void> {
  if (refreshingAgents.value) return
  refreshingAgents.value = true
  try {
    await agentsStore.refresh(true)
  } catch {
    // 静默：列表为空时下拉区会显示明确提示，不需要额外报错
  } finally {
    refreshingAgents.value = false
  }
}

/*
 * immediate：父级用常驻实例 + :show 绑定，组件创建时 show 可能已是 true，
 * 非 immediate 的 watch 不会触发，重开就不会 resume。
 */
watch(() => props.show, onShow, { immediate: true })

async function handleStart(): Promise<void> {
  if (!canStart.value) return
  confirming.value = true
  try {
    const confirmed = await confirmAction({
      title: '确认开始迁移？',
      content: `将「${props.stackName}」的配置和全部镜像复制到「${targetName.value}」。\n` +
        (includeVolumes.value
          ? (stopSourceBeforeVolumes.value
            ? '将同时复制数据卷，并在导出前先停止源端容器（迁移完成后不会自动重启源端）；运行中业务的数据一致性请先确认。\n'
            : '将同时复制数据卷；运行中业务的数据一致性请先确认。\n')
          : '不迁移数据卷，目标不会包含源卷数据。\n') +
        (startAfter.value ? '完成后会自动启动目标编排。\n' : '完成后不启动目标编排。\n') +
        '目标同名项目会被拒绝，bind 目录不迁移。' +
        (includeVolumes.value && stopSourceBeforeVolumes.value
          ? '源项目不会被删除；失败可能保留已复制的镜像、卷或配置。'
          : '源项目不会停止或删除；失败可能保留已复制的镜像、卷或配置。'),
      positiveText: '确认开始迁移',
      danger: true
    })
    if (!confirmed || !props.show || !props.online ||
      !props.agents.some((agent) => agent.id === targetAgentId.value && agent.online)) return
    await runner.start()
  } finally {
    confirming.value = false
  }
}

async function handleResume(): Promise<void> {
  await runner.resume()
}

/** 已进入确认终态（成功/失败）后允许重置状态，便于清理残留后重试或迁往其它服务器 */
function handleReset(): void {
  if (!runner.reset()) return
  preflight.value = null
  preflightError.value = ''
  residualCleanedLocal.value = false
}

/**
 * 关闭：只暂停轮询，**任务在服务器上继续跑**。
 *
 * 迁移是长任务，关窗不是取消——既不该真的中止执行，也不该让用户以为
 * 自己刚刚取消掉了。所以关闭按钮的文案会随状态变化（执行中显示
 * 「关闭窗口（迁移继续）」），关窗后再点「迁移」按钮能打开同一个任务继续看。
 */
function close(): void {
  runner.pause()
  emit('update:show', false)
}
</script>

<template>
  <n-modal
    :show="props.show"
    preset="card"
    :title="`迁移编排 · ${props.stackName}`"
    class="migrate-modal"
    :bordered="false"
    :mask-closable="false"
    @update:show="(v: boolean) => { if (!v) close() }"
  >
    <n-alert v-if="!props.online && task === null" type="warning" :bordered="false" class="migrate-modal__alert">
      源服务器当前离线，无法发起迁移。恢复在线后可以再试。
    </n-alert>

    <!-- 后端还没部署迁移接口：这是「功能未就绪」，不是失败 -->
    <n-alert v-if="notDeployed" type="info" :bordered="false" class="migrate-modal__alert">
      迁移功能的后端接口尚未部署，暂时无法使用。请联系管理员升级 Hub 与 Agent 后再试。
    </n-alert>

    <!-- 目标服务器 -->
    <div class="migrate-modal__row">
      <span class="migrate-modal__label">目标服务器</span>
      <n-select
        v-model:value="targetAgentId"
        class="migrate-modal__select"
        :options="options"
        :placeholder="refreshingAgents ? '正在加载服务器列表…' : '选择要把编排复制到哪台服务器'"
        :loading="refreshingAgents"
        :disabled="locked"
        filterable
      />
    </div>
    <!-- 加载中与真正为空必须分开说，否则空态会被当成"没有可选目标" -->
    <p v-if="refreshingAgents" class="migrate-modal__hint migrate-modal__hint-gap">
      正在加载服务器列表…
    </p>
    <p
      v-else-if="otherAgentCount === 0"
      class="migrate-modal__hint migrate-modal__hint-gap"
    >
      没有其它可选的服务器。迁移目标是另一台已接入的服务器，请先在「服务器」页添加。
    </p>

    <n-alert type="info" :bordered="false" class="migrate-modal__alert">
      必选范围：编排配置与全部依赖镜像（不可取消）。源、目标均需要 manage 管理权限。
    </n-alert>

    <!-- 两个勾选：默认都不勾，各带小字说明 -->
    <div class="migrate-modal__options">
      <n-checkbox v-model:checked="includeVolumes" :disabled="locked">
        同时迁移数据卷
      </n-checkbox>
      <!--
        未勾选时**必须**明说目标上数据卷是空的。
        这是本次需求的核心差别：用户看到"迁移"两个字，天然以为数据也过去了，
        不勾选就得到一台容器能跑但数据全无的服务器——必须在事前讲明白，
        不能只在勾选时才有说明。
      -->
      <p v-if="includeVolumes" class="migrate-modal__hint">
        将把数据卷内容一并复制到目标服务器。数据量大时迁移会明显变慢。
      </p>
      <div v-if="includeVolumes" class="migrate-modal__suboption">
        <n-checkbox v-model:checked="stopSourceBeforeVolumes" :disabled="locked">
          迁移数据卷前先停止源端容器（推荐用于数据库，保障数据一致性）
        </n-checkbox>
        <p v-if="stopSourceBeforeVolumes" class="migrate-modal__hint migrate-modal__hint-warn">
          <strong>注意：源服务器上的容器会在导出数据卷前停止，且迁移完成后不会自动重启源端。</strong>
        </p>
      </div>
      <p v-else class="migrate-modal__hint migrate-modal__hint-warn">
        <strong>目标服务器上的数据卷是空的。</strong>
        默认只迁移编排配置和用到的镜像，容器起来后看不到原来的数据。
        需要带上数据请勾选上方选项。
      </p>

      <n-checkbox v-model:checked="startAfter" :disabled="locked" class="migrate-modal__check-gap">
        迁移完成后自动启动编排
      </n-checkbox>
      <p v-if="startAfter" class="migrate-modal__hint">
        迁移完成后会在目标服务器上执行启动，容器会立刻运行。
      </p>
      <p v-else class="migrate-modal__hint">
        不勾选时会复制配置、镜像及所选数据卷，但不启动目标容器，需要你手动启动。
      </p>
    </div>

    <!-- 预检报告卡片（仅只读检查，不修改目标端） -->
    <div v-if="preflightError || preflight" class="migrate-modal__preflight">
      <n-alert v-if="preflightError" type="error" :bordered="false">{{ preflightError }}</n-alert>
      <template v-else-if="preflight">
        <n-alert :type="preflight.ready ? (preflight.warnings.length > 0 ? 'warning' : 'success') : 'error'" :bordered="false">
          <div>
            <strong>{{ preflight.ready ? '预检通过' : '预检发现阻断项，无法直接迁移' }}</strong>
            <span v-if="preflight.source_arch || preflight.target_arch">
              · 架构：{{ preflight.source_arch || '未知' }} → {{ preflight.target_arch || '未知' }}
            </span>
            <span v-if="preflight.target_disk_known">
              · 目标剩余磁盘：{{ formatBytes(preflight.target_free_bytes) }}
            </span>
            <span> · 镜像 {{ preflight.image_count }} 个 · 命名卷 {{ preflight.volumes.length }} 个</span>
          </div>
          <ul v-if="preflight.blockers.length > 0" class="migrate-modal__note-list">
            <li v-for="(b, idx) in preflight.blockers" :key="`blk-${idx}`">【阻断】{{ b.message }}</li>
          </ul>
          <ul v-if="preflight.warnings.length > 0" class="migrate-modal__note-list">
            <li v-for="(w, idx) in preflight.warnings" :key="`wrn-${idx}`">【提醒】{{ w.message }}</li>
          </ul>
        </n-alert>
      </template>
    </div>

    <!-- 必须讲清的四件事 -->
    <n-alert type="info" :bordered="false" class="migrate-modal__notes">
      <ul class="migrate-modal__note-list">
        <li v-for="(note, i) in STACK_MIGRATE_NOTES" :key="`note-${String(i)}`">{{ note }}</li>
      </ul>
    </n-alert>

    <!-- 执行中显示目标，避免用户忘记选的是哪台 -->
    <div v-if="task !== null" class="migrate-modal__summary">
      目标服务器：<strong>{{ targetName === '' ? '—' : targetName }}</strong>
      <span class="migrate-modal__summary-sep">·</span>
      {{ includeVolumes ? '含数据卷' : '不含数据卷' }}
      <span class="migrate-modal__summary-sep">·</span>
      {{ startAfter ? '完成后自动启动' : '完成后不启动' }}
    </div>

    <div class="migrate-modal__status">
      <n-tag size="small" :bordered="false" :type="phaseType">{{ phaseText }}</n-tag>
      <span v-if="exitText !== ''" class="migrate-modal__exit">{{ exitText }}</span>
      <!-- 只在真正执行时转圈：queued 转圈会让人以为已经在跑 -->
      <n-spin v-if="starting || phase === 'running'" size="small" />
    </div>

    <!-- 错误分档：不确定 / 中断给重试；明确失败给原因 -->
    <n-alert v-if="uncertain" type="warning" :bordered="false" class="migrate-modal__alert">
      {{ errorText }}
    </n-alert>
    <n-alert
      v-else-if="phase === 'interrupted'"
      type="warning"
      :bordered="false"
      class="migrate-modal__alert"
    >
      {{ errorText }}
      <n-button text size="tiny" class="migrate-modal__retry" @click="handleResume">
        {{ permanentError ? '重新读取' : '立即重试' }}
      </n-button>
    </n-alert>
    <n-alert
      v-else-if="errorText !== '' && !notDeployed && (task === null || task.error === '')"
      type="error"
      :bordered="false"
      class="migrate-modal__alert"
    >
      {{ errorText }}
    </n-alert>

    <n-alert
      v-if="task !== null && task.error !== ''"
      type="error"
      :bordered="false"
      class="migrate-modal__alert"
    >
      {{ task.error }}
    </n-alert>

    <n-alert v-if="task?.residual?.uncertain" type="warning" :bordered="false" class="migrate-modal__alert">
      目标端可能有未确认的改动，先检查再重试。已完成的复制不会因任务失败自动回滚。
    </n-alert>

    <n-alert v-if="canCleanupResidual" type="warning" :bordered="false" class="migrate-modal__alert">
      <div class="migrate-modal__cleanup">
        <span>检测到目标端留有本次失败迁移的编排或数据卷残留，可按需一键清理（不影响源端与目标端其它业务）。</span>
        <n-button size="tiny" type="error" secondary :loading="cleaningResidual" @click="handleCleanupResidual">
          一键清理失败残留
        </n-button>
      </div>
    </n-alert>

    <div v-if="dropped" class="migrate-modal__truncated">
      <span v-if="droppedReasons.includes('trimmed')">
        输出过长，较早的内容已省略（仅保留最近 256 KB / 2000 条）。
      </span>
      <span v-if="droppedReasons.includes('server')">
        服务器端的输出已被截断，完整日志请到服务器查看。
      </span>
      <span v-if="droppedReasons.includes('gap')">日志中间有缺失（部分输出未能接收）。</span>
    </div>

    <ExecutionTerminal
      :segments="segments"
      :current-command="task?.command"
      :empty-hint="emptyHint"
      :active="props.show"
      label="迁移执行日志"
      :completion="completion"
    />

    <div class="migrate-modal__footer">
      <n-button
        v-if="canStart"
        size="small"
        :loading="preflightLoading"
        :disabled="starting"
        @click="runPreflight"
      >
        迁移预检
      </n-button>
      <n-button
        v-if="canStart"
        type="primary"
        size="small"
        :loading="starting"
        :disabled="preflight !== null && !preflight.ready"
        @click="handleStart"
      >
        开始迁移
      </n-button>
      <!-- 状态未知：给同 key 重试入口，不换任务 -->
      <n-button
        v-else-if="!starting && !confirming && task === null && (uncertain || phase === 'blocked')"
        type="primary"
        size="small"
        :loading="starting"
        @click="handleResume"
      >
        重试确认
      </n-button>
      <span v-else-if="task === null && !props.online" class="migrate-modal__hint-footer">
        源服务器离线，暂不可用。
      </span>
      <span v-else-if="task === null" class="migrate-modal__hint-footer">
        选择目标服务器后点「开始迁移」。
      </span>
      <!--
        执行中明确说"迁移继续"，避免用户以为点关闭＝取消。
        迁移一旦开始就不会因为关窗而中止。
      -->
      <span
        v-else-if="phase === 'running' || phase === 'queued' || starting"
        class="migrate-modal__hint-footer"
      >
        关闭窗口不会中断迁移，可在「迁移」按钮重新打开查看进度。
      </span>
      <!-- 已确认结束的迁移：允许清空当前结果发起新一次迁移 -->
      <n-button
        v-else-if="task !== null && runner.finished.value && !uncertain"
        size="small"
        @click="handleReset"
      >
        发起新迁移
      </n-button>
      <n-button size="small" @click="close">
        {{ phase === 'running' || phase === 'queued' || starting ? '关闭窗口（迁移继续）' : '关闭' }}
      </n-button>
    </div>
  </n-modal>
</template>

<style scoped>
.migrate-modal__alert {
  margin-bottom: 12px;
}

.migrate-modal__suboption {
  margin: 8px 0 6px 20px;
}

.migrate-modal__preflight {
  margin-bottom: 12px;
}

.migrate-modal__cleanup {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 10px;
  flex-wrap: wrap;
}

.migrate-modal__row {
  display: flex;
  align-items: center;
  gap: 10px;
  margin-bottom: 14px;
}

.migrate-modal__label {
  flex: 0 0 84px;
  font-size: 12px;
  color: var(--arkade-text-tertiary);
}

.migrate-modal__select {
  flex: 1 1 auto;
  min-width: 0;
}

.migrate-modal__options {
  margin-bottom: 14px;
  padding: 10px 12px;
  border: 1px solid var(--arkade-border-color);
  border-radius: 6px;
}

.migrate-modal__hint {
  margin: 6px 0 0;
  font-size: 12px;
  line-height: 1.6;
  color: var(--arkade-text-tertiary);
}

.migrate-modal__hint-gap {
  margin: -8px 0 12px;
}

/* 未含数据卷的提示要比普通说明更显眼：这是用户最容易误解成相反结论的点 */
.migrate-modal__hint-warn {
  color: var(--arkade-text-secondary);
}

.migrate-modal__check-gap {
  margin-top: 12px;
}

.migrate-modal__notes {
  margin-bottom: 12px;
  font-size: 12px;
  line-height: 1.7;
}

.migrate-modal__note-list {
  margin: 0;
  padding-left: 18px;
}

.migrate-modal__summary {
  margin-bottom: 10px;
  padding: 8px 10px;
  font-size: 12px;
  color: var(--arkade-text-secondary);
  background: var(--arkade-page-bg);
  border-radius: 6px;
}

.migrate-modal__summary-sep {
  margin: 0 6px;
  color: var(--arkade-text-tertiary);
}

.migrate-modal__status {
  display: flex;
  align-items: center;
  gap: 8px;
  margin-bottom: 10px;
}

.migrate-modal__exit {
  font-size: 12px;
  font-family: var(--arkade-mono-font);
  color: var(--arkade-text-tertiary);
}

.migrate-modal__retry {
  margin-left: 8px;
}

.migrate-modal__truncated {
  margin-bottom: 8px;
  font-size: 12px;
  color: var(--arkade-text-tertiary);
}

.migrate-modal__truncated > span + span {
  margin-left: 8px;
}

.migrate-modal__footer {
  display: flex;
  align-items: center;
  justify-content: flex-end;
  gap: 8px;
  margin-top: 14px;
}

.migrate-modal__hint-footer {
  margin-right: auto;
  font-size: 12px;
  color: var(--arkade-text-tertiary);
}
</style>