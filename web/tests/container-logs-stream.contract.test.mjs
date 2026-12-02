import test from 'node:test'
import assert from 'node:assert/strict'
import { readFileSync } from 'node:fs'
import { resolve } from 'node:path'

const root = resolve(import.meta.dirname, '..')
const read = (rel) => readFileSync(resolve(root, rel), 'utf8')

test('容器实时增量日志 SSE 契约完整且具备卸载清理', () => {
  const api = read('src/api/containers.ts')
  assert.ok(api.includes('containerLogsStreamUrl'))
  assert.ok(api.includes('/logs/stream?tail='))

  const comp = read('src/components/container/ContainerDetailLogs.vue')
  for (const token of ['EventSource', 'containerLogsStreamUrl', "addEventListener('snapshot'", "addEventListener('append'", 'onUnmounted', 'closeStream']) {
    assert.ok(comp.includes(token), `ContainerDetailLogs.vue 应包含 ${token}`)
  }
})
