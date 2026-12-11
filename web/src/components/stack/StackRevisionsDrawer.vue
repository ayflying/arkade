<script setup lang="ts">
/**
 * 编排配置历史版本与一键回滚抽屉。
 *
 * 展示 Hub 保留的最近 20 个配置版本，选中任意历史版本即可查看「当前版本 → 该历史版本」的行级 Diff，
 * 并可一键回滚（直接将当前标记切回目标历史版本，不重复创建新版本；可选择同时下发部署或仅回滚 Hub 记录）。
 */
import { ref, watch } from 'vue'
import {
  NAlert,
  NButton,
  NCheckbox,
  NDrawer,
  NDrawerContent,
  NEmpty,
  NSpin,
  NTag
} from 'naive-ui'
import StackDiffViewer from './StackDiffViewer.vue'
import {
  getStackRevision,
  listStackRevisions,
  rollbackStackRevision
} from '@/api/stackRevisions'
import type { RevisionDetailResponse, RevisionSummary } from '@/types/stackRevision'
import { formatAbsoluteTime } from '@/utils/formatTime'
import { confirmAction } from '@/utils/confirm'
import { toastError, toastSuccess, toastWarning } from '@/utils/feedback'

const props = defineProps<{
  show: boolean
  agentId: string
  stackName: string
  online: boolean
}>()

const emit = defineEmits<{
  'update:show': [value: boolean]
  rolledBack: []
}>()

const loadingList = ref(false)
const loadingDetail = ref(false)
const rollingBack = ref(false)
const error = ref('')
const currentVersion = ref(0)
/** 当前生效的历史版本号（与乐观锁 currentVersion 分离：回滚到 v3 时它为 3） */
const activeVersion = ref(0)
const revisions = ref<RevisionSummary[]>([])
const selectedVersion = ref<number | null>(null)
const detail = ref<RevisionDetailResponse | null>(null)
const deployAfterRollback = ref(true)

const SOURCE_LABELS: Record<string, string> = {
  create: '创建',
  update: '保存',
  deploy: '保存并部署',
  auto_sync: '自动同步',
  drift_adopt: '漂移同步',
  rollback: '版本回滚',
  backup_restore: '备份恢复',
  snapshot: '基线快照'
}

async function loadList(preferredVersion?: number): Promise<void> {
  if (!props.show || !props.agentId || !props.stackName) return
  loadingList.value = true
  error.value = ''
  try {
    const res = await listStackRevisions(props.agentId, props.stackName)
    currentVersion.value = res.current_version
    activeVersion.value = res.active_version ?? res.current_version
    revisions.value = res.revisions
    if (res.revisions.length > 0) {
      const preferred =
        preferredVersion !== undefined
          ? res.revisions.find((r) => r.version === preferredVersion)
          : undefined
      const candidate =
        preferred ?? res.revisions.find((r) => !r.is_current) ?? res.revisions[0]
      await selectRevision(candidate.version)
    } else {
      selectedVersion.value = null
      detail.value = null
    }
  } catch (err) {
    error.value = err instanceof Error ? err.message : '加载配置历史失败'
  } finally {
    loadingList.value = false
  }
}

async function selectRevision(ver: number): Promise<void> {
  selectedVersion.value = ver
  loadingDetail.value = true
  try {
    detail.value = await getStackRevision(props.agentId, props.stackName, ver)
  } catch (err) {
    detail.value = null
    toastError(err instanceof Error ? err.message : '读取历史版本详情失败')
  } finally {
    loadingDetail.value = false
  }
}

async function handleRollback(): Promise<void> {
  if (!detail.value || detail.value.version === activeVersion.value) return
  const targetVer = detail.value.version
  const willDeploy = deployAfterRollback.value && props.online
  const ok = await confirmAction({
    title: `回滚到版本 v${targetVer}`,
    content: willDeploy
      ? `将把当前配置切回 v${targetVer} 的 compose.yml 与 .env（不新建重复版本），并立即下发执行 compose up（可能重建容器）。确定回滚吗？`
      : `将把当前配置切回 v${targetVer} 的 compose.yml 与 .env（不新建重复版本，仅保存到 Hub，不立即部署）。确定回滚吗？`,
    positiveText: '确认回滚',
    negativeText: '取消',
    danger: willDeploy
  })
  if (!ok) return

  rollingBack.value = true
  try {
    const res = await rollbackStackRevision(
      props.agentId,
      props.stackName,
      targetVer,
      currentVersion.value,
      willDeploy
    )
    if (res.deployed && !res.sync_ok && res.sync_hint) {
      toastWarning(res.sync_hint)
    } else if (res.deployed) {
      toastSuccess(`已回滚到 v${targetVer} 并同步部署到服务器`)
    } else {
      toastSuccess(`已将当前配置回滚到 v${targetVer}（仅保存到 Hub）`)
    }
    emit('rolledBack')
    await loadList(targetVer)
  } catch (err) {
    toastError(err instanceof Error ? err.message : '回滚版本失败')
  } finally {
    rollingBack.value = false
  }
}

