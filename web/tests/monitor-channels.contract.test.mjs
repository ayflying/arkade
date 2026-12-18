import test from 'node:test'
import assert from 'node:assert/strict'
import { readFileSync } from 'node:fs'
import { resolve } from 'node:path'

const root = resolve(import.meta.dirname, '..')
const read = (rel) => readFileSync(resolve(root, rel), 'utf8')

test('多实例监控通知通道契约覆盖钉钉、企业微信、飞书、通用 Webhook 与邮件', () => {
  const api = read('src/api/monitor.ts')
  for (const token of [
    'wecom_enabled',
    'feishu_enabled',
    'webhook_enabled',
    "'wecom'",
    "'feishu'",
    "'webhook'",
    'createMonitorChannel',
    'updateMonitorChannel',
    'toggleMonitorChannel',
    'deleteMonitorChannel',
    'testMonitorChannelById'
  ]) {
    assert.ok(api.includes(token), `api/monitor.ts 应包含 ${token}`)
  }

  const form = read('src/components/admin/monitor/monitorForm.ts')
  for (const token of ['wecom_enabled', 'feishu_enabled', 'webhook_enabled', 'generic_webhook']) {
    assert.ok(form.includes(token), `monitorForm.ts 应包含 ${token}`)
  }

  const fmt = read('src/components/admin/monitor/monitorFormat.ts')
  assert.ok(fmt.includes("wecom: '企业微信'"))
  assert.ok(fmt.includes("feishu: '飞书'"))
  assert.ok(fmt.includes("webhook: '通用 Webhook'"))

  const listView = read('src/components/admin/monitor/MonitorChannels.vue')
  assert.ok(listView.includes('添加通知通道'), '应包含添加通知通道按钮')
  assert.ok(listView.includes('MonitorChannelModal'), '应使用弹窗添加/编辑通道')

  const modal = read('src/components/admin/monitor/MonitorChannelModal.vue')
  for (const token of ["value: 'dingtalk'", "value: 'wecom'", "value: 'feishu'", "value: 'webhook'", "value: 'email'"]) {
    assert.ok(modal.includes(token), `MonitorChannelModal.vue 应支持选择 ${token}`)
  }
})
