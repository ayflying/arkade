<script setup lang="ts">
/**
 * Kubernetes / K3s 应用编排详情页（操作方式与 Docker 侧 StackDetailView + ManagedStackConfigPanel 对齐）：
 * 顶部状态与版本号 → 关联 Pod / 配置（YAML + 折叠打码 .env + 版本状态栏 + 历史版本抽屉）/ 关联资源。
 */
import { computed, h, onUnmounted, ref, watch } from 'vue'
import { useRouter } from 'vue-router'
import {
  NAlert,
  NButton,
  NDataTable,
  NInput,
  NSpace,
  NTabPane,
  NTabs,
  NTag,
  type DataTableColumns
} from 'naive-ui'
import CodeEditor from '@/components/common/CodeEditor.vue'
import PageHeader from '@/components/common/PageHeader.vue'
import StackEnvEditor from '@/components/stack/StackEnvEditor.vue'
import K8sPodLogDrawer from '@/components/k8s/K8sPodLogDrawer.vue'
import K8sPodTerminalDrawer from '@/components/k8s/K8sPodTerminalDrawer.vue'
import K8sStackRevisionsDrawer from '@/components/k8s/K8sStackRevisionsDrawer.vue'
import { applyK8sStack, deleteK8sStack, getK8sStack, updateK8sStack } from '@/api/k8s'
import type { K8sAppliedResource, K8sPodSummary, K8sStackView } from '@/types/k8s'
import { confirmAction } from '@/utils/confirm'
import { toastError, toastSuccess } from '@/utils/feedback'

interface Props {
  id: string
  name: string
}
const props = defineProps<Props>()
const router = useRouter()

const loading = ref(false)
const saving = ref(false)
const errorText = ref('')
const stack = ref<K8sStackView | null>(null)
const resources = ref<K8sAppliedResource[]>([])
const pods = ref<K8sPodSummary[]>([])

const editNamespace = ref('default')
const editContent = ref('')
const editEnvContent = ref('')
const editNote = ref('')

const revisionsShow = ref(false)
const logShow = ref(false)
const logPod = ref<K8sPodSummary | null>(null)
const termShow = ref(false)
const termPod = ref<K8sPodSummary | null>(null)

const dirty = computed(() => {
  if (!stack.value) return false
  return (
    editNamespace.value.trim() !== (stack.value.namespace || 'default') ||
    editContent.value !== (stack.value.content ?? '') ||
    editEnvContent.value !== (stack.value.env_content ?? '')
  )
})

const lineCount = computed(() => editContent.value.split('\n').length)

function statusMeta(st?: string): { label: string; type: 'success' | 'error' | 'default' } {
  if (st === 'applied') return { label: '已部署', type: 'success' }
  if (st === 'failed') return { label: '部署失败', type: 'error' }
  return { label: '草稿', type: 'default' }
}

async function load(): Promise<void> {
  if (!props.id || !props.name) return
  loading.value = true
  errorText.value = ''
  try {
    const detail = await getK8sStack(props.id, props.name)
    stack.value = detail.stack
    resources.value = detail.resources ?? []
    pods.value = detail.pods ?? []
    editNamespace.value = detail.stack.namespace || 'default'
    editContent.value = detail.stack.content ?? ''
    editEnvContent.value = detail.stack.env_content ?? ''
  } catch (err) {
    errorText.value = err instanceof Error ? err.message : '加载编排详情失败'
  } finally {
    loading.value = false
  }
}

watch([() => props.id, () => props.name], () => { void load() }, { immediate: true })

onUnmounted(() => {
  editEnvContent.value = ''
  editContent.value = ''
})

