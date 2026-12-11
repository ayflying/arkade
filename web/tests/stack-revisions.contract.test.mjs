import assert from 'node:assert/strict'
import { readFileSync } from 'node:fs'
import { registerHooks } from 'node:module'
import { fileURLToPath } from 'node:url'
import { dirname, resolve } from 'node:path'
import { parse, compileScript, compileTemplate } from 'vue/compiler-sfc'

const root = resolve(dirname(fileURLToPath(import.meta.url)), '..')

// 编译新增 Diff 视图、漂移对比弹窗、历史版本抽屉与已集成页面。
const components = [
  'components/stack/StackDiffViewer.vue',
  'components/stack/StackDriftDiffModal.vue',
  'components/stack/StackRevisionsDrawer.vue',
  'components/stack/ManagedStackConfigPanel.vue',
  'views/StackDetailView.vue'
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
  assert.ok(script.content.length > 0)
}

// 验证漂移对比、漂移解决与历史版本回滚 API 路径和载荷契约。
const calls = []
const reqStub = `data:text/javascript,${encodeURIComponent(`
export async function httpGet(url) { globalThis.__REV_CALL__('GET', url); return { name: 'demo', current_version: 5, active_version: 3, revisions: [] } }
export async function httpPost(url, body) { globalThis.__REV_CALL__('POST', url, body); return { name: 'demo', version: 6, new_version: 6, active_version: 3, sync_ok: true } }
`)}`
globalThis.__REV_CALL__ = (method, url, body) => { calls.push({ method, url, body }) }
const hook = registerHooks({
  resolve(specifier, context, next) {
    if (specifier === './request' && context.parentURL?.includes('/api/stackRevisions.ts')) {
      return { url: reqStub, shortCircuit: true }
    }
    return next(specifier, context)
  }
})
const api = await import('../src/api/stackRevisions.ts')
hook.deregister()

await api.getStackDriftDiff('ag/1', 'my stack')
assert.equal(calls[0].method, 'GET')
assert.equal(calls[0].url, '/agents/ag%2F1/stacks/my%20stack/drift-diff')

await api.resolveStackDrift('ag/1', 'my stack', 'adopt_live', 3)
assert.equal(calls[1].method, 'POST')
assert.equal(calls[1].url, '/agents/ag%2F1/stacks/my%20stack/drift-resolve')
assert.deepEqual(calls[1].body, { strategy: 'adopt_live', version: 3 })

const revList = await api.listStackRevisions('ag/1', 'my stack')
assert.equal(calls[2].url, '/agents/ag%2F1/stacks/my%20stack/revisions')
assert.equal(revList.current_version, 5)
assert.equal(revList.active_version, 3)

await api.getStackRevision('ag/1', 'my stack', 2)
assert.equal(calls[3].url, '/agents/ag%2F1/stacks/my%20stack/revisions/2')

await api.rollbackStackRevision('ag/1', 'my stack', 2, 5, true)
assert.equal(calls[4].method, 'POST')
assert.equal(calls[4].url, '/agents/ag%2F1/stacks/my%20stack/revisions/2/rollback')
assert.deepEqual(calls[4].body, { current_version: 5, deploy: true })

// 验证抽屉将「当前激活历史版本 activeVersion」与「乐观锁 currentVersion」分离：
// 回滚后在目标历史版本上显示「当前」，不新建重复版本；并识别自动同步来源。
const drawerSrc = readFileSync(resolve(root, 'src/components/stack/StackRevisionsDrawer.vue'), 'utf8')
assert.match(drawerSrc, /activeVersion\.value = res\.active_version \?\? res\.current_version/)
assert.match(drawerSrc, /v-if="detail\.version !== activeVersion"/)
assert.match(drawerSrc, /:old-label="`当前 v\$\{activeVersion\}`"/)
assert.match(drawerSrc, /await loadList\(targetVer\)/)
assert.match(drawerSrc, /auto_sync:\s*'自动同步'/)

// 验证服务器修改编排文件改为自动同步后，编排列表与详情页不再弹出漂移提醒横幅。
const stackListSrc = readFileSync(resolve(root, 'src/views/StackListView.vue'), 'utf8')
assert.doesNotMatch(stackListSrc, /检测到配置漂移/)
const stackDetailSrc = readFileSync(resolve(root, 'src/views/StackDetailView.vue'), 'utf8')
assert.doesNotMatch(stackDetailSrc, /title="配置漂移"/)
assert.match(stackDetailSrc, /:stack-version="managed\.version"/)

delete globalThis.__REV_CALL__
console.log('✓ Stack drift diff & revisions contract: 5 compiled SFCs and API routes/payloads passed')
