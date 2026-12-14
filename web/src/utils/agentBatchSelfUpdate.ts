/**
 * 服务器列表「一键更新」纯逻辑模块（筛选、排序、编排、汇总）
 *
 * 设计要点：
 * 1. **远程优先、本机殿后**：若目标中包含内置本机（agent-local，与 Hub 同宿主机），
 *    必须先向所有远程在线服务器提交 POST /self-update，等全部远程下发完成后
 *    最后再提交 agent-local，避免 Hub 重启提前打断后续远程节点的下发请求。
 * 2. **与单行更新完全复用同一套提交/观察契约**：本模块只负责批量筛选、并发调度
 *    与结果汇总，具体的 submit / watch 由页面注入并与单行更新共享。
 * 3. **提前占位防重复提交**：一旦用户确认，调用方立即把所有目标加入 updatingIds；
 *    某台提交明确拒绝或观察结束时通过 onSettled 立即释放该行按钮，互不拖累。
 */
import type { Agent } from '../types/agent'

export const LOCAL_AGENT_ID = 'agent-local'

/** 与 utils/agentDisplay.ts 保持一致：display_name → name → id */
function displayNameOf(agent: Agent): string {
  const display = (agent.display_name ?? '').trim()
  if (display !== '') return display
  const name = (agent.name ?? '').trim()
  if (name !== '') return name
  return agent.id
}

function isDisabledAgent(agent: Agent): boolean {
  return agent.disabled === true
}

export interface BatchSelfUpdateSkipped {
  offline: number
  disabled: number
  updating: number
  busy: number
}

export interface BatchSelfUpdateSelection {
  /** 可更新目标（已排序：所有远程服务器在前，agent-local 若存在则固定在最后） */
  targets: Agent[]
  skipped: BatchSelfUpdateSkipped
}

/**
 * 按与单行「更新」按钮完全一致的规则筛选可更新目标，并将内置本机排至末尾。
 */
export function selectBatchSelfUpdateTargets(
  agents: readonly Agent[],
  updatingIds: ReadonlySet<string>,
  busyId: string
): BatchSelfUpdateSelection {
  const remote: Agent[] = []
  const local: Agent[] = []
  const skipped: BatchSelfUpdateSkipped = {
    offline: 0,
    disabled: 0,
    updating: 0,
    busy: 0
  }

  for (const agent of agents) {
    if (updatingIds.has(agent.id)) {
      skipped.updating++
      continue
    }
    if (busyId !== '' && busyId === agent.id) {
      skipped.busy++
      continue
    }
    if (isDisabledAgent(agent)) {
      skipped.disabled++
      continue
    }
    if (agent.status !== 'online') {
      skipped.offline++
      continue
    }
    if (agent.id === LOCAL_AGENT_ID) {
      local.push(agent)
    } else {
      remote.push(agent)
    }
  }

  return {
    targets: [...remote, ...local],
    skipped
  }
}

/**
 * 构造一键更新的二次确认弹窗文案：写清目标清单、当前版本、跳过数量与本机顺序。
 */
export function formatBatchSelfUpdateConfirm(
  targets: readonly Agent[],
  skipped: BatchSelfUpdateSkipped
): string {
  const MAX_LIST = 12
  const listed = targets.slice(0, MAX_LIST).map((a) => {
    const name = displayNameOf(a)
    const ver = a.version ? `（当前 ${a.version}）` : ''
    return `• ${name}${ver}`
  })
  if (targets.length > MAX_LIST) {
    listed.push(`• …等共 ${targets.length} 台`)
  }

  const lines: string[] = [
    `将为以下 ${targets.length} 台在线服务器拉取并重建 Arkade 组件镜像：`,
    listed.join('\n')
  ]

  const hasLocal = targets.some((a) => a.id === LOCAL_AGENT_ID)
  if (hasLocal && targets.length > 1) {
    lines.push('将先向远程服务器下发更新，最后再更新内置本机，避免 Hub 重启中断下发。')
  }

  const skipParts: string[] = []
  if (skipped.offline > 0) skipParts.push(`${skipped.offline} 台离线/待接入`)
  if (skipped.disabled > 0) skipParts.push(`${skipped.disabled} 台已禁用`)
  if (skipped.updating > 0) skipParts.push(`${skipped.updating} 台已在更新中`)
  if (skipped.busy > 0) skipParts.push(`${skipped.busy} 台正在执行其他操作`)
  if (skipParts.length > 0) {
    lines.push(`本次自动跳过：${skipParts.join('、')}。`)
  }

  lines.push('过程中各服务器连接可能短暂中断；你的业务容器、数据卷与编排配置均不会被删除。')
  return lines.join('\n\n')
}

export type BatchSubmitOutcome =
  | { kind: 'accepted'; requestId?: string }
  | { kind: 'unconfirmed' }
  | { kind: 'failed'; message: string }
  | { kind: 'cancelled' }

export type BatchWatchOutcome =
  | { kind: 'updated'; agent: Agent; beforeVersion: string }
  | { kind: 'failed'; message?: string }
  | { kind: 'unconfirmed'; helperSucceeded: boolean; lastObservedVersion?: string }
  | { kind: 'cancelled' }

export interface BatchSelfUpdateItemResult {
  agent: Agent
  outcome: BatchWatchOutcome
}

