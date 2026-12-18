/**
 * Kubernetes / K3s 前端契约与模板编译测试
 */
import test from 'node:test'
import assert from 'node:assert/strict'
import { readFileSync } from 'node:fs'
import { fileURLToPath } from 'node:url'
import { dirname, resolve } from 'node:path'
import { parse, compileScript, compileTemplate } from 'vue/compiler-sfc'

const root = resolve(dirname(fileURLToPath(import.meta.url)), '..')

const { buildK8sManifestSnippet } = await import('../src/utils/agentDeploy.ts')
const { mapRuntime } = await import('../src/utils/statusMap.ts')
const { selectBatchSelfUpdateTargets } = await import('../src/utils/agentBatchSelfUpdate.ts')

test('buildK8sManifestSnippet 生成完整的集群内一键部署 YAML', () => {
  const snippet = buildK8sManifestSnippet({
    agentName: 'prod-k3s',
    token: 'tok-abc-123',
    hubUrl: 'https://hub.example.com'
  })
  assert.match(snippet, /kubectl apply -f -/)
  assert.match(snippet, /kind: Namespace[\s\S]*name: arkade-system/)
  assert.match(snippet, /kind: ServiceAccount/)
  assert.match(snippet, /kind: ClusterRoleBinding/)
  assert.match(snippet, /AGENT_TOKEN: "tok-abc-123"/)
  assert.match(snippet, /name: RUNTIME_KIND[\s\S]*value: "kubernetes"/)
  assert.match(snippet, /value: "https:\/\/hub\.example\.com"/)
  assert.match(snippet, /value: "prod-k3s"/)
})

test('mapRuntime 准确区分 K3s 与标准 Kubernetes', () => {
  assert.equal(mapRuntime('kubernetes', 'v1.31.4+k3s1'), 'K3s')
  assert.equal(mapRuntime('kubernetes', 'v1.31.4'), 'Kubernetes')
  assert.equal(mapRuntime('docker', '28.0.1'), 'Docker')
})

test('一键批量更新包含在线 Kubernetes / K3s 集群 Agent', () => {
  const res = selectBatchSelfUpdateTargets(
    [
      { id: 'agent-1', name: 'docker-1', status: 'online', runtime: 'docker' },
      { id: 'agent-k3s', name: 'k3s-1', status: 'online', runtime: 'kubernetes' }
    ],
    new Set(),
    ''
  )
  assert.deepEqual(
    res.targets.map((a) => a.id),
    ['agent-1', 'agent-k3s']
  )
})

test('全部 K8s 页面与组件 SFC 编译通过且 Naive UI import 完整', () => {
  const targets = [
    'components/stack/StackCreateForm.vue',
    'views/StackCreateView.vue',
    'components/k8s/K8sPodLogDrawer.vue',
    'components/k8s/K8sPodTerminalDrawer.vue',
    'components/k8s/K8sStackRevisionsDrawer.vue',
    'components/k8s/K8sNodeLabelsModal.vue',
    'components/k8s/K8sJoinNodeModal.vue',
    'components/k8s/K8sAdoptStackModal.vue',
    'views/k8s/K8sWorkloadsView.vue',
    'views/k8s/K8sPodsView.vue',
    'views/k8s/K8sNodesView.vue',
    'views/k8s/K8sNetworkView.vue',
    'views/k8s/K8sStorageView.vue',
    'views/k8s/K8sStacksView.vue',
    'views/k8s/K8sStackCreateView.vue',
    'views/k8s/K8sStackDetailView.vue',
    'components/agent/EnrollmentTokenModal.vue',
    'components/admin/monitor/MonitorChannels.vue',
    'components/admin/monitor/MonitorChannelModal.vue',
    'components/admin/monitor/MonitorSettings.vue'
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

test('Docker 与 K3s 新建编排共用 StackCreateForm，且进入 K3s 默认落地应用编排', () => {
  const dockerCreate = readFileSync(resolve(root, 'src/views/StackCreateView.vue'), 'utf8')
  const k8sCreate = readFileSync(resolve(root, 'src/views/k8s/K8sStackCreateView.vue'), 'utf8')
  const agentList = readFileSync(resolve(root, 'src/views/AgentListView.vue'), 'utf8')
  const healthCard = readFileSync(resolve(root, 'src/components/overview/ServerHealthCard.vue'), 'utf8')

  assert.match(dockerCreate, /StackCreateForm/)
  assert.match(k8sCreate, /StackCreateForm/)
  assert.match(agentList, /agent\.runtime === 'kubernetes' \? 'agent-k8s-stacks' : 'agent-stacks'/)
  assert.match(healthCard, /runtime === 'kubernetes' \? 'agent-k8s-stacks' : 'agent-stacks'/)
})
