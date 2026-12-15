import assert from 'node:assert/strict'
import { readFileSync } from 'node:fs'
import test from 'node:test'
import {
  LOCAL_AGENT_ID,
  executeBatchSelfUpdate,
  formatBatchSelfUpdateConfirm,
  selectBatchSelfUpdateTargets,
  summarizeBatchSelfUpdate
} from '../src/utils/agentBatchSelfUpdate.ts'

const mkAgent = (id, overrides = {}) => ({
  id,
  name: id,
  display_name: overrides.display_name ?? id,
  status: 'online',
  version: '0.26.0',
  disabled: false,
  ...overrides
})

test('只筛选在线且未禁用的远程 Agent，自动跳过内置本机 Hub 与不可用节点', () => {
  const agents = [
    mkAgent(LOCAL_AGENT_ID, { display_name: '本机 Hub' }),
    mkAgent('remote-1'),
    mkAgent('offline-1', { status: 'offline' }),
    mkAgent('pending-1', { status: 'pending' }),
    mkAgent('disabled-1', { disabled: true }),
    mkAgent('updating-1'),
    mkAgent('busy-1'),
    mkAgent('remote-2')
  ]
  const { targets, skipped } = selectBatchSelfUpdateTargets(
    agents,
    new Set(['updating-1']),
    'busy-1'
  )
  assert.deepEqual(
    targets.map((a) => a.id),
    ['remote-1', 'remote-2']
  )
  assert.deepEqual(skipped, {
    local: 1,
    offline: 2,
    disabled: 1,
    updating: 1,
    busy: 1
  })
})

test('二次确认文案写清仅更新远程 Agent、不包含 Hub 本机及跳过统计', () => {
  const targets = [
    mkAgent('remote-1', { display_name: '节点A', version: '0.26.0' })
  ]
  const text = formatBatchSelfUpdateConfirm(targets, {
    local: 1,
    offline: 1,
    disabled: 1,
    updating: 0,
    busy: 0
  })
  assert.match(text, /节点A（当前 0\.26\.0）/)
  assert.match(text, /不包含 Hub 本机/)
  assert.match(text, /Hub 本机（不参与一键更新）、1 台离线\/待接入、1 台已禁用/)
})

test('批量执行并发提交远程 Agent，单台失败不阻塞其它节点', async () => {
  const targets = [
    mkAgent('remote-1'),
    mkAgent('remote-2'),
    mkAgent('remote-3')
  ]
  const events = []
  const settled = []

  const results = await executeBatchSelfUpdate(targets, {
    submitConcurrency: 2,
    submit: async (agent) => {
      events.push(`submit:${agent.id}`)
      if (agent.id === 'remote-2') {
        return { kind: 'failed', message: '未找到编排文件' }
      }
      if (agent.id === 'remote-3') {
        return { kind: 'unconfirmed' }
      }
      return { kind: 'accepted', requestId: `req-${agent.id}` }
    },
    watch: async (agent, requestId) => {
      events.push(`watch:${agent.id}:${requestId ?? 'none'}`)
      return {
        kind: 'updated',
        agent: { ...agent, version: '0.26.1' },
        beforeVersion: agent.version
      }
    },
    onSettled: (item) => settled.push(`${item.agent.id}:${item.outcome.kind}`)
  })

  // 提交阶段已失败的 remote-2 不会进入 watch
  assert.equal(events.some((e) => e.startsWith('watch:remote-2')), false)
  // 断线未确认的 remote-3 仍进入无 requestId 观察
  assert.ok(events.includes('watch:remote-3:none'))

  assert.equal(results.length, 3)
  assert.equal(results[0].outcome.kind, 'updated')
  assert.equal(results[1].outcome.kind, 'failed')
  assert.equal(results[2].outcome.kind, 'updated')
  assert.equal(settled.length, 3)
})

test('汇总结果按成功、部分失败、全失败与全取消分别生成准确提示', () => {
  const a1 = mkAgent('n1', { display_name: '节点1' })
  const a2 = mkAgent('n2', { display_name: '节点2' })

  assert.equal(
    summarizeBatchSelfUpdate([{ agent: a1, outcome: { kind: 'cancelled' } }]),
    null
  )

  const allOk = summarizeBatchSelfUpdate([
    { agent: a1, outcome: { kind: 'updated', agent: a1, beforeVersion: '0.26.0' } },
    { agent: a2, outcome: { kind: 'updated', agent: a2, beforeVersion: '0.26.0' } }
  ])
  assert.equal(allOk?.level, 'success')
  assert.match(allOk?.message ?? '', /2 台 Agent 均已更新/)

  const partial = summarizeBatchSelfUpdate([
    { agent: a1, outcome: { kind: 'updated', agent: a1, beforeVersion: '0.26.0' } },
    { agent: a2, outcome: { kind: 'failed', message: '拉取超时' } }
  ])
  assert.equal(partial?.level, 'warning')
  assert.match(partial?.message ?? '', /1 台已更新，1 台失败.*节点2：拉取超时/)

  const allFail = summarizeBatchSelfUpdate([
    { agent: a2, outcome: { kind: 'failed', message: '离线' } }
  ])
  assert.equal(allFail?.level, 'error')
})

test('服务器列表页接入一键更新 Agent 按钮并与单行共用提交观察逻辑', () => {
  const view = readFileSync(new URL('../src/views/AgentListView.vue', import.meta.url), 'utf8')
  assert.match(view, /handleBatchSelfUpdate/)
  assert.match(view, /一键更新 Agent/)
  assert.match(view, /executeBatchSelfUpdate/)
  assert.match(view, /submitSingleSelfUpdate/)
  assert.match(view, /observeSingleSelfUpdate/)
})
