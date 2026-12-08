<script setup lang="ts">
/**
 * 容器编排列表页 /agents/:id/stacks
 *
 * 功能：列出编排（名称/状态/服务数/最后更新/drift 告警），可进入详情、可新建。
 *
 * ## 三件必须显式告知用户的事
 *
 * 1. **drift（配置漂移）**：Hub 记录的 compose.yml 哈希与 Agent 本机文件哈希不一致，
 *    也就是「有人绕过 Hub 直接改了服务器上的文件」。
 *    不提示的话用户会以为 Hub 里看到的就是线上真实配置，
 *    后续在 Hub 里编辑保存还会覆盖掉别人手改的内容——最危险的静默失败。
 *
 * 2. **orphans（未纳管编排）**：Agent 本机存在、但 Hub 数据库里没有的编排。
 *    它们无法通过本界面管理（界面数据来自 Hub），**不显示的话用户永远发现不了**。
 *
 * 3. **agent_online**：离线时接口仍返回 200、各条 status 为 'offline'。
 *    不能靠"请求是否失败"判断在线状态，否则会把「本地缓存的旧列表」
 *    误当成实时数据。
 */
import { computed, onMounted, ref, watch } from 'vue'
import { useRouter } from 'vue-router'
import { NAlert, NButton, NInput, NSpace, NTag, NTooltip } from 'naive-ui'
import EmptyState from '@/components/common/EmptyState.vue'
import PageHeader from '@/components/common/PageHeader.vue'
import StackUnifiedTable from '@/components/stack/StackUnifiedTable.vue'
import StackImportModal from '@/components/stack/StackImportModal.vue'
import StackBackupImportModal from '@/components/stack/StackBackupImportModal.vue'
const importShow = ref(false)
function openImport() { importShow.value = true }
const backupImportShow = ref(false)
function openBackupImport() { backupImportShow.value = true }
import { listStacks } from '@/api/stacks'
import { useCurrentAgent } from '@/composables/useCurrentAgent'
import { clampPage } from '@/composables/useLocalPager'
import { usePolling } from '@/composables/usePolling'
import type { ExternalStack, StackSummary } from '@/types/stack'
import type { StackBackupImportResponse } from '@/types/stackBackup'
import type { StackListRow } from '@/utils/stackListModel'
import { buildStackRows, computeStats, filterRows } from '@/utils/stackListModel'
import { CAP_COMPOSE_BACKUP_IMPORT, capabilityBlockReason } from '@/utils/agentCapabilities'
import { ApiError } from '@/types/api'

const router = useRouter()
const { agentId, agent, isOnline: storeOnline, displayName } = useCurrentAgent()
const backupImportBlockReason = computed(() =>
  capabilityBlockReason(agent.value, CAP_COMPOSE_BACKUP_IMPORT, '从备份包恢复')
)

const stacks = ref<StackSummary[]>([])
/** 未纳管项目的详情；离线无数据时为空 */
const externalStacks = ref<ExternalStack[]>([])
/** 后端告知的 Agent 在线状态（离线时接口仍返回 200） */
const agentOnlineFromApi = ref(true)
const loading = ref(false)
const errorText = ref('')
const loaded = ref(false)

/**
 * 拉取编排列表；失败保留旧数据只置错误文案，避免刷新失败把表格清空。
 *
 * @param silent 静默刷新：自动轮询用，不显示 loading（否则每 10 秒闪一次），
 *               且失败不写 errorText——自动刷新偶发失败不该打断用户当前操作。
 *
 * 注意 agent_online：后端在 Agent 离线时**仍然返回 200**，
 * 所以这里不能把「请求成功」等同于「服务器在线」。
 */
async function refresh(silent = false): Promise<void> {
  if (agentId.value === null) return
  if (!silent) loading.value = true
  if (!silent) errorText.value = ''
  try {
    const res = await listStacks(agentId.value)
    stacks.value = res.stacks
    externalStacks.value = Array.isArray(res.external_stacks) ? res.external_stacks : []
    agentOnlineFromApi.value = res.agent_online
    loaded.value = true
    if (silent) errorText.value = ''
  } catch (err) {
    if (silent) {
      // 交给 usePolling 计入连续失败并退避
      throw err
    }
    errorText.value = err instanceof ApiError ? err.message : '加载编排列表失败'
  } finally {
    if (!silent) loading.value = false
  }
}

