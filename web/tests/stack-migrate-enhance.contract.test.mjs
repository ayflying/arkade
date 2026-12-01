import assert from 'node:assert/strict'
import { readFileSync } from 'node:fs'
import { registerHooks } from 'node:module'
import { fileURLToPath } from 'node:url'
import { dirname, resolve } from 'node:path'
import { parse, compileScript, compileTemplate } from 'vue/compiler-sfc'

const root = resolve(dirname(fileURLToPath(import.meta.url)), '..')

// 编译增强后的 StackMigrateModal.vue
const filename = resolve(root, 'src/components/stack/StackMigrateModal.vue')
const { descriptor, errors } = parse(readFileSync(filename, 'utf8'), { filename })
assert.deepEqual(errors, [])
const script = compileScript(descriptor, { id: 'StackMigrateModal.vue' })
const template = compileTemplate({
  source: descriptor.template.content,
  filename,
  id: 'StackMigrateModal.vue',
  compilerOptions: { bindingMetadata: script.bindings }
})
assert.deepEqual(template.errors, [])

// 验证预检、停源一致性、失败残留清理 API 契约与 nested residual 归一化
const calls = []
const reqStub = `data:text/javascript,${encodeURIComponent(`
export async function httpGet(url) { globalThis.__MIG_CALL__('GET', url); return { task: { task_id: 't1', name: 'pg', action: 'migrate', status: 'failed', output: [], next_cursor: 0, migrate: { residual: { compose_written: true, volumes_restored: 1, restored_volume_names: ['pg_data'], source_stopped: true } } } } }
export async function httpPost(url, body) { globalThis.__MIG_CALL__('POST', url, body); return { ready: true, blockers: [], warnings: [], target_disk_known: true, image_count: 1, volumes: ['pg_data'], bind_dirs: 0, external_volumes: [], published_ports: [5432], task_id: 't1', target_agent_id: 'dst', compose_removed: true, volumes_removed: ['pg_data'], task: { task_id: 't1', name: 'pg', action: 'migrate', status: 'queued', output: [], next_cursor: 0 } } }
`)}`
globalThis.__MIG_CALL__ = (method, url, body) => { calls.push({ method, url, body }) }
const hook = registerHooks({
  resolve(specifier, context, next) {
    if (specifier === './request' && context.parentURL?.includes('/api/stackOperationTasks.ts')) {
      return { url: reqStub, shortCircuit: true }
    }
    if (specifier === '@/types/api' && context.parentURL?.includes('/api/stackOperationTasks.ts')) {
      return { url: new URL('../src/types/api.ts', import.meta.url).href, shortCircuit: true }
    }
    if (specifier === '@/types/stackOperationTask' && context.parentURL?.includes('/api/stackOperationTasks.ts')) {
      return { url: new URL('../src/types/stackOperationTask.ts', import.meta.url).href, shortCircuit: true }
    }
    return next(specifier, context)
  }
})
const api = await import('../src/api/stackOperationTasks.ts')
hook.deregister()

const rep = await api.preflightStackMigrate('src/1', 'pg db', {
  target_agent_id: 'dst',
  include_volumes: true,
  start_after: false
})
assert.equal(rep.ready, true)
assert.equal(calls[0].url, '/agents/src%2F1/stacks/pg%20db/migrate-preflight')

await api.migrateStack('src/1', 'pg db', 'req-1', {
  target_agent_id: 'dst',
  include_volumes: true,
  stop_source_before_volumes: true,
  start_after: false,
  confirmation: true
})
assert.equal(calls[1].body.stop_source_before_volumes, true)

const polled = await api.getStackOperationTask('src/1', 'pg db', 't1', 0)
assert.equal(polled.residual?.compose_written, true)
assert.deepEqual(polled.residual?.restored_volume_names, ['pg_data'])
assert.equal(polled.residual?.source_stopped, true)

const cleaned = await api.cleanupStackMigrateResidual('src/1', 'pg db', 't1')
assert.equal(cleaned.compose_removed, true)
assert.equal(calls[3].url, '/agents/src%2F1/stacks/pg%20db/migrate-tasks/t1/cleanup')

delete globalThis.__MIG_CALL__
console.log('✓ Stack migrate enhancements contract: preflight, stop-source, nested residual & cleanup passed')
