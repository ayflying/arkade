<script setup lang="ts">
/**
 * K8s 应用编排历史版本与一键回滚抽屉（对标 Docker 的 StackRevisionsDrawer.vue）。
 *
 * 展示 Hub 保留的最近 20 个配置版本（含 YAML 与 .env 快照），支持选中查看快照并一键回滚。
 */
import { computed, ref, watch } from 'vue'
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
import CodeEditor from '@/components/common/CodeEditor.vue'
import { listK8sStackRevisions, rollbackK8sStack } from '@/api/k8s'
import type { K8sStackRevisionView } from '@/types/k8s'
import { formatAbsoluteTime } from '@/utils/formatTime'
import { confirmAction } from '@/utils/confirm'
import { toastError, toastSuccess } from '@/utils/feedback'

const props = defineProps<{
  show: boolean
  agentId: string
  stackName: string
  currentVersion: number
  activeVersion: number
}>()

const emit = defineEmits<{
  'update:show': [value: boolean]
  rolledBack: []
}>()

const loading = ref(false)
const rollingBack = ref(false)
const errorText = ref('')
const revisions = ref<K8sStackRevisionView[]>([])
const selectedVersion = ref<number | null>(null)
const applyAfterRollback = ref(true)
const revealEnv = ref(false)

const SOURCE_LABELS: Record<string, string> = {
  create: '创建',
  update: '保存',
  rollback: '版本回滚'
}

const selectedRevision = computed(
  () => revisions.value.find((r) => r.version === selectedVersion.value) ?? null
)

const envLineCount = computed(() => {
  const raw = selectedRevision.value?.env_content ?? ''
  if (!raw.trim()) return 0
  return raw.split('\n').filter((line) => line.trim() !== '' && !line.trim().startsWith('#')).length
})

const maskedEnv = computed(() => {
  const raw = selectedRevision.value?.env_content ?? ''
  if (!raw) return ''
  return raw
    .split('\n')
    .map((line) => {
      const t = line.trim()
      if (!t || t.startsWith('#')) return line
      const eq = line.indexOf('=')
      return eq > 0 ? `${line.slice(0, eq + 1)}******` : line
    })
    .join('\n')
})

async function load(): Promise<void> {
  if (!props.show || !props.agentId || !props.stackName) return
  loading.value = true
  errorText.value = ''
  revealEnv.value = false
  try {
    revisions.value = await listK8sStackRevisions(props.agentId, props.stackName)
    if (revisions.value.length > 0) {
      const candidate =
        revisions.value.find((r) => r.version !== props.currentVersion) ?? revisions.value[0]!
      selectedVersion.value = candidate.version
    } else {
      selectedVersion.value = null
    }
  } catch (err) {
    errorText.value = err instanceof Error ? err.message : '加载历史版本失败'
  } finally {
    loading.value = false
  }
}

watch(
  () => [props.show, props.agentId, props.stackName],
  ([visible]) => {
    if (visible) void load()
  }
)

watch(selectedVersion, () => {
  revealEnv.value = false
})

async function handleRollback(): Promise<void> {
  const rev = selectedRevision.value
  if (!rev || rollingBack.value) return
  const ok = await confirmAction({
    title: `回滚到历史版本 v${rev.version}？`,
    content: applyAfterRollback.value
      ? '将把该历史版本的 YAML 与 .env 写入新版本，并立即执行 Server-Side Apply 部署到集群。'
      : '仅将 Hub 中的当前编排内容与 .env 还原为该版本，暂不下发部署到集群。',
    positiveText: applyAfterRollback.value ? '确认回滚并部署' : '确认回滚配置'
  })
  if (!ok) return
  rollingBack.value = true
  try {
    const res = await rollbackK8sStack(props.agentId, props.stackName, {
      version: rev.version,
      apply: applyAfterRollback.value
    })
    toastSuccess(
      applyAfterRollback.value
        ? `已回滚至 v${rev.version}（现版本 v${res.stack.version}）并部署 ${res.applied?.length ?? 0} 个资源`
        : `已将 Hub 配置回滚至 v${rev.version}（现版本 v${res.stack.version}）`
    )
    emit('rolledBack')
    emit('update:show', false)
  } catch (err) {
    toastError(err instanceof Error ? err.message : '回滚失败')
  } finally {
    rollingBack.value = false
  }
}
</script>

