<script setup lang="ts">
/**
 * Kubernetes / K3s YAML 应用编排列表页（对标 Docker Compose 编排列表）。
 * 新建编排跳转到独立页 /agents/:id/k8s/stacks/new，不再使用弹窗。
 */
import { h, ref, watch } from 'vue'
import { useRouter } from 'vue-router'
import { NAlert, NButton, NDataTable, NSpace, NTag, type DataTableColumns } from 'naive-ui'
import PageHeader from '@/components/common/PageHeader.vue'
import RelativeTime from '@/components/common/RelativeTime.vue'
import K8sAdoptStackModal from '@/components/k8s/K8sAdoptStackModal.vue'
import { applyK8sStack, deleteK8sStack, listK8sStacks } from '@/api/k8s'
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
const adoptShow = ref(false)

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

function openCreate(): void {
  void router.push({ name: 'agent-k8s-stack-create', params: { id: props.id } })
}

function openDetail(row: K8sStackView): void {
  void router.push({ name: 'agent-k8s-stack-detail', params: { id: props.id, name: row.name } })
}

function handleAdopted(name: string): void {
  void router.push({ name: 'agent-k8s-stack-detail', params: { id: props.id, name } })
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
    positiveText: purge ? '确认卸载删除' : '确认移除记录',
    danger: true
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
  {
    title: '版本',
    key: 'version',
    width: 90,
    render: (row) => h(NTag, { size: 'small', bordered: false }, () => `v${row.version}`)
  },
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
        h(NButton, { size: 'tiny', type: 'error', secondary: true, onClick: () => void handleDelete(row, true) }, () => '卸载删除')
      ])
  }
]
</script>

<template>
  <div class="k8s-page">
    <page-header title="应用编排" subtitle="声明式多文档 YAML 清单管理，支持 .env 变量替换、版本号追踪与历史回滚">
      <template #actions>
        <n-button size="small" :loading="loading" @click="load">刷新</n-button>
        <n-button size="small" secondary @click="adoptShow = true">接管已有资源</n-button>
        <n-button size="small" type="primary" @click="openCreate">新建编排</n-button>
      </template>
    </page-header>

    <n-alert v-if="errorText" type="error" :bordered="false" style="margin-bottom: 12px">{{ errorText }}</n-alert>

    <n-data-table
      :loading="loading"
      :columns="columns"
      :data="stacks"
      :row-key="(r: K8sStackView) => r.name"
      :bordered="false"
      :scroll-x="960"
    />

    <k8s-adopt-stack-modal v-model:show="adoptShow" :agent-id="props.id" @adopted="handleAdopted" />
  </div>
</template>
