/**
 * 容器所属编排展示契约测试
 *
 * 纯 Node，无框架。跑法：node tests/container-stack-column.contract.test.mjs
 *
 * 守住容器管理列表与容器详情中「所属编排」展示的 5 条约定：
 * 1. 容器列表展示「所属编排」列（默认开启、可在显示列中切换，scroll-x 同步计入）；
 * 2. 编排启动的容器（stack_id 非空）显示编排名称并可跳转 agent-stack-detail，
 *    手工启动的独立容器显示「—」；
 * 3. 搜索框同时支持按编排名称筛选；
 * 4. 容器详情类型与 API 归一化保留 stack_id，详情概览仅在非空时展示可点击的所属编排；
 * 5. 不恢复已废弃的 origin/「来源」列。
 */
import { readFileSync } from 'node:fs'
import { fileURLToPath } from 'node:url'
import { dirname, join } from 'node:path'

const here = dirname(fileURLToPath(import.meta.url))

let passed = 0
const failures = []

function check(name, ok, detail) {
  if (ok) {
    passed += 1
  } else {
    failures.push(detail === undefined ? name : `${name} —— ${detail}`)
  }
}

const read = (...parts) => readFileSync(join(here, '..', ...parts), 'utf8')

const listSrc = read('src', 'views', 'ContainerListView.vue')
const factsSrc = read('src', 'components', 'container', 'ContainerDetailFacts.vue')
const typesSrc = read('src', 'types', 'container.ts')
const apiSrc = read('src', 'api', 'containers.ts')

check('列表: 有「所属编排」列定义', /title: '所属编排'/.test(listSrc) && /key: 'stack_id'/.test(listSrc))
check('列表: 所属编排列默认显示且可切换', /const showStack = ref\(true\)/.test(listSrc) && /v-model:checked="showStack"/.test(listSrc))
check('列表: scroll-x 计入所属编排列宽', /showStack\s*\?\s*130\s*:\s*0/.test(listSrc))
check(
  '列表: 编排启动容器渲染可点击跳转编排详情的链接',
  /RouterLink/.test(listSrc) && /name: 'agent-stack-detail'/.test(listSrc) && /params:\s*\{\s*id:\s*agentId\.value,\s*name:\s*stackName\s*\}/.test(listSrc)
)
check('列表: 无所属编排的独立容器显示「—」', /if \(stackName === ''\) return h\('span', \{ class: 'arkade-cell-muted' \}, '—'\)/.test(listSrc))
check('列表: 搜索匹配 stack_id 且提示包含编排', /c\.stack_id/.test(listSrc) && /搜索名称 \/ 镜像 \/ ID \/ 编排/.test(listSrc))
check('列表: 不恢复已废弃的来源列', !/title: '来源'/.test(listSrc) && !/key: 'origin'/.test(listSrc))

check('详情类型: ContainerDetail 包含 stack_id', /export interface ContainerDetail[\s\S]*?stack_id:\s*string/.test(typesSrc))
check('详情 API: getContainer 归一化 stack_id', /stack_id:\s*typeof raw\.stack_id === 'string'/.test(apiSrc))
check(
  '详情概览: 仅在 stack_id 非空时展示所属编排并可跳转',
  /v-if="detail\.stack_id !== ''"/.test(factsSrc) &&
    /<dt>所属编排<\/dt>/.test(factsSrc) &&
    /name: 'agent-stack-detail'/.test(factsSrc)
)

if (failures.length > 0) {
  console.error(`\n✗ 容器所属编排契约测试：${passed} 通过，${failures.length} 失败\n`)
  for (const f of failures) console.error(`  ✗ ${f}`)
  process.exit(1)
}
console.log(`\n✓ 容器所属编排契约测试：${passed} 通过，0 失败`)
