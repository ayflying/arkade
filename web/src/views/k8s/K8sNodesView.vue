<script setup lang="ts">
/**
 * Kubernetes / K3s 集群节点与事件总览页。
 */
import { h, ref, watch } from 'vue'
import { NAlert, NButton, NDataTable, NProgress, NSpace, NTabPane, NTabs, NTag, type DataTableColumns } from 'naive-ui'
import PageHeader from '@/components/common/PageHeader.vue'
import RelativeTime from '@/components/common/RelativeTime.vue'
import { listK8sEvents, listK8sNodes } from '@/api/k8s'
import type { K8sEventItem, K8sNodeInfo } from '@/types/k8s'
import { formatBytes } from '@/utils/formatSize'

interface Props {
  id: string
}
const props = defineProps<Props>()

const loading = ref(false)
const errorText = ref('')
const nodes = ref<K8sNodeInfo[]>([])
const events = ref<K8sEventItem[]>([])
const metricsAvailable = ref(false)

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

const nodeColumns: DataTableColumns<K8sNodeInfo> = [
  { title: '节点名', key: 'name', minWidth: 160 },
  {
    title: '状态',
    key: 'status',
    width: 110,
    render: (row) =>
      h(NSpace, { size: 4 }, () => [
        h(NTag, { size: 'small', type: row.status === 'Ready' ? 'success' : 'error', bordered: false }, () => row.status),
        row.unschedulable ? h(NTag, { size: 'tiny', type: 'warning', bordered: false }, () => '不可调度') : null
      ])
  },
  {
    title: '角色',
    key: 'roles',
    width: 140,
    render: (row) =>
      h(NSpace, { size: 4 }, () =>
        row.roles.map((r) => h(NTag, { size: 'tiny', type: r === 'control-plane' ? 'info' : 'default', bordered: false }, () => r))
      )
  },
  { title: '内网 IP', key: 'internal_ip', width: 140, render: (row) => row.internal_ip || '—' },
  { title: '版本', key: 'kubelet_version', width: 150, render: (row) => row.kubelet_version || '—' },
  {
    title: 'CPU 用量',
    key: 'cpu',
    width: 170,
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
    width: 190,
    render: (row) => {
      if (!row.metrics_available) return row.memory_capacity || '—'
      const p = pct(row.memory_usage_bytes, row.memory_cap_bytes)
      return h('div', [
        h('div', { style: 'font-size:12px;margin-bottom:2px' }, `${formatBytes(row.memory_usage_bytes ?? 0)} / ${formatBytes(row.memory_cap_bytes ?? 0)} (${p}%)`),
        h(NProgress, { type: 'line', percentage: p, showIndicator: false, height: 6 })
      ])
    }
  },
  { title: '系统', key: 'os_image', minWidth: 160, ellipsis: { tooltip: true }, render: (row) => row.os_image || '—' }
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
    <page-header title="集群节点与事件" description="查看集群节点健康度、CPU/内存用量及最近集群事件">
      <template #actions>
        <n-tag v-if="metricsAvailable" size="small" type="success" :bordered="false">metrics-server 已就绪</n-tag>
        <n-button size="small" :loading="loading" @click="load">刷新</n-button>
      </template>
    </page-header>

    <n-alert v-if="errorText" type="error" :bordered="false" style="margin-bottom: 12px">{{ errorText }}</n-alert>

    <n-tabs type="line">
      <n-tab-pane name="nodes" :tab="`节点 (${nodes.length})`">
        <n-data-table :columns="nodeColumns" :data="nodes" :loading="loading" :bordered="false" :scroll-x="1100" />
      </n-tab-pane>
      <n-tab-pane name="events" :tab="`集群事件 (${events.length})`">
        <n-data-table :columns="eventColumns" :data="events" :loading="loading" :bordered="false" :scroll-x="960" />
      </n-tab-pane>
    </n-tabs>
  </div>
</template>
