import assert from 'node:assert/strict'
import { readFileSync } from 'node:fs'
import { registerHooks } from 'node:module'
import { fileURLToPath } from 'node:url'
import { dirname, resolve } from 'node:path'
import { parse, compileScript, compileTemplate } from 'vue/compiler-sfc'

const root = resolve(dirname(fileURLToPath(import.meta.url)), '..')

// 编译交互式终端组件与容器详情页
for (const path of [
  'components/container/ContainerTerminal.vue',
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

// 校验 containerTerminalWsUrl 协议切换与编码契约
const reqStub = `data:text/javascript,${encodeURIComponent(`
export async function httpGet() { return {} }
export async function httpPost() { return {} }
export async function httpDelete() { return {} }
`)}`
const hook = registerHooks({
  resolve(specifier, context, next) {
    if (specifier === './request' && context.parentURL?.includes('/api/containers.ts')) {
      return { url: reqStub, shortCircuit: true }
    }
    return next(specifier, context)
  }
})
const api = await import('../src/api/containers.ts')
hook.deregister()

const wsUrl = api.containerTerminalWsUrl(
  'agent/1',
  'ctr/abc',
  { shell: '/bin/bash', user: 'root', workdir: '/app', cols: 120, rows: 36 },
  { protocol: 'https:', host: 'arkade.example.com:8443' }
)
assert.equal(
  wsUrl,
  'wss://arkade.example.com:8443/api/agents/agent%2F1/containers/ctr%2Fabc/terminal?shell=%2Fbin%2Fbash&user=root&workdir=%2Fapp&cols=120&rows=36'
)

const httpWsUrl = api.containerTerminalWsUrl(
  'agent-local',
  'ctr1',
  { shell: '/bin/sh' },
  { protocol: 'http:', host: '127.0.0.1:8080' }
)
assert.equal(httpWsUrl, 'ws://127.0.0.1:8080/api/agents/agent-local/containers/ctr1/terminal?shell=%2Fbin%2Fsh')

// 校验卸载清理与能力协商常量
const src = readFileSync(resolve(root, 'src/components/container/ContainerTerminal.vue'), 'utf8')
assert.match(src, /CAP_CONTAINER_TERMINAL/)
assert.match(src, /onBeforeUnmount/)
assert.match(src, /type:\s*'resize'/)
assert.match(src, /binaryType\s*=\s*'arraybuffer'/)

console.log('✓ Container interactive PTY terminal contract: 2 compiled SFCs, WS URL, resize & cleanup passed')
