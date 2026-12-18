<script setup lang="ts">
/**
 * Kubernetes / K3s Pod（容器组）列表页：
 * 支持按命名空间/关键字筛选，查看详情与 Events、查看实时日志、打开交互终端与删除重建。
 */
import { computed, h, ref, watch } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import {
  NAlert,
  NButton,
  NDataTable,
  NDrawer,
  NDrawerContent,
  NInput,
  NSelect,
  NSpace,
  NTabPane,
  NTabs,
  NTag,
  type DataTableColumns
} from 'naive-ui'
import PageHeader from '@/components/common/PageHeader.vue'
import RelativeTime from '@/components/common/RelativeTime.vue'
import K8sPodLogDrawer from '@/components/k8s/K8sPodLogDrawer.vue'
import K8sPodTerminalDrawer from '@/components/k8s/K8sPodTerminalDrawer.vue'
import { useK8sNamespaces } from '@/composables/useK8sNamespaces'
import { deleteK8sPod, getK8sPod, listK8sPods } from '@/api/k8s'
import type { K8sPodDetail, K8sPodSummary } from '@/types/k8s'
import { formatBytes } from '@/utils/formatSize'
import { confirmAction } from '@/utils/confirm'
import { toastError, toastSuccess } from '@/utils/feedback'

interface Props {
  id: string
}
const props = defineProps<Props>()
const route = useRoute()
const router = useRouter()
const agentIdRef = computed(() => props.id)
const { namespace, namespaceOptions } = useK8sNamespaces(agentIdRef)

const nodeFilter = computed<string>(() => {
  const raw = route.query.node
  const val = Array.isArray(raw) ? raw[0] : raw
  return typeof val === 'string' ? val.trim() : ''
})

function clearNodeFilter(): void {
  const nextQuery = { ...route.query }
  delete nextQuery.node
  void router.replace({ query: nextQuery })
}

const keyword = ref('')
const loading = ref(false)
const errorText = ref('')
const pods = ref<K8sPodSummary[]>([])

const logShow = ref(false)
const logPod = ref<K8sPodSummary | null>(null)

const termShow = ref(false)
const termPod = ref<K8sPodSummary | null>(null)

const detailShow = ref(false)
const detailLoading = ref(false)
const detail = ref<K8sPodDetail | null>(null)

const filtered = computed(() => {
  const nf = nodeFilter.value
  const kw = keyword.value.trim().toLowerCase()
  return pods.value.filter((p) => {
    if (nf && (p.node_name ?? '') !== nf) return false
    if (!kw) return true
    return (
      p.name.toLowerCase().includes(kw) ||
      p.namespace.toLowerCase().includes(kw) ||
      (p.node_name ?? '').toLowerCase().includes(kw) ||
      p.status.toLowerCase().includes(kw)
    )
  })
})

async function load(): Promise<void> {
  if (!props.id) return
  loading.value = true
  errorText.value = ''
  try {
    pods.value = await listK8sPods(props.id, namespace.value)
  } catch (err) {
    errorText.value = err instanceof Error ? err.message : '加载 Pod 列表失败'
  } finally {
    loading.value = false
  }
}

watch([() => props.id, namespace], () => { void load() }, { immediate: true })

function podStatusType(status: string): 'success' | 'warning' | 'error' | 'info' | 'default' {
  if (status === 'Running') return 'success'
  if (status === 'Succeeded' || status === 'Completed') return 'info'
  if (status === 'Pending' || status === 'ContainerCreating' || status === 'Terminating') return 'warning'
  return 'error'
}

async function openDetail(row: K8sPodSummary): Promise<void> {
  detailShow.value = true
  detailLoading.value = true
  detail.value = null
  try {
    detail.value = await getK8sPod(props.id, row.namespace, row.name)
  } catch (err) {
    toastError(err instanceof Error ? err.message : '读取 Pod 详情失败')
  } finally {
    detailLoading.value = false
  }
}

function openLogs(row: K8sPodSummary): void {
  logPod.value = row
  logShow.value = true
}

function openTerminal(row: K8sPodSummary): void {
  termPod.value = row
  termShow.value = true
}

async function handleDelete(row: K8sPodSummary): Promise<void> {
  const ok = await confirmAction({
    title: `删除 Pod「${row.name}」？`,
    content: `命名空间 ${row.namespace} 中的托管 Pod 将由控制器自动重建，独立 Pod 会被直接移除。`,
    positiveText: '确认删除'
  })
  if (!ok) return
  try {
    await deleteK8sPod(props.id, row.namespace, row.name)
    toastSuccess(`已删除 Pod ${row.name}`)
    await load()
  } catch (err) {
    toastError(err instanceof Error ? err.message : '删除 Pod 失败')
  }
}

