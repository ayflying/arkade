/**
 * 镜像仓库统一授权前端契约测试
 *
 * 跑法：node tests/registry-settings.contract.test.mjs
 */
import test from 'node:test'
import assert from 'node:assert/strict'
import { readFileSync } from 'node:fs'
import { dirname, join } from 'node:path'
import { fileURLToPath } from 'node:url'
import { registerHooks } from 'node:module'

const here = dirname(fileURLToPath(import.meta.url))
const srcRoot = join(here, '..', 'src')

const calls = []
const requestStub = `
export async function httpGet(url) {
  globalThis.__REG_STUB__.calls.push({ method: 'GET', url })
  return globalThis.__REG_STUB__.response
}
export async function httpPost(url, body) {
  globalThis.__REG_STUB__.calls.push({ method: 'POST', url, body })
  return globalThis.__REG_STUB__.response
}
export async function httpPut(url, body) {
  globalThis.__REG_STUB__.calls.push({ method: 'PUT', url, body })
  return globalThis.__REG_STUB__.response
}
export async function httpDelete(url) {
  globalThis.__REG_STUB__.calls.push({ method: 'DELETE', url })
  return globalThis.__REG_STUB__.response
}
`
const stubUrl = `data:text/javascript;base64,${Buffer.from(requestStub, 'utf8').toString('base64')}`

registerHooks({
  resolve(specifier, context, nextResolve) {
    if (specifier === './request' && context.parentURL?.includes('/api/registries.ts')) {
      return { url: stubUrl, shortCircuit: true }
    }
    return nextResolve(specifier, context)
  }
})

globalThis.__REG_STUB__ = { calls, response: {} }
const api = await import('../src/api/registries.ts')

test('镜像仓库 API 契约：路径、方法、CAS 版本与编码一致', async () => {
  calls.length = 0
  globalThis.__REG_STUB__.response = {
    registries: [
      {
        id: 'reg-1',
        name: 'Harbor',
        kind: 'harbor',
        server_address: 'harbor.local',
        username: 'robot',
        has_password: true,
        rewrite_prefix: 'ghcr.io/org',
        rewrite_target: 'harbor.local/org',
        enabled: true,
        version: 1,
        created_at: 1,
        updated_at: 1
      }
    ]
  }
  const items = await api.listRegistries()
  assert.equal(items.length, 1)
  assert.deepEqual(calls[0], { method: 'GET', url: '/settings/registries' })

  globalThis.__REG_STUB__.response = { registry: items[0] }
  await api.createRegistry({
    name: 'Harbor',
    kind: 'harbor',
    server_address: 'harbor.local',
    username: 'robot',
    password: 'secret',
    clear_password: false,
    rewrite_prefix: '',
    rewrite_target: '',
    enabled: true
  })
  assert.equal(calls[1].method, 'POST')
  assert.equal(calls[1].url, '/settings/registries')
  assert.equal(calls[1].body.version, 0)

  await api.updateRegistry('reg/1', {
    name: 'Harbor 2',
    kind: 'harbor',
    server_address: 'harbor.local',
    username: 'robot',
    password: '',
    clear_password: false,
    rewrite_prefix: '',
    rewrite_target: '',
    enabled: true,
    version: 1
  })
  assert.equal(calls[2].method, 'PUT')
  assert.equal(calls[2].url, '/settings/registries/reg%2F1')
  assert.equal(calls[2].body.version, 1)

  globalThis.__REG_STUB__.response = { deleted: true }
  await api.deleteRegistry('reg/1')
  assert.deepEqual(calls[3], { method: 'DELETE', url: '/settings/registries/reg%2F1' })
})

test('系统设置已挂接镜像仓库页签且组件不回显密码', () => {
  const settingsView = readFileSync(join(srcRoot, 'views', 'SettingsView.vue'), 'utf8')
  assert.match(settingsView, /RegistrySettings/)
  assert.match(settingsView, /name="registries"/)
  assert.match(settingsView, /tab="镜像仓库"/)

  const editor = readFileSync(join(srcRoot, 'components', 'admin', 'RegistryEditor.vue'), 'utf8')
  assert.match(editor, /clear_password/)
  assert.match(editor, /has_password/)
  assert.match(editor, /autocomplete="new-password"/)

  const panel = readFileSync(join(srcRoot, 'components', 'admin', 'RegistrySettings.vue'), 'utf8')
  assert.match(panel, /confirmAction/)
  assert.match(panel, /已保存密文/)
})