/**
 * 最终在线状态：接口说了算，但接口还没回来时先用 store 的判断兜底。
 *
 * 为什么以接口为准：store 里的 Agent 状态来自列表接口，可能已经过期；
 * 编排接口返回的 agent_online 是这次请求时 Agent 的真实状态。
 */
const isOnline = computed<boolean>(() => (loaded.value ? agentOnlineFromApi.value : storeOnline.value))

/** 有漂移的编排数量：>0 时顶部给醒目汇总 */
const driftCount = computed(() => stacks.value.filter((s) => s.drift).length)

/**
 * 统一表的行数据：已纳管与外部项目按名称合并。
 *
 * 合并规则（同名以已纳管为准、不修改入参、运行中优先排序）都在
 * utils/stackListModel 里，那里有独立测试；页面只消费结果。
 */
const rows = computed<StackListRow[]>(() =>
  buildStackRows(stacks.value, externalStacks.value)
)

/** 统一后的统计：顶部副标题用 */
const stats = computed(() => computeStats(rows.value))

/**
 * 搜索关键词。
 *
 * 匹配规则在 utils/stackListModel.filterRows 里（名称 + 服务名，只做子串包含），
 * 那里有独立测试。这里只负责持有输入值，不重复实现一遍匹配逻辑——
 * 两处实现迟早会不一致。
 */
const keyword = ref('')

/**
 * 过滤后的行：搜索为空时就是全量。
 *
 * 统计口径（stats / driftCount / subtitle）**始终基于未过滤的全量**：
 * 搜索只影响"这一次看到哪几行"，不该把"共 12 个编排"改成"共 2 个"，
 * 否则用户会以为自己少了十个编排。命中数单独在副标题里补一句。
 */
const filteredRows = computed<StackListRow[]>(() => filterRows(rows.value, keyword.value))

/** 是否处于搜索态（用于区分"没有编排"和"没有匹配"两种空状态） */
const searching = computed(() => keyword.value.trim() !== '')

/**
 * 分页：每页 20 个编排，状态放在 StackUnifiedTable 内部（受控页码）。
 *
 * 为什么页码放在页面而不是表格组件里：切换服务器、删除编排后要能把页码夹回合法范围，
 * 而「切换服务器」只有页面知道（agentId）。统计口径（stats）始终是全量，
 * 分页只决定渲染哪一页——与容器/镜像/网络/存储卷保持同一条规则。
 */
const page = ref(1)

watch(
  () => filteredRows.value.length,
  (count) => {
    page.value = clampPage(page.value, count)
  }
)

/**
 * 关键词一变就回到第一页。
 *
 * 不重置的话：用户在第 3 页搜索只命中 2 个，clampPage 会把它夹到第 1 页——
 * 看起来正确，但当命中数刚好还有 3 页时，用户会停在"搜索结果第 3 页"，
 * 前面两页的命中被自己错过了。
 */
watch(keyword, () => {
  page.value = 1
})

/** 换服务器＝换一批编排，沿用旧页码没有意义 */
watch(agentId, () => {
  page.value = 1
})

const subtitle = computed(() => {
  if (!loaded.value) return '正在加载编排…'
  const driftText = driftCount.value > 0 ? `，${driftCount.value} 个存在配置漂移` : ''
  // 未登记单独说明：它们不在 Arkade 的管理范围内，混进总数会误导
  const unregText = stats.value.unregistered > 0 ? `，${stats.value.unregistered} 个未登记` : ''
  const unsyncText = stats.value.unsynced > 0 ? `，${stats.value.unsynced} 个未同步` : ''
  // 搜索时补一句命中数：总数仍报全量，避免用户以为编排丢了
  const query = keyword.value.trim()
  const matchText = query !== '' ? `；匹配「${query}」的 ${filteredRows.value.length} 个` : ''
  return `${displayName.value} · ${stats.value.total} 个编排（运行中 ${stats.value.running} 个）${unregText}${unsyncText}${driftText}${matchText}`
})

/** 进入详情：所有行都走同一个详情页（统一的编排入口） */
function goDetail(name: string): void {
  if (agentId.value === null) return
  void router.push({
    name: 'agent-stack-detail',
    params: { id: agentId.value, name }
  })
}

