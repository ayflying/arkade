<script setup lang="ts">
/**
 * Kubernetes / K3s 集群节点与事件管理页：
 * 支持查看节点健康/用量、查看节点上的 Pod、暂停/恢复调度（Cordon/Uncordon）、
 * 排空维护（Drain）、自定义标签管理、移除节点及生成添加新节点命令。
 */
import { h, ref, watch } from 'vue'
import { useRouter } from 'vue-router'
import { NAlert, NButton, NDataTable, NProgress, NSpace, NTabPane, NTabs, NTag, type DataTableColumns } from 'naive-ui'
import PageHeader from '@/components/common/PageHeader.vue'
import RelativeTime from '@/components/common/RelativeTime.vue'
import K8sJoinNodeModal from '@/components/k8s/K8sJoinNodeModal.vue'
import K8sNodeLabelsModal from '@/components/k8s/K8sNodeLabelsModal.vue'
import { cordonK8sNode, deleteK8sNode, drainK8sNode, listK8sEvents, listK8sNodes } from '@/api/k8s'
import { useAuthStore } from '@/stores/auth'
import type { K8sEventItem, K8sNodeInfo } from '@/types/k8s'
import { confirmAction } from '@/utils/confirm'
import { toastError, toastSuccess } from '@/utils/feedback'
import { formatBytes } from '@/utils/formatSize'

interface Props {
  id: string
}
const props = defineProps<Props>()
const router = useRouter()
const auth = useAuthStore()

const loading = ref(false)
const busyNode = ref('')
const errorText = ref('')
const nodes = ref<K8sNodeInfo[]>([])
const events = ref<K8sEventItem[]>([])
const metricsAvailable = ref(false)

const joinShow = ref(false)
const labelsShow = ref(false)
const labelsNode = ref<K8sNodeInfo | null>(null)

async function load(): Promise<void> {
  if (!props.id) return
  loading.value = true
  errorText.value = ''
  try {
    const [nodeRes, evRes] = await Promise.all([listK8sNodes(props.id), listK8sEvents(props.id)])
    nodes.value = nodeRes.nodes
    metricsAvailable.value = nodeRes.metrics_available
    events.value = evRes
  } catch (err) {
    errorText.value = err instanceof Error ? err.message : '加载集群节点失败'
  } finally {
    loading.value = false
  }
}

watch(() => props.id, () => { void load() }, { immediate: true })

function pct(used?: number, cap?: number): number {
  if (!used || !cap || cap <= 0) return 0
  return Math.min(100, Math.round((used / cap) * 100))
}

function viewNodePods(row: K8sNodeInfo): void {
  void router.push({ name: 'agent-k8s-pods', params: { id: props.id }, query: { node: row.name } })
}

function openLabels(row: K8sNodeInfo): void {
  labelsNode.value = row
  labelsShow.value = true
}

async function handleToggleCordon(row: K8sNodeInfo): Promise<void> {
  const pause = !row.unschedulable
  const ok = await confirmAction({
    title: pause ? `暂停节点「${row.name}」调度？` : `恢复节点「${row.name}」调度？`,
    content: pause
      ? '暂停调度后，新的 Pod 不会被分配到该节点；正在运行中的 Pod 保持不受影响。'
      : '恢复调度后，集群调度器将重新允许把新 Pod 分配到该节点。',
    positiveText: pause ? '暂停调度' : '恢复调度'
  })
  if (!ok) return

  busyNode.value = row.name
  try {
    const res = await cordonK8sNode(props.id, row.name, pause)
    toastSuccess(res.message || (pause ? '已暂停调度' : '已恢复调度'))
    await load()
  } catch (err) {
    toastError(err instanceof Error ? err.message : '切换节点调度状态失败')
  } finally {
    busyNode.value = ''
  }
}

async function handleDrain(row: K8sNodeInfo): Promise<void> {
  const ok = await confirmAction({
    title: `排空维护节点「${row.name}」？`,
    content:
      '系统将先暂停该节点调度，再优雅驱逐上面由 Deployment / StatefulSet 托管的业务 Pod（自动跳过 DaemonSet 和系统静态 Pod）。\n\n' +
      '若集群只有单台节点，被驱逐的 Pod 会暂时处于 Pending 状态直到恢复调度。',
    positiveText: '开始排空',
    danger: true
  })
  if (!ok) return

  busyNode.value = row.name
  try {
    const res = await drainK8sNode(props.id, row.name)
    toastSuccess(res.message || `已驱逐 ${res.evicted} 个 Pod`)
    await load()
  } catch (err) {
    toastError(err instanceof Error ? err.message : '节点排空失败')
  } finally {
    busyNode.value = ''
  }
}

async function handleDeleteNode(row: K8sNodeInfo): Promise<void> {
  const ok = await confirmAction({
    title: `确认从集群移除节点「${row.name}」？`,
    content:
      '此操作将从 Kubernetes 集群中删除该 Node 对象（不会关停宿主机，也不会自动卸载目标机上的 k3s-agent）。\n\n' +
      '建议在机器已下线或完成排空维护后再执行移除；若目标机上的 k3s-agent 仍在运行，它可能会重新注册回集群。',
    positiveText: '确认移除',
    danger: true
  })
  if (!ok) return

  busyNode.value = row.name
  try {
    const res = await deleteK8sNode(props.id, row.name)
    toastSuccess(res.message || `已移除节点 ${row.name}`)
    await load()
  } catch (err) {
    toastError(err instanceof Error ? err.message : '移除节点失败')
  } finally {
    busyNode.value = ''
  }
}

