<script setup lang="ts">
/**
 * Kubernetes / K3s YAML 应用编排详情页：
 * 编辑多文档 YAML → 保存 / 保存并部署 → 查看集群内关联资源与 Pod（支持直接看日志/进终端） → 历史版本一键回滚。
 */
import { h, ref, watch } from 'vue'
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
import RelativeTime from '@/components/common/RelativeTime.vue'
import K8sPodLogDrawer from '@/components/k8s/K8sPodLogDrawer.vue'
import K8sPodTerminalDrawer from '@/components/k8s/K8sPodTerminalDrawer.vue'
import {
  applyK8sStack,
  deleteK8sStack,
  getK8sStack,
  listK8sStackRevisions,
  rollbackK8sStack,
  updateK8sStack
} from '@/api/k8s'
import type {
  K8sAppliedResource,
  K8sPodSummary,
  K8sStackRevisionView,
  K8sStackView
} from '@/types/k8s'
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
const revisions = ref<K8sStackRevisionView[]>([])

const editNamespace = ref('default')
const editContent = ref('')
const editNote = ref('')

const logShow = ref(false)
const logPod = ref<K8sPodSummary | null>(null)
const termShow = ref(false)
const termPod = ref<K8sPodSummary | null>(null)

async function load(): Promise<void> {
  if (!props.id || !props.name) return
  loading.value = true
  errorText.value = ''
  try {
    const [detail, revs] = await Promise.all([
      getK8sStack(props.id, props.name),
      listK8sStackRevisions(props.id, props.name)
    ])
    stack.value = detail.stack
    resources.value = detail.resources ?? []
    pods.value = detail.pods ?? []
    revisions.value = revs
    editNamespace.value = detail.stack.namespace || 'default'
    editContent.value = detail.stack.content ?? ''
  } catch (err) {
    errorText.value = err instanceof Error ? err.message : '加载编排详情失败'
  } finally {
    loading.value = false
  }
}

watch([() => props.id, () => props.name], () => { void load() }, { immediate: true })

