import assert from 'node:assert/strict'
import { readFileSync } from 'node:fs'
import { registerHooks } from 'node:module'
import { fileURLToPath } from 'node:url'
import { dirname, resolve } from 'node:path'
import { parse, compileScript, compileTemplate } from 'vue/compiler-sfc'

const root = resolve(dirname(fileURLToPath(import.meta.url)), '..')

// 编译新建网络、新建卷、镜像打标签弹窗及对应列表页
const components = [
  'components/resource/NetworkCreateModal.vue',
  'components/resource/VolumeCreateModal.vue',
  'components/image/ImageTagModal.vue',
  'views/NetworkListView.vue',
  'views/VolumeListView.vue',
  'views/ImageListView.vue'
]
for (const path of components) {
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

// 校验 createNetwork / createVolume / tagImage 的请求路径与载荷
const calls = []
const reqStub = `data:text/javascript,${encodeURIComponent(`
export async function httpGet(url) { globalThis.__RES_CALL__('GET', url); return {} }
export async function httpDelete(url) { globalThis.__RES_CALL__('DELETE', url); return {} }
export async function httpPost(url, body) { globalThis.__RES_CALL__('POST', url, body); return { id: 'net-1', name: 'n1', driver: 'local', image_id: 'img1', repo: 'r/a', tag: 'v1' } }
`)}`
globalThis.__RES_CALL__ = (method, url, body) => { calls.push({ method, url, body }) }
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

await api.createNetwork('ag/1', { name: 'app-net', driver: 'bridge', subnet: '172.30.0.0/24', internal: true })
assert.equal(calls[0].method, 'POST')
assert.equal(calls[0].url, '/agents/ag%2F1/networks')
assert.equal(calls[0].body.name, 'app-net')

await api.createVolume('ag/1', { name: 'app-vol', driver: 'local' })
assert.equal(calls[1].url, '/agents/ag%2F1/volumes')
assert.equal(calls[1].body.name, 'app-vol')

await api.tagImage('ag/1', 'sha256:1234', { repo: 'demo/app', tag: 'v1.0' })
assert.equal(calls[2].url, '/agents/ag%2F1/images/sha256%3A1234/tag')
assert.deepEqual(calls[2].body, { repo: 'demo/app', tag: 'v1.0' })

delete globalThis.__RES_CALL__
console.log('✓ Resource create & image tag contract: 6 compiled SFCs and API routes/payloads passed')