<template>
  <n-drawer
    :show="show"
    width="min(920px, 94vw)"
    placement="right"
    @update:show="emit('update:show', $event)"
  >
    <n-drawer-content :title="`历史版本 · ${stackName}`" closable>
      <n-alert v-if="errorText" type="error" :bordered="false" style="margin-bottom: 12px">
        {{ errorText }}
      </n-alert>

      <n-spin :show="loading">
        <n-empty v-if="!loading && revisions.length === 0" description="暂无历史版本记录" />

        <div v-else class="rev-layout">
          <aside class="rev-list">
            <button
              v-for="rev in revisions"
              :key="rev.id"
              type="button"
              class="rev-item"
              :class="{ 'rev-item--active': rev.version === selectedVersion }"
              @click="selectedVersion = rev.version"
            >
              <div class="rev-item__head">
                <span class="rev-item__ver">v{{ rev.version }}</span>
                <n-tag
                  v-if="rev.version === currentVersion"
                  size="tiny"
                  type="success"
                  :bordered="false"
                >
                  当前
                </n-tag>
                <n-tag size="tiny" :bordered="false">
                  {{ SOURCE_LABELS[rev.source] ?? rev.source }}
                </n-tag>
              </div>
              <div class="rev-item__meta">
                <span>ns: {{ rev.namespace }}</span>
                <span>{{ formatAbsoluteTime(rev.created_at) }}</span>
              </div>
              <div v-if="rev.note" class="rev-item__note">{{ rev.note }}</div>
            </button>
          </aside>

          <section v-if="selectedRevision" class="rev-detail">
            <div class="rev-detail__head">
              <div>
                <strong>版本 v{{ selectedRevision.version }}</strong>
                <span class="rev-detail__sub">
                  默认命名空间：{{ selectedRevision.namespace }} ·
                  {{ formatAbsoluteTime(selectedRevision.created_at) }}
                </span>
              </div>
              <div class="rev-detail__actions">
                <n-checkbox v-model:checked="applyAfterRollback" :disabled="rollingBack">
                  回滚后立即部署
                </n-checkbox>
                <n-button
                  size="small"
                  type="warning"
                  :loading="rollingBack"
                  @click="handleRollback"
                >
                  回滚到此版本
                </n-button>
              </div>
            </div>

            <div class="rev-detail__block">
              <div class="rev-detail__label">manifest.yaml 快照</div>
              <code-editor
                :model-value="selectedRevision.content"
                readonly
                :min-height="280"
                :max-height="420"
                aria-label="历史版本 YAML 快照"
              />
            </div>

            <div class="rev-detail__block">
              <div class="rev-detail__label-row">
                <span class="rev-detail__label">
                  .env 快照（{{ envLineCount > 0 ? `${envLineCount} 项变量` : '未配置' }}）
                </span>
                <n-button
                  v-if="envLineCount > 0"
                  size="tiny"
                  quaternary
                  @click="revealEnv = !revealEnv"
                >
                  {{ revealEnv ? '隐藏明文' : '显示明文' }}
                </n-button>
              </div>
              <pre v-if="envLineCount > 0" class="rev-detail__env">{{ revealEnv ? selectedRevision.env_content : maskedEnv }}</pre>
            </div>
          </section>
        </div>
      </n-spin>
    </n-drawer-content>
  </n-drawer>
</template>

<style scoped>
.rev-layout {
  display: grid;
  grid-template-columns: 230px minmax(0, 1fr);
  gap: 16px;
}
.rev-list {
  display: flex;
  flex-direction: column;
  gap: 8px;
  max-height: 78vh;
  overflow-y: auto;
  padding-right: 4px;
}
.rev-item {
  text-align: left;
  padding: 10px 12px;
  border: 1px solid var(--border-subtle);
  border-radius: 8px;
  background: var(--bg-surface);
  cursor: pointer;
}
.rev-item--active {
  border-color: var(--n-primary-color, #2080f0);
  background: var(--bg-subtle);
}
.rev-item__head {
  display: flex;
  align-items: center;
  gap: 6px;
  margin-bottom: 4px;
}
.rev-item__ver {
  font-weight: 600;
}
.rev-item__meta {
  display: flex;
  flex-direction: column;
  gap: 2px;
  font-size: 12px;
  color: var(--text-muted);
}
.rev-item__note {
  margin-top: 4px;
  font-size: 12px;
  color: var(--text-secondary);
}
.rev-detail {
  display: flex;
  flex-direction: column;
  gap: 14px;
  min-width: 0;
}
.rev-detail__head {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 12px;
  flex-wrap: wrap;
}
.rev-detail__sub {
  margin-left: 8px;
  font-size: 12px;
  color: var(--text-muted);
}
.rev-detail__actions {
  display: flex;
  align-items: center;
  gap: 10px;
}
.rev-detail__block {
  display: flex;
  flex-direction: column;
  gap: 6px;
}
.rev-detail__label-row {
  display: flex;
  align-items: center;
  justify-content: space-between;
}
.rev-detail__label {
  font-size: 12px;
  font-weight: 600;
  color: var(--text-secondary);
}
.rev-detail__env {
  margin: 0;
  padding: 10px 12px;
  font-size: 12px;
  line-height: 1.5;
  border-radius: 6px;
  border: 1px solid var(--border-subtle);
  background: var(--bg-subtle);
  overflow-x: auto;
  max-height: 180px;
}
@media (max-width: 720px) {
  .rev-layout {
    grid-template-columns: 1fr;
  }
}
</style>
