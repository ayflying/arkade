<script setup lang="ts">
/**
 * Kubernetes / K3s YAML 应用编排列表页（对标 Docker Compose 编排管理）。
 * 支持创建多文档 YAML 清单、直接 Server-Side Apply 部署、进入详情编辑与版本回滚。
 */
import { h, ref, watch } from 'vue'
import { useRouter } from 'vue-router'
import {
  NAlert,
  NButton,
  NDataTable,
  NInput,
  NModal,
  NSpace,
  NSwitch,
  NTag,
  type DataTableColumns
} from 'naive-ui'
import CodeEditor from '@/components/common/CodeEditor.vue'
import PageHeader from '@/components/common/PageHeader.vue'
import RelativeTime from '@/components/common/RelativeTime.vue'
import { applyK8sStack, createK8sStack, deleteK8sStack, listK8sStacks } from '@/api/k8s'
import type { K8sStackView } from '@/types/k8s'
import { confirmAction } from '@/utils/confirm'
import { toastError, toastSuccess } from '@/utils/feedback'

interface Props {
  id: string
}
const props = defineProps<Props>()
const router = useRouter()

const loading = ref(false)
const errorText = ref('')
const stacks = ref<K8sStackView[]>([])

const createShow = ref(false)
const formName = ref('')
const formNamespace = ref('default')
const formContent = ref(`apiVersion: apps/v1
kind: Deployment
metadata:
  name: demo-web
spec:
  replicas: 1
  selector:
    matchLabels:
      app: demo-web
  template:
    metadata:
      labels:
        app: demo-web
    spec:
      containers:
        - name: nginx
          image: nginx:alpine
          ports:
            - containerPort: 80
`)
const formApply = ref(true)
const formNote = ref('')
const creating = ref(false)

async function load(): Promise<void> {
  if (!props.id) return
  loading.value = true
  errorText.value = ''
  try {
    stacks.value = await listK8sStacks(props.id)
  } catch (err) {
    errorText.value = err instanceof Error ? err.message : '加载 K8s 编排列表失败'
  } finally {
    loading.value = false
  }
}

watch(() => props.id, () => { void load() }, { immediate: true })

function openDetail(row: K8sStackView): void {
  void router.push({ name: 'agent-k8s-stack-detail', params: { id: props.id, name: row.name } })
}

async function handleCreate(): Promise<void> {
  const name = formName.value.trim()
  if (!name || !formContent.value.trim()) {
    toastError('请填写编排名称与 YAML 内容')
    return
  }
  creating.value = true
  try {
    await createK8sStack(props.id, {
      name,
      namespace: formNamespace.value.trim() || 'default',
      content: formContent.value,
      apply: formApply.value,
      note: formNote.value.trim()
    })
    toastSuccess(formApply.value ? `编排「${name}」已创建并部署到集群` : `编排「${name}」已保存草稿`)
    createShow.value = false
    formName.value = ''
    formNote.value = ''
    await load()
  } catch (err) {
    toastError(err instanceof Error ? err.message : '创建编排失败')
  } finally {
    creating.value = false
  }
}

async function handleApply(row: K8sStackView): Promise<void> {
  try {
    const res = await applyK8sStack(props.id, row.name)
    toastSuccess(`已部署 ${res.applied?.length ?? 0} 个资源对象`)
    await load()
  } catch (err) {
    toastError(err instanceof Error ? err.message : '部署失败')
  }
}

async function handleDelete(row: K8sStackView, purge: boolean): Promise<void> {
  const ok = await confirmAction({
    title: purge ? `卸载并删除编排「${row.name}」？` : `仅移除编排记录「${row.name}」？`,
    content: purge
      ? '将同步删除集群内该编排对应的全部 Kubernetes 资源并移除托管记录。'
      : '仅删除 Arkade 中的配置与历史记录，保留集群内正在运行的资源。',
    positiveText: purge ? '确认卸载删除' : '确认移除记录'
  })
  if (!ok) return
  try {
    await deleteK8sStack(props.id, row.name, purge)
    toastSuccess(purge ? `已卸载并删除「${row.name}」` : `已移除托管记录「${row.name}」`)
    await load()
  } catch (err) {
    toastError(err instanceof Error ? err.message : '删除失败')
  }
}