const nodeColumns: DataTableColumns<K8sNodeInfo> = [
  { title: '节点名', key: 'name', minWidth: 150 },
  {
    title: '状态',
    key: 'status',
    width: 130,
    render: (row) =>
      h(NSpace, { size: 4 }, () => [
        h(NTag, { size: 'small', type: row.status === 'Ready' ? 'success' : 'error', bordered: false }, () => row.status),
        row.unschedulable ? h(NTag, { size: 'tiny', type: 'warning', bordered: false }, () => '不可调度') : null
      ])
  },
  {
    title: '角色',
    key: 'roles',
    width: 130,
    render: (row) =>
      h(NSpace, { size: 4 }, () =>
        row.roles.map((r) => h(NTag, { size: 'tiny', type: r === 'control-plane' ? 'info' : 'default', bordered: false }, () => r))
      )
  },
  { title: '内网 IP', key: 'internal_ip', width: 135, render: (row) => row.internal_ip || '—' },
  { title: '版本', key: 'kubelet_version', width: 145, render: (row) => row.kubelet_version || '—' },
  {
    title: 'CPU 用量',
    key: 'cpu',
    width: 160,
    render: (row) => {
      if (!row.metrics_available) return `${row.cpu_capacity || '—'} 核`
      const p = pct(row.cpu_usage_milli, row.cpu_capacity_milli)
      return h('div', [
        h('div', { style: 'font-size:12px;margin-bottom:2px' }, `${row.cpu_usage_milli ?? 0}m / ${row.cpu_capacity_milli ?? 0}m (${p}%)`),
        h(NProgress, { type: 'line', percentage: p, showIndicator: false, height: 6 })
      ])
    }
  },
  {
    title: '内存用量',
    key: 'mem',
    width: 180,
    render: (row) => {
      if (!row.metrics_available) return row.memory_capacity || '—'
      const p = pct(row.memory_usage_bytes, row.memory_cap_bytes)
      return h('div', [
        h('div', { style: 'font-size:12px;margin-bottom:2px' }, `${formatBytes(row.memory_usage_bytes ?? 0)} / ${formatBytes(row.memory_cap_bytes ?? 0)} (${p}%)`),
        h(NProgress, { type: 'line', percentage: p, showIndicator: false, height: 6 })
      ])
    }
  },
  { title: '系统', key: 'os_image', minWidth: 150, ellipsis: { tooltip: true }, render: (row) => row.os_image || '—' },
  {
    title: '操作',
    key: 'actions',
    width: 310,
    render: (row) => {
      const busy = busyNode.value === row.name
      const btns = [
        h(NButton, { size: 'tiny', secondary: true, onClick: () => viewNodePods(row) }, () => 'Pod'),
        h(
          NButton,
          { size: 'tiny', secondary: true, loading: busy, disabled: busyNode.value !== '', onClick: () => void handleToggleCordon(row) },
          () => (row.unschedulable ? '恢复调度' : '暂停调度')
        ),
        h(
          NButton,
          { size: 'tiny', type: 'warning', secondary: true, disabled: busyNode.value !== '', onClick: () => void handleDrain(row) },
          () => '排空'
        ),
        h(
          NButton,
          { size: 'tiny', secondary: true, disabled: busyNode.value !== '', onClick: () => openLabels(row) },
          () => '标签'
        )
      ]
      if (auth.isAdmin) {
        btns.push(
          h(
            NButton,
            { size: 'tiny', type: 'error', secondary: true, disabled: busyNode.value !== '', onClick: () => void handleDeleteNode(row) },
            () => '移除'
          )
        )
      }
      return h(NSpace, { size: 6 }, () => btns)
    }
  }
]

const eventColumns: DataTableColumns<K8sEventItem> = [
  {
    title: '级别',
    key: 'type',
    width: 90,
    render: (row) => h(NTag, { size: 'small', type: row.type === 'Warning' ? 'warning' : 'info', bordered: false }, () => row.type)
  },
  { title: '命名空间', key: 'namespace', width: 130 },
  { title: '对象', key: 'object', width: 220, render: (row) => `${row.object_kind}/${row.object_name}` },
  { title: '原因', key: 'reason', width: 150 },
  { title: '消息', key: 'message', minWidth: 280 },
  { title: '次数', key: 'count', width: 70 },
  { title: '最近发生', key: 'last_seen', width: 110, render: (row) => h(RelativeTime, { seconds: row.last_seen }) }
]
</script>

<template>
  <div class="k8s-page">
    <page-header title="集群节点与事件" subtitle="管理集群节点调度、排空维护、节点标签、加入新节点及查看集群事件">
      <template #actions>
        <n-tag v-if="metricsAvailable" size="small" type="success" :bordered="false">metrics-server 已就绪</n-tag>
        <n-button size="small" type="primary" @click="joinShow = true">添加节点</n-button>
        <n-button size="small" :loading="loading" @click="load">刷新</n-button>
      </template>
    </page-header>

    <n-alert v-if="errorText" type="error" :bordered="false" style="margin-bottom: 12px">{{ errorText }}</n-alert>

    <n-tabs type="line">
      <n-tab-pane name="nodes" :tab="`节点 (${nodes.length})`">
        <n-data-table :columns="nodeColumns" :data="nodes" :loading="loading" :bordered="false" :scroll-x="1400" />
      </n-tab-pane>
      <n-tab-pane name="events" :tab="`集群事件 (${events.length})`">
        <n-data-table :columns="eventColumns" :data="events" :loading="loading" :bordered="false" :scroll-x="960" />
      </n-tab-pane>
    </n-tabs>

    <k8s-join-node-modal v-model:show="joinShow" :nodes="nodes" />
    <k8s-node-labels-modal v-model:show="labelsShow" :agent-id="props.id" :node="labelsNode" @saved="load" />
  </div>
</template>