watch(() => props.show, (visible) => {
  if (visible) void loadList()
})
</script>

<template>
  <n-drawer
    :show="show"
    width="min(860px, 94vw)"
    placement="right"
    @update:show="(v: boolean) => emit('update:show', v)"
  >
    <n-drawer-content :title="`配置历史版本 · ${stackName}`" closable>
      <div class="rev-drawer">
        <n-spin v-if="loadingList" size="small" />
        <n-alert v-else-if="error" type="error" :bordered="false">{{ error }}</n-alert>
        <n-empty v-else-if="revisions.length === 0" description="暂无配置历史版本。" />
        <div v-else class="rev-layout">
          <div class="rev-list">
            <button
              v-for="item in revisions"
              :key="item.version"
              type="button"
              class="rev-item"
              :class="{ 'rev-item--active': selectedVersion === item.version }"
              @click="selectRevision(item.version)"
            >
              <div class="rev-item__top">
                <span class="rev-item__ver">v{{ item.version }}</span>
                <n-tag v-if="item.is_current" size="tiny" type="success" :bordered="false">当前</n-tag>
                <n-tag size="tiny" :bordered="false">{{ SOURCE_LABELS[item.source] ?? item.source }}</n-tag>
              </div>
              <div class="rev-item__time">{{ formatAbsoluteTime(item.created_at) }}</div>
              <div v-if="item.note" class="rev-item__note">{{ item.note }}</div>
            </button>
          </div>

          <div class="rev-detail">
            <n-spin v-if="loadingDetail" size="small" />
            <template v-else-if="detail">
              <div class="rev-detail__bar">
                <div>
                  <strong>v{{ detail.version }}</strong>
                  <span class="rev-detail__muted"> · {{ formatAbsoluteTime(detail.created_at) }}</span>
                </div>
                <div v-if="detail.version !== activeVersion" class="rev-detail__rollback">
                  <n-checkbox v-model:checked="deployAfterRollback" :disabled="!online">
                    回滚后立即部署
                  </n-checkbox>
                  <n-button
                    size="small"
                    type="primary"
                    :loading="rollingBack"
                    @click="handleRollback"
                  >
                    回滚到此版本
                  </n-button>
                </div>
              </div>

              <stack-diff-viewer
                :compose-diff="detail.compose_diff_current"
                :env-diff="detail.env_diff_current"
                :old-label="`当前 v${activeVersion}`"
                :new-label="`目标 v${detail.version}`"
              />
            </template>
          </div>
        </div>
      </div>
    </n-drawer-content>
  </n-drawer>
</template>

<style scoped>
.rev-drawer { display: flex; flex-direction: column; gap: 12px; }
.rev-layout { display: grid; grid-template-columns: 220px 1fr; gap: 14px; align-items: start; }
.rev-list { display: flex; flex-direction: column; gap: 6px; max-height: 75vh; overflow: auto; }
.rev-item { text-align: left; padding: 8px 10px; border: 1px solid var(--arkade-border-color); border-radius: 6px; background: transparent; cursor: pointer; display: flex; flex-direction: column; gap: 4px; color: inherit; }
.rev-item--active { border-color: var(--arkade-primary-color, #18a058); background: rgba(24, 160, 88, 0.08); }
.rev-item__top { display: flex; align-items: center; gap: 6px; flex-wrap: wrap; }
.rev-item__ver { font-family: var(--arkade-font-mono); font-weight: 600; font-size: 13px; }
.rev-item__time { font-size: 11px; color: var(--arkade-text-tertiary); }
.rev-item__note { font-size: 12px; color: var(--arkade-text-secondary); word-break: break-word; }
.rev-detail { display: flex; flex-direction: column; gap: 12px; min-width: 0; }
.rev-detail__bar { display: flex; align-items: center; justify-content: space-between; gap: 10px; flex-wrap: wrap; }
.rev-detail__muted { font-size: 12px; color: var(--arkade-text-tertiary); }
.rev-detail__rollback { display: flex; align-items: center; gap: 10px; flex-wrap: wrap; }
@media (max-width: 767.98px) { .rev-layout { grid-template-columns: 1fr; } }
</style>
