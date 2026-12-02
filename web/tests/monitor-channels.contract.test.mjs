import test from 'node:test'
import assert from 'node:assert/strict'
import { readFileSync } from 'node:fs'
import { resolve } from 'node:path'

const root = resolve(import.meta.dirname, '..')
const read = (rel) => readFileSync(resolve(root, rel), 'utf8')

test('监控通知渠道契约覆盖企业微信、飞书与通用 Webhook', () => {
  const api = read('src/api/monitor.ts')
  for (const token of ['wecom_enabled', 'feishu_enabled', 'webhook_enabled', "'wecom'", "'feishu'", "'webhook'"]) {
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

  const view = read('src/components/admin/monitor/MonitorChannels.vue')
  assert.ok(view.includes('channel="wecom"'))
  assert.ok(view.includes('channel="feishu"'))
  assert.ok(view.includes('channel="webhook"'))
})
