/**
 * 服务器改名后全链路不再暴露旧名称的前端契约测试。
 */
import test from 'node:test'
import assert from 'node:assert/strict'
import { readFileSync } from 'node:fs'
import { fileURLToPath } from 'node:url'
import { dirname, resolve } from 'node:path'

const root = resolve(dirname(fileURLToPath(import.meta.url)), '..')
const read = (rel) => readFileSync(resolve(root, rel), 'utf8')

test('ImageListView agentOptions uses agentDisplayName and excludes disabled agents from online', () => {
  const src = read('src/views/ImageListView.vue')
  assert.match(src, /name:\s*agentDisplayName\(a\)/)
  assert.doesNotMatch(src, /name:\s*a\.name\b/)
  assert.match(src, /online:\s*a\.status === 'online' && a\.disabled !== true/)
})

test('agentColumns tooltip does not expose legacy original name', () => {
  const src = read('src/composables/agentColumns.ts')
  assert.doesNotMatch(src, /原始名称/)
  assert.doesNotMatch(src, /row\.name\b/)
  assert.match(src, /title:\s*row\.id\b/)
})

test('AgentEditModal initializes with agentDisplayName, forbids empty name, and hides old name hints', () => {
  const src = read('src/components/agent/AgentEditModal.vue')
  assert.match(src, /agentDisplayName/)
  assert.match(src, /服务器名称不能为空/)
  assert.doesNotMatch(src, /props\.agent\?\.name/)
  assert.doesNotMatch(src, /原始名称/)
})

test('remaining agent selectors and views use agentDisplayName consistently', () => {
  const containerDetail = read('src/views/ContainerDetailView.vue')
  const externalCopy = read('src/components/external/ExternalStackCopyModal.vue')
  const groupAccess = read('src/components/admin/GroupAccessEditor.vue')

  assert.match(containerDetail, /agentDisplayName\(agent\.value\)/)
  assert.match(externalCopy, /agentDisplayName\(a\)/)
  assert.match(groupAccess, /agentDisplayName\(agent\)/)
})