export interface BatchSelfUpdateHandlers {
  /** 向单台服务器提交自更新请求 */
  submit: (agent: Agent) => Promise<BatchSubmitOutcome>
  /** 持续观察已受理（或断线未确认）的服务器直到出结果 */
  watch: (agent: Agent, requestId?: string) => Promise<BatchWatchOutcome>
  /** 单台服务器尘埃落定时的回调（用于即时释放该行更新状态与刷新进度计数） */
  onSettled?: (result: BatchSelfUpdateItemResult) => void
  /** 远程提交并发上限，默认 4，避免一次打爆 Hub 连接数 */
  submitConcurrency?: number
}

/**
 * 执行批量自更新：
 * 1. 先按受控并发向全部远程节点提交，提交受理后立即并发进入各自观察流程；
 * 2. 所有远程节点的提交请求全部返回后，再提交内置本机（agent-local）；
 * 3. 等待本批所有节点观察完成并返回逐台结果（保持输入顺序）。
 */
export async function executeBatchSelfUpdate(
  targets: readonly Agent[],
  handlers: BatchSelfUpdateHandlers
): Promise<BatchSelfUpdateItemResult[]> {
  if (targets.length === 0) return []

  const results = new Array<BatchSelfUpdateItemResult>(targets.length)
  const watchPromises: Array<Promise<void>> = []
  const concurrency = Math.max(1, handlers.submitConcurrency ?? 4)

  const record = (index: number, agent: Agent, outcome: BatchWatchOutcome): void => {
    const item: BatchSelfUpdateItemResult = { agent, outcome }
    results[index] = item
    handlers.onSettled?.(item)
  }

  const submitOne = async (index: number, agent: Agent): Promise<void> => {
    const submitted = await handlers.submit(agent)
    if (submitted.kind === 'cancelled') {
      record(index, agent, { kind: 'cancelled' })
      return
    }
    if (submitted.kind === 'failed') {
      record(index, agent, { kind: 'failed', message: submitted.message })
      return
    }
    const requestId = submitted.kind === 'accepted' ? submitted.requestId : undefined
    const watchTask = handlers.watch(agent, requestId).then((outcome) => {
      record(index, agent, outcome)
    })
    watchPromises.push(watchTask)
  }

  const remoteIndices: number[] = []
  const localIndices: number[] = []
  targets.forEach((agent, idx) => {
    if (agent.id === LOCAL_AGENT_ID) {
      localIndices.push(idx)
    } else {
      remoteIndices.push(idx)
    }
  })

  // 阶段 1：受控并发提交所有远程服务器
  let cursor = 0
  const workerCount = Math.min(concurrency, remoteIndices.length)
  const workers = Array.from({ length: workerCount }, async () => {
    while (cursor < remoteIndices.length) {
      const idx = remoteIndices[cursor++]!
      await submitOne(idx, targets[idx]!)
    }
  })
  await Promise.all(workers)

  // 阶段 2：远程全部提交完成后，再提交内置本机（Hub 宿主机）
  for (const idx of localIndices) {
    await submitOne(idx, targets[idx]!)
  }

  // 等待全部观察完成
  await Promise.all(watchPromises)
  return results
}

export interface BatchSelfUpdateSummary {
  level: 'success' | 'warning' | 'error'
  message: string
}

/**
 * 把逐台结果压缩为一条清晰的汇总提示，避免批量更新时弹出一堆重叠 toast。
 */
export function summarizeBatchSelfUpdate(
  results: readonly BatchSelfUpdateItemResult[]
): BatchSelfUpdateSummary | null {
  const effective = results.filter((r) => r.outcome.kind !== 'cancelled')
  if (effective.length === 0) return null

  const updated = effective.filter((r) => r.outcome.kind === 'updated')
  const failed = effective.filter((r) => r.outcome.kind === 'failed')
  const unconfirmed = effective.filter((r) => r.outcome.kind === 'unconfirmed')

  if (failed.length === 0 && unconfirmed.length === 0) {
    return {
      level: 'success',
      message: `一键更新完成：${updated.length} 台服务器均已更新到新版本`
    }
  }

  const parts: string[] = []
  if (updated.length > 0) parts.push(`${updated.length} 台已更新`)
  if (failed.length > 0) parts.push(`${failed.length} 台失败`)
  if (unconfirmed.length > 0) parts.push(`${unconfirmed.length} 台未确认新版本上线`)

  const details: string[] = []
  for (const item of failed.slice(0, 3)) {
    const name = displayNameOf(item.agent)
    const msg = item.outcome.kind === 'failed' && item.outcome.message ? `：${item.outcome.message}` : ''
    details.push(`${name}${msg}`)
  }
  if (failed.length > 3) {
    details.push(`其余 ${failed.length - 3} 台失败`)
  }
  if (unconfirmed.length > 0 && details.length < 3) {
    const names = unconfirmed.slice(0, 3 - details.length).map((i) => displayNameOf(i.agent))
    details.push(`未确认：${names.join('、')}`)
  }

  const detailText = details.length > 0 ? `（${details.join('；')}）` : ''
  const level: BatchSelfUpdateSummary['level'] =
    updated.length === 0 && unconfirmed.length === 0 ? 'error' : 'warning'

  return {
    level,
    message: `一键更新结束：${parts.join('，')}${detailText}`
  }
}