/** 去新建页 */
function goCreate(): void {
  if (agentId.value === null) return
  void router.push({ name: 'agent-stack-create', params: { id: agentId.value } })
}

/** 从备份包恢复完成：刷新列表并直接进入恢复好的编排详情页，方便核对并启动容器 */
function handleBackupRestored(res: StackBackupImportResponse): void {
  void refresh()
  if (res.name) {
    goDetail(res.name)
  }
}

/**
 * 最后一列展示同步信息。
 *
 * 用 updated_at（Hub 里的更新时间）为主，synced_at（最后一次成功下发到服务器）
 * 放在 tooltip 里。两者差异大往往意味着「改了但没同步成功」，值得让用户能查到。
 */

/**
 * 状态自动刷新：每 10 秒静默拉一次编排列表。
 *
 * 比容器列表的 5 秒慢一倍，因为编排状态变化本就低频
 * （启停整个编排是重操作，用户不会每秒都在做），没必要那么勤。
 *
 * 即使服务器离线也照样轮询：编排接口在离线时仍返回 200 且带 agent_online=false，
 * 这个字段本身就是要被刷新的——用户可能正等着「服务器恢复在线」的信号。
 */
usePolling(() => refresh(true), {
  name: 'stack-list',
  interval: 10000,
  // 首屏由 onMounted 的 refresh() 负责
  immediate: false
})

onMounted(() => {
  void refresh()
})
</script>

<template>
  <div class="stack-page">
    <page-header title="容器编排" :subtitle="subtitle">
      <template #actions>
        <n-button size="small" :disabled="!isOnline" :loading="loading" @click="refresh()">
          刷新
        </n-button>
        <!--
          新建编排一律显示：写权限是「用户组 × 该 Agent」授予的 manage，
          前端查不到自己在单台服务器上的档位，不能按角色猜。
          没有权限时后端会 403，提示由页面统一处理。
        -->
        <n-tooltip :disabled="!backupImportBlockReason">
          <template #trigger>
            <n-button size="small" :disabled="!isOnline || backupImportBlockReason !== null" @click="openBackupImport">
              从备份包恢复
            </n-button>
          </template>
          {{ backupImportBlockReason }}
        </n-tooltip>
        <n-button size="small" @click="openImport">从配置导入</n-button>
        <n-button size="small" type="primary" @click="goCreate">新建编排</n-button>
      </template>
    </page-header>

    <!--
      离线提示：后端在 Agent 离线时仍返回 200，这里必须明确告知，
      否则用户看到的是本地缓存的旧列表，会误以为是实时状态。
    -->
    <div v-if="loaded && !isOnline" class="stack-page__alert">
      <n-alert type="warning" :bordered="false" title="服务器离线">
        以下编排信息来自 Hub 数据库，可能不是服务器上的实时状态。服务器恢复在线后请刷新。
      </n-alert>
    </div>

    <!-- 漂移汇总：有漂移时始终在顶部亮出来，不指望用户自己逐行看 -->
    <div v-if="driftCount > 0" class="stack-page__alert">
      <n-alert type="warning" :bordered="false" title="检测到配置漂移">
        有 {{ driftCount }} 个编排的 compose.yml 与 Hub 记录不一致，通常是因为有人直接在服务器上修改了文件。
        在 Hub 上编辑保存会覆盖那些改动，请先确认线上真实配置。
      </n-alert>
    </div>

    <!--
      搜索工具栏。
      常驻而不是收进"高级筛选"里：编排数量会随使用增长，找某一个项目是高频动作；
      与容器列表页的搜索框保持一致（同样尺寸、同样位置），用户不用重新学。
    -->
    <div class="stack-page__toolbar">
      <n-input
        v-model:value="keyword"
        class="stack-page__search"
        size="small"
        clearable
        placeholder="搜索编排名称 / 服务名"
      />
    </div>

    <!--
      统一编排表：已纳管与服务器原目录里的项目合成一张，按名称对齐。
      以前拆成上下两张表，用户要在两个地方找同一个项目；
      同名项目还会重复出现。合并规则见 utils/stackListModel。
    -->
    <div class="table-card arkade-table-scroll">
      <stack-unified-table
        v-if="filteredRows.length > 0 || loading"
        v-model:page="page"
        :rows="filteredRows"
        :loading="loading"
        @open="goDetail"
      />
      <!--
        两种"空"必须分开说：
        - 有编排但没搜到 → 是搜索条件的问题，给清空按钮；
        - 本来就没有编排 → 是这台服务器的问题，给新建入口。
        混成一句"没有数据"会让用户在明明有十几个编排时以为数据丢了。
      -->
      <empty-state
        v-else-if="loaded && searching"
        :description="`没有匹配「${keyword.trim()}」的编排`"
      >
        <template #extra>
          <n-button size="small" @click="keyword = ''">清空搜索</n-button>
        </template>
      </empty-state>
      <empty-state v-else-if="loaded" description="这台服务器上还没有容器编排。新建一个编排，或直接上传备份包一键恢复。">
        <template #extra>
          <n-space size="small">
            <n-button size="small" :disabled="!isOnline || backupImportBlockReason !== null" @click="openBackupImport">
              从备份包恢复
            </n-button>
            <n-button size="small" type="primary" @click="goCreate">新建编排</n-button>
          </n-space>
        </template>
      </empty-state>
      <div v-else class="table-skeleton">
        <n-tag :bordered="false" size="small">正在加载编排列表…</n-tag>
      </div>
    </div>
  </div>
  <stack-import-modal v-if="agentId" v-model:show="importShow" :agent-id="agentId" project-name="" @imported="refresh()" />
  <stack-backup-import-modal
    v-if="agentId"
    v-model:show="backupImportShow"
    :agent-id="agentId"
    @restored="handleBackupRestored"
  />
