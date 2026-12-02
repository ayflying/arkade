import assert from 'node:assert/strict'
import { readFileSync } from 'node:fs'
import { registerHooks } from 'node:module'
import { fileURLToPath } from 'node:url'
import { dirname, resolve } from 'node:path'
import { parse, compileScript, compileTemplate } from 'vue/compiler-sfc'

const root = resolve(dirname(fileURLToPath(import.meta.url)), '..')

// 编译容器网络接入管理卡片与容器详情页
for (const path of [
  'components/container/ContainerNetworksCard.vue',
  'views/ContainerDetailView.vue'
]) {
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
}

// 校验 connectNetwork / disconnectNetwork 的请求路径与载荷
const calls = []
const reqStub = `data:text/javascript,${encodeURIComponent(`
export async function httpGet(url) { globalThis.__NET_ATTACH_CALL__('GET', url); return {} }
export async function httpDelete(url) { globalThis.__NET_ATTACH_CALL__('DELETE', url); return {} }
export async function httpPost(url, body) { globalThis.__NET_ATTACH_CALL__('POST', url, body); return { network_id: 'net-1', container_id: 'ctr-1', connected: true } }
`)}`
globalThis.__NET_ATTACH_CALL__ = (method, url, body) => {
  calls.push({ method, url, body })
}
const hook = registerHooks({
  resolve(specifier, context, next) {
    if (specifier === './request' && context.parentURL?.includes('/api/resources.ts')) {
      return { url: reqStub, shortCircuit: true }
    }
    return next(specifier, context)
  }
})
const api = await import('../src/api/resources.ts')
hook.deregister()

await api.connectNetwork('ag/1', 'net/app', {
  container_id: 'ctr-1',
  aliases: ['web', 'api'],
  ipv4_address: '10.243.1.20'
})
assert.equal(calls[0].method, 'POST')
assert.equal(calls[0].url, '/agents/ag%2F1/networks/net%2Fapp/connect')
assert.deepEqual(calls[0].body, {
  container_id: 'ctr-1',
  aliases: ['web', 'api'],
  ipv4_address: '10.243.1.20'
})

await api.disconnectNetwork('ag/1', 'net/app', {
  container_id: 'ctr-1',
  force: true
})
assert.equal(calls[1].method, 'POST')
assert.equal(calls[1].url, '/agents/ag%2F1/networks/net%2Fapp/disconnect')
assert.deepEqual(calls[1].body, {
  container_id: 'ctr-1',
  force: true
})

delete globalThis.__NET_ATTACH_CALL__
console.log('✓ Network connect/disconnect contract: 2 compiled SFCs and API routes/payloads passed')
