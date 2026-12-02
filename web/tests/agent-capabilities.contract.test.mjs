import test from 'node:test'
import assert from 'node:assert/strict'
import { readFileSync } from 'node:fs'
import { resolve } from 'node:path'

const root = resolve(import.meta.dirname, '..')
const read = (rel) => readFileSync(resolve(root, rel), 'utf8')

test('Agent 类型与能力协商工具声明完整且遵循宽容兼容边界', () => {
  const agentType = read('src/types/agent.ts')
  assert.match(agentType, /capabilities\?:\s*string\[\]/)

  const capUtil = read('src/utils/agentCapabilities.ts')
  for (const name of [
    'CAP_NETWORK_CREATE',
    'CAP_VOLUME_CREATE',
    'CAP_IMAGE_TAG',
    'CAP_COMPOSE_BACKUP_LIST',
    'CAP_COMPOSE_CONFIG_READ',
    'supportsAgentCapability',
    'capabilityBlockReason'
  ]) {
    assert.ok(capUtil.includes(name), `agentCapabilities.ts 应导出 ${name}`)
  }
  // 宽容兼容：未上报 capabilities 或为空数组时不得误拦
  assert.match(capUtil, /!Array\.isArray\(caps\)\s*\|\|\s*caps\.length === 0/)
})

test('资源与编排视图已接入能力协商置灰与升级提示', () => {
  const netView = read('src/views/NetworkListView.vue')
  assert.ok(netView.includes('CAP_NETWORK_CREATE'))
  assert.ok(netView.includes('capabilityBlockReason'))

  const volView = read('src/views/VolumeListView.vue')
  assert.ok(volView.includes('CAP_VOLUME_CREATE'))
  assert.ok(volView.includes('capabilityBlockReason'))

  const imgView = read('src/views/ImageListView.vue')
  assert.ok(imgView.includes('CAP_IMAGE_TAG'))
  assert.ok(imgView.includes('capabilityBlockReason'))

  const stackView = read('src/views/StackDetailView.vue')
  assert.ok(stackView.includes('CAP_COMPOSE_CONFIG_READ'))
  assert.ok(stackView.includes('CAP_COMPOSE_BACKUP_LIST'))
})