const columns: DataTableColumns<K8sPodSummary> = [
  {
    title: '名称',
    key: 'name',
    minWidth: 210,
    render: (row) =>
      h('a', { style: 'cursor:pointer;font-weight:500', onClick: () => void openDetail(row) }, row.name)
  },
  { title: '命名空间', key: 'namespace', width: 130 },
  {
    title: '状态',
    key: 'status',
    width: 140,
    render: (row) => h(NTag, { size: 'small', type: podStatusType(row.status), bordered: false }, () => row.status)
  },
  {
    title: '就绪',
    key: 'ready',
    width: 80,
    render: (row) => `${row.ready_count}/${row.total_count}`
  },
  { title: '重启', key: 'restarts', width: 70 },
  { title: '节点', key: 'node_name', width: 130, render: (row) => row.node_name || '—' },
  { title: 'Pod IP', key: 'pod_ip', width: 120, render: (row) => row.pod_ip || '—' },
  {
    title: 'CPU / 内存',
    key: 'metrics',
    width: 140,
    render: (row) => {
      if (!row.cpu_usage_milli && !row.memory_bytes) return '—'
      return `${row.cpu_usage_milli ?? 0}m / ${formatBytes(row.memory_bytes ?? 0)}`
    }
  },
  {
    title: '创建时间',
    key: 'created_at',
    width: 110,
    render: (row) => h(RelativeTime, { seconds: row.created_at })
  },
  {
    title: '操作',
    key: 'actions',
    width: 240,
    render: (row) =>
      h(NSpace, { size: 6 }, () => [
        h(NButton, { size: 'tiny', secondary: true, onClick: () => openLogs(row) }, () => '日志'),
        h(
          NButton,
          { size: 'tiny', secondary: true, disabled: row.phase !== 'Running', onClick: () => openTerminal(row) },
          () => '终端'
        ),
        h(NButton, { size: 'tiny', secondary: true, onClick: () => void openDetail(row) }, () => '详情'),
        h(NButton, { size: 'tiny', type: 'error', secondary: true, onClick: () => void handleDelete(row) }, () => '删除')
      ])
  }
]
</script>

<template>
  <div class="k8s-page">
    <page-header title="容器组 (Pods)" description="查看 Pod 运行状态、容器日志、异常事件与交互式终端">
      <template #actions>
        <n-select v-model:value="namespace" :options="namespaceOptions" size="small" style="width: 180px" />
        <n-input v-model:value="keyword" size="small" clearable placeholder="搜索 Pod / 节点 / 状态" style="width: 210px" />
        <n-button size="small" :loading="loading" @click="load">刷新</n-button>
      </template>
    </page-header>

    <n-alert v-if="errorText" type="error" :bordered="false" style="margin-bottom: 12px">{{ errorText }}</n-alert>

    <div v-if="nodeFilter" style="margin-bottom: 12px">
      <n-tag type="info" closable :bordered="false" @close="clearNodeFilter">
        已按节点筛选：{{ nodeFilter }}
      </n-tag>
    </div>

    <n-data-table :columns="columns" :data="filtered" :loading="loading" :bordered="false" :scroll-x="1180" />

    <k8s-pod-log-drawer v-model:show="logShow" :agent-id="id" :pod="logPod" />
    <k8s-pod-terminal-drawer v-model:show="termShow" :agent-id="id" :pod="termPod" />

    <n-drawer v-model:show="detailShow" :width="820" placement="right">
      <n-drawer-content :title="detail ? `Pod 详情：${detail.namespace}/${detail.name}` : 'Pod 详情'" closable>
        <n-tabs v-if="detail" type="line">
          <n-tab-pane name="events" :tab="`事件 (${detail.events.length})`">
            <div v-if="detail.events.length === 0" style="color: var(--arkade-text-tertiary)">暂无事件</div>
            <div v-for="(ev, idx) in detail.events" :key="idx" class="k8s-event-item">
              <n-tag size="tiny" :type="ev.type === 'Warning' ? 'warning' : 'info'" :bordered="false">{{ ev.reason }}</n-tag>
              <span style="margin-left: 8px">{{ ev.message }}</span>
            </div>
          </n-tab-pane>
          <n-tab-pane name="yaml" tab="YAML">
            <pre class="k8s-yaml-pre">{{ detail.yaml || '（无 YAML）' }}</pre>
          </n-tab-pane>
        </n-tabs>
        <div v-else-if="detailLoading">加载中...</div>
      </n-drawer-content>
    </n-drawer>
  </div>
</template>

<style scoped>
.k8s-yaml-pre {
  margin: 0;
  padding: 12px;
  max-height: calc(100vh - 180px);
  overflow: auto;
  border-radius: 6px;
  background: #0f172a;
  color: #e2e8f0;
  font-family: var(--arkade-mono-font, monospace);
  font-size: 12px;
  line-height: 1.5;
}
.k8s-event-item {
  padding: 8px 0;
  border-bottom: 1px solid var(--arkade-border-subtle, #e5e7eb);
  font-size: 13px;
}
</style>