async function handleSave(applyNow: boolean): Promise<void> {
  if (!stack.value) return
  saving.value = true
  try {
    const res = await updateK8sStack(props.id, props.name, {
      namespace: editNamespace.value.trim() || 'default',
      content: editContent.value,
      env_content: editEnvContent.value,
      version: stack.value.version,
      apply: applyNow,
      note: editNote.value.trim()
    })
    editNote.value = ''
    toastSuccess(
      applyNow
        ? `已保存 v${res.stack.version} 并部署 ${res.applied?.length ?? 0} 个资源`
        : `已保存 v${res.stack.version}`
    )
    await load()
  } catch (err) {
    toastError(err instanceof Error ? err.message : '保存失败')
  } finally {
    saving.value = false
  }
}

async function handleApplyOnly(): Promise<void> {
  saving.value = true
  try {
    const res = await applyK8sStack(props.id, props.name)
    toastSuccess(`已部署 ${res.applied?.length ?? 0} 个资源对象`)
    await load()
  } catch (err) {
    toastError(err instanceof Error ? err.message : '部署失败')
  } finally {
    saving.value = false
  }
}

async function handleUninstall(): Promise<void> {
  const ok = await confirmAction({
    title: `卸载并删除「${props.name}」？`,
    content: '将删除集群中所有关联资源并移除 Arkade 托管记录。',
    positiveText: '确认卸载',
    danger: true
  })
  if (!ok) return
  try {
    await deleteK8sStack(props.id, props.name, true)
    toastSuccess(`已卸载并删除「${props.name}」`)
    void router.push({ name: 'agent-k8s-stacks', params: { id: props.id } })
  } catch (err) {
    toastError(err instanceof Error ? err.message : '卸载失败')
  }
}

const podColumns: DataTableColumns<K8sPodSummary> = [
  { title: 'Pod', key: 'name', minWidth: 200 },
  { title: '命名空间', key: 'namespace', width: 130 },
  {
    title: '状态',
    key: 'status',
    width: 130,
    render: (row) =>
      h(
        NTag,
        { size: 'small', type: row.status === 'Running' ? 'success' : 'warning', bordered: false },
        () => row.status
      )
  },
  { title: '节点', key: 'node_name', width: 140, render: (row) => row.node_name || '—' },
  { title: '重启', key: 'restarts', width: 70 },
  {
    title: '操作',
    key: 'actions',
    width: 150,
    render: (row) =>
      h(NSpace, { size: 6 }, () => [
        h(
          NButton,
          { size: 'tiny', secondary: true, onClick: () => { logPod.value = row; logShow.value = true } },
          () => '日志'
        ),
        h(
          NButton,
          {
            size: 'tiny',
            secondary: true,
            disabled: row.phase !== 'Running',
            onClick: () => { termPod.value = row; termShow.value = true }
          },
          () => '终端'
        )
      ])
  }
]

const resColumns: DataTableColumns<K8sAppliedResource> = [
  { title: '类型', key: 'kind', width: 150, render: (row) => h(NTag, { size: 'small', bordered: false }, () => row.kind) },
  { title: 'API 版本', key: 'api_version', width: 170 },
  { title: '命名空间', key: 'namespace', width: 140, render: (row) => row.namespace || '（集群级）' },
  { title: '名称', key: 'name', minWidth: 200 }
]
</script>