function statusMeta(st: string): { label: string; type: 'success' | 'error' | 'default' } {
  if (st === 'applied') return { label: '已部署', type: 'success' }
  if (st === 'failed') return { label: '部署失败', type: 'error' }
  return { label: '草稿', type: 'default' }
}

const columns: DataTableColumns<K8sStackView> = [
  {
    title: '编排名称',
    key: 'name',
    minWidth: 180,
    render: (row) => h('a', { style: 'cursor:pointer;font-weight:500', onClick: () => openDetail(row) }, row.name)
  },
  { title: '默认命名空间', key: 'namespace', width: 140 },
  {
    title: '发布状态',
    key: 'last_status',
    width: 110,
    render: (row) => {
      const m = statusMeta(row.last_status)
      return h(NTag, { size: 'small', type: m.type, bordered: false }, () => m.label)
    }
  },
  { title: '版本', key: 'version', width: 80, render: (row) => `v${row.version}` },
  {
    title: '最近部署',
    key: 'applied_at',
    width: 120,
    render: (row) => (row.applied_at ? h(RelativeTime, { seconds: row.applied_at }) : '—')
  },
  {
    title: '最近修改',
    key: 'updated_at',
    width: 120,
    render: (row) => h(RelativeTime, { seconds: row.updated_at })
  },
  {
    title: '操作',
    key: 'actions',
    width: 260,
    render: (row) =>
      h(NSpace, { size: 6 }, () => [
        h(NButton, { size: 'tiny', secondary: true, onClick: () => openDetail(row) }, () => '管理'),
        h(NButton, { size: 'tiny', type: 'primary', secondary: true, onClick: () => void handleApply(row) }, () => '部署'),
        h(NButton, { size: 'tiny', type: 'error', secondary: true, onClick: () => void handleDelete(row, true) }, () => '卸载')
      ])
  }
]
</script>

<template>
  <div class="k8s-page">
    <page-header title="应用编排 (YAML)" description="声明式托管多文档 Kubernetes YAML，支持 Server-Side Apply 部署与历史版本回滚">
      <template #actions>
        <n-button size="small" type="primary" @click="createShow = true">新建 YAML 编排</n-button>
        <n-button size="small" :loading="loading" @click="load">刷新</n-button>
      </template>
    </page-header>

    <n-alert v-if="errorText" type="error" :bordered="false" style="margin-bottom: 12px">{{ errorText }}</n-alert>

    <n-data-table :columns="columns" :data="stacks" :loading="loading" :bordered="false" :scroll-x="960" />

    <n-modal v-model:show="createShow" preset="card" title="新建 Kubernetes YAML 编排" style="width: 820px; max-width: 95vw">
      <n-space vertical :size="12">
        <n-space>
          <n-input v-model:value="formName" placeholder="编排名称（如 web-app）" style="width: 240px" />
          <n-input v-model:value="formNamespace" placeholder="默认命名空间（如 default）" style="width: 200px" />
          <n-input v-model:value="formNote" placeholder="版本备注（可选）" style="width: 240px" />
        </n-space>
        <code-editor v-model="formContent" aria-label="Kubernetes YAML 清单" :min-height="320" />
        <n-space align="center">
          <n-switch v-model:value="formApply" />
          <span>创建后立即执行 Server-Side Apply 部署到集群</span>
        </n-space>
      </n-space>
      <template #footer>
        <n-space justify="end">
          <n-button @click="createShow = false">取消</n-button>
          <n-button type="primary" :loading="creating" @click="handleCreate">确认创建</n-button>
        </n-space>
      </template>
    </n-modal>
  </div>
</template>
