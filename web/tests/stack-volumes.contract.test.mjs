/**
 * 编排详情「存储卷」页签契约测试
 *
 * 覆盖：
 * 1. `filterStackVolumes` / `pickSelectedVolume` 真实行为（标签命中、外部卷挂载命中、
 *    绝不按前缀误匹配、旧 Agent `containers: null` 兼容、稳定排序）；
 * 2. 三个相关 SFC（StackDetailView / StackVolumesPanel / VolumeFileBrowser）真实模板编译；
 * 3. 新 SFC 中所有 Naive UI 标签均已显式 import；
 * 4. 关键安全与交互接线：未保存切页/切卷拦截、并发槽位取消与卸载中断、乐观锁防竞态保存。
 */
import test from 'node:test'
import assert from 'node:assert/strict'
import { readFileSync } from 'node:fs'
import { fileURLToPath } from 'node:url'
import { dirname, resolve } from 'node:path'
import { parse, compileScript, compileTemplate } from 'vue/compiler-sfc'

const root = resolve(dirname(fileURLToPath(import.meta.url)), '..')
const readSrc = (rel) => readFileSync(resolve(root, 'src', rel), 'utf8')

const { COMPOSE_PROJECT_LABEL, filterStackVolumes, pickSelectedVolume } = await import(
  '../src/components/stack/stackVolumesModel.ts'
)

test('filterStackVolumes 按项目标签与容器引用精确筛选，不按前缀误匹配', () => {
  const volumes = [
    {
      name: 'act-runner_runner-data',
      driver: 'local',
      mountpoint: '/var/lib/docker/volumes/act-runner_runner-data/_data',
      in_use: true,
      containers: ['/act-runner'],
      labels: { [COMPOSE_PROJECT_LABEL]: 'act-runner' }
    },
    {
      name: 'act-runner_stopped-cache',
      driver: 'local',
      mountpoint: '/var/lib/docker/volumes/act-runner_stopped-cache/_data',
      in_use: false,
      containers: null,
      labels: { [COMPOSE_PROJECT_LABEL]: 'act-runner' }
    },
    {
      name: 'shared-certs',
      driver: 'local',
      mountpoint: '/var/lib/docker/volumes/shared-certs/_data',
      in_use: true,
      containers: ['act-runner', 'nginx-edge'],
      labels: {}
    },
    {
      // 名称前缀像 act-runner，但既不是本项目标签也没有本项目容器挂载：绝不能误收进来
      name: 'act-runner_unrelated',
      driver: 'local',
      mountpoint: '/var/lib/docker/volumes/act-runner_unrelated/_data',
      in_use: true,
      containers: ['act-runner-2'],
      labels: { [COMPOSE_PROJECT_LABEL]: 'act-runner-2' }
    }
  ]

  const result = filterStackVolumes(volumes, 'act-runner', [{ name: 'act-runner' }])
  assert.deepEqual(
    result.map((item) => ({
      name: item.volume.name,
      source: item.source,
      used: item.usedByStackContainers
    })),
    [
      { name: 'act-runner_runner-data', source: 'project', used: ['act-runner'] },
      { name: 'act-runner_stopped-cache', source: 'project', used: [] },
      { name: 'shared-certs', source: 'external', used: ['act-runner'] }
    ]
  )
})

test('pickSelectedVolume 优先保持原选中，失效时回退首项', () => {
  const items = [
    { volume: { name: 'v1' }, source: 'project', usedByStackContainers: [] },
    { volume: { name: 'v2' }, source: 'external', usedByStackContainers: [] }
  ]
  assert.equal(pickSelectedVolume(items, 'v2'), 'v2')
  assert.equal(pickSelectedVolume(items, 'missing'), 'v1')
  assert.equal(pickSelectedVolume(items, ''), 'v1')
  assert.equal(pickSelectedVolume([], 'v1'), '')
})

test('编排存储卷相关 SFC 真实编译通过且 Naive UI import 完整', () => {
  const targets = [
    'views/StackDetailView.vue',
    'components/stack/StackVolumesPanel.vue',
    'components/volume/VolumeFileBrowser.vue'
  ]
  const toPascal = (tag) =>
    tag
      .split('-')
      .filter(Boolean)
      .map((s) => s.charAt(0).toUpperCase() + s.slice(1))
      .join('')

  for (const rel of targets) {
    const filename = resolve(root, 'src', rel)
    const src = readFileSync(filename, 'utf8')
    const { descriptor, errors } = parse(src, { filename })
    assert.deepEqual(errors, [], `${rel} 解析失败`)
    const script = compileScript(descriptor, { id: rel })
    const template = compileTemplate({
      source: descriptor.template.content,
      filename,
      id: rel,
      compilerOptions: { bindingMetadata: script.bindings }
    })
    assert.deepEqual(template.errors, [], `${rel} 模板编译失败`)

    const usedTags = [...new Set([...descriptor.template.content.matchAll(/<(n-[a-z-]+)/g)].map((m) => m[1]))]
    const naiveImports = [...src.matchAll(/import\s*\{([^}]*)\}\s*from\s*['"]naive-ui['"]/g)]
      .map((m) => m[1])
      .join(',')
    const missing = usedTags.filter((tag) => !new RegExp(`\\b${toPascal(tag)}\\b`).test(naiveImports))
    assert.deepEqual(missing, [], `${rel} 缺少 Naive UI import: ${missing.join(', ')}`)
  }
})

test('编排详情页与内嵌卷文件浏览器接线与保护完整', () => {
  const detailSrc = readSrc('views/StackDetailView.vue')
  const panelSrc = readSrc('components/stack/StackVolumesPanel.vue')
  const browserSrc = readSrc('components/volume/VolumeFileBrowser.vue')

  assert.match(detailSrc, /name="volumes"\s+tab="存储卷"/)
  assert.match(detailSrc, /:on-before-leave="handleBeforeTabLeave"/)
  assert.match(detailSrc, /confirmLeaveDirty\(\)/)

  assert.match(panelSrc, /listVolumes/)
  assert.match(panelSrc, /filterStackVolumes/)
  assert.match(panelSrc, /VolumeFileBrowser/)
  assert.match(panelSrc, /name:\s*'agent-volume-files'/)
  assert.match(panelSrc, /confirmLeaveDirty\(\)/)

  assert.match(browserSrc, /useVolumeFiles\(/)
  assert.match(browserSrc, /useVolumeActions\(/)
  assert.match(browserSrc, /useVolumeDownload\(/)
  assert.match(browserSrc, /useUnsavedGuard\(/)
  assert.match(browserSrc, /store\.openFile\(path, entry\.size\)/)
  assert.match(browserSrc, /@cancel="store\.cancelRead"/)
  assert.match(browserSrc, /onUnmounted[\s\S]{0,200}invalidateFileRequests\(\)/)
  assert.match(browserSrc, /savedPath !== store\.openFilePath\.value/)
})