<template>
  <div class="k8s-page">
    <page-header :title="name" :subtitle="stack ? `版本 v${stack.version} · 默认命名空间 ${stack.namespace}` : 'K8s 编排详情'">
      <template #actions>
        <n-tag v-if="stack" size="small" :type="statusMeta(stack.last_status).type" :bordered="false">
          {{ statusMeta(stack.last_status).label }}
        </n-tag>
        <n-tag v-if="stack" size="small" :bordered="false">v{{ stack.version }}</n-tag>
        <n-button size="small" @click="router.push({ name: 'agent-k8s-stacks', params: { id } })">返回列表</n-button>
        <n-button size="small" :loading="loading" @click="load">刷新</n-button>
        <n-button size="small" type="primary" :loading="saving" @click="handleApplyOnly">更新部署</n-button>
        <n-button size="small" type="error" secondary @click="handleUninstall">卸载删除</n-button>
      </template>
    </page-header>

    <n-alert v-if="errorText" type="error" :bordered="false" style="margin-bottom: 12px">{{ errorText }}</n-alert>
    <n-alert v-if="stack?.last_status === 'failed' && stack.last_error" type="error" :bordered="false" style="margin-bottom: 12px">
      上次部署失败：{{ stack.last_error }}
    </n-alert>

    <n-tabs type="line" default-value="config">
      <n-tab-pane name="pods" :tab="`关联 Pod (${pods.length})`">
        <n-data-table :columns="podColumns" :data="pods" :bordered="false" :scroll-x="820" />
      </n-tab-pane>

      <n-tab-pane name="config" tab="配置">
        <div class="config-panel">
          <div class="config-panel__topbar">
            <div class="config-panel__meta">
              {{ saving ? '正在保存…' : dirty ? '有未保存的修改' : '内容与 Hub 一致' }}
              <template v-if="stack"> · 版本 v{{ stack.version }}</template>
            </div>
            <div class="config-panel__tools">
              <n-button size="tiny" @click="revisionsShow = true">历史版本</n-button>
            </div>
          </div>

          <div class="config-panel__controls">
            <n-input v-model:value="editNamespace" size="small" placeholder="默认命名空间" style="width: 180px" :disabled="saving" />
            <n-input v-model:value="editNote" size="small" placeholder="本次修改备注（可选）" style="width: 240px" :disabled="saving" />
            <n-button size="small" :loading="saving" :disabled="!dirty" @click="handleSave(false)">仅保存</n-button>
            <n-button size="small" type="primary" :loading="saving" @click="handleSave(true)">保存并部署</n-button>
          </div>

          <div class="editor">
            <div class="editor__bar">
              <span>manifest.yaml（支持 ${VAR} / ${VAR:-默认值} 引用下方 .env 变量）</span>
              <span>{{ lineCount }} 行</span>
            </div>
            <code-editor
              v-model="editContent"
              :project-key="`${id}/${name}`"
              :disabled="saving"
              aria-label="Kubernetes YAML 编排"
              :min-height="380"
              :max-height="560"
            />
          </div>

          <div class="config-panel__env">
            <stack-env-editor v-model="editEnvContent" :disabled="saving" />
          </div>
        </div>
      </n-tab-pane>

      <n-tab-pane name="resources" :tab="`关联资源 (${resources.length})`">
        <n-data-table :columns="resColumns" :data="resources" :bordered="false" :scroll-x="720" />
      </n-tab-pane>
    </n-tabs>

    <k8s-stack-revisions-drawer
      v-model:show="revisionsShow"
      :agent-id="id"
      :stack-name="name"
      :current-version="stack?.version ?? 0"
      :active-version="stack?.active_revision ?? stack?.version ?? 0"
      @rolled-back="load"
    />
    <k8s-pod-log-drawer v-model:show="logShow" :agent-id="id" :pod="logPod" />
    <k8s-pod-terminal-drawer v-model:show="termShow" :agent-id="id" :pod="termPod" />
  </div>
</template>

<style scoped>
.config-panel {
  display: flex;
  flex-direction: column;
  gap: 12px;
}
.config-panel__topbar {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 12px;
  padding: 8px 12px;
  border-radius: 8px;
  background: var(--bg-subtle);
  border: 1px solid var(--border-subtle);
}
.config-panel__meta {
  font-size: 13px;
  color: var(--text-secondary);
}
.config-panel__tools,
.config-panel__controls {
  display: flex;
  align-items: center;
  gap: 8px;
  flex-wrap: wrap;
}
.editor {
  border: 1px solid var(--border-subtle);
  border-radius: 8px;
  overflow: hidden;
}
.editor__bar {
  display: flex;
  align-items: center;
  justify-content: space-between;
  padding: 6px 12px;
  font-size: 12px;
  color: var(--text-muted);
  background: var(--bg-subtle);
  border-bottom: 1px solid var(--border-subtle);
}
.config-panel__env {
  width: 100%;
}
</style>