async function handleSave(applyNow: boolean): Promise<void> {
  if (!stack.value) return
  saving.value = true
  try {
    const res = await updateK8sStack(props.id, props.name, {
      namespace: editNamespace.value.trim() || 'default',
      content: editContent.value,
      version: stack.value.version,
      apply: applyNow,
      note: editNote.value.trim()
    })
    editNote.value = ''
    toastSuccess(applyNow ? `已保存 v${res.stack.version} 并部署 ${res.applied?.length ?? 0} 个资源` : `已保存 v${res.stack.version}`)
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

async function handleRollback(rev: K8sStackRevisionView): Promise<void> {
  const ok = await confirmAction({
    title: `回滚到历史版本 v${rev.version} 并重新部署？`,
    content: '将把该历史快照写入新版本并立即执行 Server-Side Apply。',
    positiveText: '确认回滚部署'
  })
  if (!ok) return
  saving.value = true
  try {
    await rollbackK8sStack(props.id, props.name, { version: rev.version, apply: true })
    toastSuccess(`已回滚至 v${rev.version} 并重新部署`)
    await load()
  } catch (err) {
    toastError(err instanceof Error ? err.message : '回滚失败')
  } finally {
    saving.value = false
  }
}

async function handleUninstall(): Promise<void> {
  const ok = await confirmAction({
    title: `卸载并删除「${props.name}」？`,
    content: '将删除集群中所有关联资源并移除 Arkade 托管记录。',
    positiveText: '确认卸载'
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
    render: (row) => h(NTag, { size: 'small', type: row.status === 'Running' ? 'success' : 'warning', bordered: false }, () => row.status)
  },
  { title: '节点', key: 'node_name', width: 140, render: (row) => row.node_name || '—' },
  { title: '重启', key: 'restarts', width: 70 },
  {
    title: '操作',
    key: 'actions',
    width: 150,
    render: (row) =>
      h(NSpace, { size: 6 }, () => [
        h(NButton, { size: 'tiny', secondary: true, onClick: () => { logPod.value = row; logShow.value = true } }, () => '日志'),
        h(
          NButton,
          { size: 'tiny', secondary: true, disabled: row.phase !== 'Running', onClick: () => { termPod.value = row; termShow.value = true } },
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

const revColumns: DataTableColumns<K8sStackRevisionView> = [
  { title: '版本', key: 'version', width: 90, render: (row) => `v${row.version}` },
  { title: '来源', key: 'source', width: 110, render: (row) => h(NTag, { size: 'small', bordered: false }, () => row.source) },
  { title: '默认命名空间', key: 'namespace', width: 140 },
  { title: '备注', key: 'note', minWidth: 200, render: (row) => row.note || '—' },
  { title: '时间', key: 'created_at', width: 130, render: (row) => h(RelativeTime, { seconds: row.created_at }) },
  {
    title: '操作',
    key: 'actions',
    width: 120,
    render: (row) => h(NButton, { size: 'tiny', type: 'warning', secondary: true, onClick: () => void handleRollback(row) }, () => '回滚并部署')
  }
]
</script>

<template>
  <div class="k8s-page">
    <page-header :title="name" :description="stack ? `版本 v${stack.version} · 默认命名空间 ${stack.namespace}` : 'K8s 编排详情'">
      <template #actions>
        <n-button size="small" @click="router.push({ name: 'agent-k8s-stacks', params: { id } })">返回列表</n-button>
        <n-button size="small" :loading="loading" @click="load">刷新</n-button>
        <n-button size="small" type="primary" :loading="saving" @click="handleApplyOnly">重新部署</n-button>
        <n-button size="small" type="error" secondary @click="handleUninstall">卸载删除</n-button>
      </template>
    </page-header>

    <n-alert v-if="errorText" type="error" :bordered="false" style="margin-bottom: 12px">{{ errorText }}</n-alert>
    <n-alert v-if="stack?.last_status === 'failed' && stack.last_error" type="error" :bordered="false" style="margin-bottom: 12px">
      上次部署失败：{{ stack.last_error }}
    </n-alert>

    <n-tabs type="line">
      <n-tab-pane name="yaml" tab="YAML 配置">
        <n-space align="center" style="margin-bottom: 10px" wrap>
          <n-input v-model:value="editNamespace" size="small" placeholder="默认命名空间" style="width: 180px" />
          <n-input v-model:value="editNote" size="small" placeholder="本次修改备注（可选）" style="width: 240px" />
          <n-button size="small" :loading="saving" @click="handleSave(false)">仅保存</n-button>
          <n-button size="small" type="primary" :loading="saving" @click="handleSave(true)">保存并部署</n-button>
        </n-space>
        <code-editor v-model="editContent" :project-key="`${id}/${name}`" aria-label="Kubernetes YAML 编排" :min-height="420" />
      </n-tab-pane>

      <n-tab-pane name="pods" :tab="`关联 Pod (${pods.length})`">
        <n-data-table :columns="podColumns" :data="pods" :bordered="false" :scroll-x="820" />
      </n-tab-pane>

      <n-tab-pane name="resources" :tab="`关联资源 (${resources.length})`">
        <n-data-table :columns="resColumns" :data="resources" :bordered="false" :scroll-x="720" />
      </n-tab-pane>

      <n-tab-pane name="revisions" :tab="`历史版本 (${revisions.length})`">
        <n-data-table :columns="revColumns" :data="revisions" :bordered="false" :scroll-x="780" />
      </n-tab-pane>
    </n-tabs>

    <k8s-pod-log-drawer v-model:show="logShow" :agent-id="id" :pod="logPod" />
    <k8s-pod-terminal-drawer v-model:show="termShow" :agent-id="id" :pod="termPod" />
  </div>
</template>
