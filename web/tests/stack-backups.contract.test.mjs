import assert from 'node:assert/strict'
import { readFileSync } from 'node:fs'
import { registerHooks } from 'node:module'
import { fileURLToPath } from 'node:url'
import { dirname, resolve } from 'node:path'
import { parse, compileScript, compileTemplate } from 'vue/compiler-sfc'

const root = resolve(dirname(fileURLToPath(import.meta.url)), '..')

// 编译新增备份管理组件与详情壳页面，确认模板绑定无误。
for (const path of ['components/stack/StackBackupsPanel.vue', 'views/StackDetailView.vue']) {
  const filename = resolve(root, 'src', path)
  const { descriptor, errors } = parse(readFileSync(filename, 'utf8'), { filename })
  assert.deepEqual(errors, [], path)
  const script = compileScript(descriptor, { id: path })
  const template = compileTemplate({
    source: descriptor.template.content,
    filename,
    id: path,
    compilerOptions: { bindingMetadata: script.bindings }
  })
  assert.deepEqual(template.errors, [], path)
  assert.ok(script.content.length > 0)
}

// 校验 API 客户端路径编码、下载 URL 与恢复/删除请求语义。
const calls = []
const reqStub = `data:text/javascript,${encodeURIComponent(`
export async function httpGet(url) { globalThis.__BK_CALL__('GET', url); return { name: 'demo', backups: [{ id: '20260401-120000', name: 'demo', created_at: 1700000000, size_bytes: 1024, files: ['compose.yml'], volumes: [], has_env: false }] } }
export async function httpPost(url, body) { globalThis.__BK_CALL__('POST', url, body); return { name: 'demo', backup_id: '20260401-120000', config_hash: 'h', hub_synced: true, restored_files: ['compose.yml'], restored_volumes: [] } }
export async function httpPut(url, body) { globalThis.__BK_CALL__('PUT', url, body); return { configured: true, enabled: true, cron_expr: '0 3 * * *', include_volumes: false, last_run_at: 0, last_status: '', next_run_at: 1700003600, updated_at: 1700000000 } }
export async function httpDelete(url) { globalThis.__BK_CALL__('DELETE', url); return { name: 'demo', backup_id: '20260401-120000', deleted: true } }
`)}`
globalThis.__BK_CALL__ = (method, url, body) => { calls.push({ method, url, body }) }
const hook = registerHooks({
  resolve(specifier, context, next) {
    if (specifier === './request' && context.parentURL?.includes('/api/stackBackups.ts')) {
      return { url: reqStub, shortCircuit: true }
    }
    return next(specifier, context)
  }
})
const api = await import('../src/api/stackBackups.ts')
hook.deregister()

const list = await api.listStackBackups('ag/1', 'my stack')
assert.equal(list.backups.length, 1)
assert.equal(calls[0].method, 'GET')
assert.equal(calls[0].url, '/agents/ag%2F1/stacks/my%20stack/backups')

assert.equal(
  api.stackBackupDownloadUrl('ag/1', 'my stack', '20260401-120000'),
  '/api/agents/ag%2F1/stacks/my%20stack/backups/20260401-120000/download'
)

const restored = await api.restoreStackBackup('ag/1', 'my stack', '20260401-120000', {
  restore_volumes: true,
  stop_before_restore: true,
  confirmation: true
})
assert.equal(restored.hub_synced, true)
assert.equal(calls[1].method, 'POST')
assert.equal(calls[1].url, '/agents/ag%2F1/stacks/my%20stack/backups/20260401-120000/restore')
assert.equal(calls[1].body.confirmation, true)

const deleted = await api.deleteStackBackup('ag/1', 'my stack', '20260401-120000')
assert.equal(deleted.deleted, true)
assert.equal(calls[2].method, 'DELETE')
assert.equal(calls[2].url, '/agents/ag%2F1/stacks/my%20stack/backups/20260401-120000')

delete globalThis.__BK_CALL__
console.log('✓ Stack backups contract: SFC compile, API path encoding, download URL, restore & delete passed')