</template>

<style scoped>
.stack-page__alert {
  margin-bottom: 16px;
}

/* 工具栏：搜索固定宽度靠左，与容器列表页保持同一档尺寸 */
.stack-page__toolbar {
  display: flex;
  align-items: center;
  flex-wrap: wrap;
  gap: 10px;
  margin-bottom: 12px;
}

.stack-page__search {
  width: 260px;
  flex-shrink: 0;
}

/* 错误提示 + 重试按钮并排 */
.stack-page__alert--row {
  display: flex;
  align-items: center;
  gap: 8px;
}

.stack-page__alert--row :deep(.n-alert) {
  flex: 1;
}

/* 未纳管项目区块：视觉上与已纳管表格区分开，但不用告警色（不是错误） */
.stack-page__unmanaged {
  background: var(--arkade-surface-bg-subtle);
  border: 1px solid var(--arkade-border-color);
  border-radius: 8px;
  padding: 14px 16px;
  margin-bottom: 20px;
  min-width: 0;
}

.stack-page__unmanaged-head {
  display: flex;
  align-items: center;
  gap: 8px;
  margin-bottom: 6px;
}

.stack-page__unmanaged-title {
  font-size: 14px;
  font-weight: 600;
  color: var(--arkade-text-primary);
}

.stack-page__unmanaged-desc {
  margin: 0 0 12px;
  font-size: 12px;
  line-height: 1.7;
  color: var(--arkade-text-tertiary);
}

/* 行内代码样式：项目名/命令用等宽字体，便于和技术术语区分 */
.stack-page__unmanaged-desc code {
  padding: 1px 4px;
  font-family: var(--arkade-mono-font);
  font-size: 11px;
  background: var(--arkade-border-color);
  border-radius: 3px;
}

/* 已纳管区块标题：与未纳管表并列时出现，明确「这些才是能操作的」 */
.stack-page__section {
  display: flex;
  align-items: center;
  gap: 8px;
  margin-bottom: 8px;
  font-size: 14px;
  font-weight: 600;
  color: var(--arkade-text-primary);
}

/* 未纳管编排的名字标签：换行排列，长名字不会撑破卡片 */
.stack-page__orphans {
  display: flex;
  flex-wrap: wrap;
  gap: 6px;
}

.stack-page__orphan-tag {
  font-family: var(--arkade-mono-font);
}

.table-card {
  background: var(--arkade-surface-bg);
  border-radius: 8px;
  padding: 4px;
}

.table-skeleton {
  padding: 32px;
  text-align: center;
}
</style>
