<script setup lang="ts">
/**
 * Kubernetes / K3s 服务（Services）与路由（Ingresses）查看页。
 */
import { computed, h, ref, watch } from 'vue'
import { NAlert, NButton, NDataTable, NSelect, NTabPane, NTabs, NTag, type DataTableColumns } from 'naive-ui'
import PageHeader from '@/components/common/PageHeader.vue'
import RelativeTime from '@/components/common/RelativeTime.vue'
import { useK8sNamespaces } from '@/composables/useK8sNamespaces'
import { listK8sIngresses, listK8sServices } from '@/api/k8s'
import type { K8sIngressItem, K8sServiceItem } from '@/types/k8s'

interface Props {
  id: string
}
const props = defineProps<Props>()
const agentIdRef = computed(() => props.id)
const { namespace, namespaceOptions } = useK8sNamespaces(agentIdRef)

const loading = ref(false)
const errorText = ref('')
const services = ref<K8sServiceItem[]>([])
const ingresses = ref<K8sIngressItem[]>([])

async function load(): Promise<void> {
  if (!props.id) return
  loading.value = true
  errorText.value = ''
  try {
    const [svcs, ings] = await Promise.all([
      listK8sServices(props.id, namespace.value),
      listK8sIngresses(props.id, namespace.value)
    ])
    services.value = svcs
    ingresses.value = ings
  } catch (err) {
    errorText.value = err instanceof Error ? err.message : '加载服务与路由失败'
  } finally {
    loading.value = false
  }
}

watch([() => props.id, namespace], () => { void load() }, { immediate: true })

const serviceColumns: DataTableColumns<K8sServiceItem> = [
  { title: '名称', key: 'name', minWidth: 180 },
  { title: '命名空间', key: 'namespace', width: 140 },
  { title: '类型', key: 'type', width: 120, render: (row) => h(NTag, { size: 'small', bordered: false }, () => row.type) },
  { title: 'Cluster IP', key: 'cluster_ip', width: 140, render: (row) => row.cluster_ip || '—' },
  {
    title: '端口映射',
    key: 'ports',
    minWidth: 240,
    render: (row) =>
      row.ports
        .map((p) => `${p.port}${p.node_port ? `:${p.node_port}` : ''} → ${p.target_port}/${p.protocol}`)
        .join('，') || '—'
  },
  { title: '创建时间', key: 'created_at', width: 120, render: (row) => h(RelativeTime, { seconds: row.created_at }) }
]

const ingressColumns: DataTableColumns<K8sIngressItem> = [
  { title: '名称', key: 'name', minWidth: 180 },
  { title: '命名空间', key: 'namespace', width: 140 },
  { title: 'Ingress Class', key: 'class_name', width: 130, render: (row) => row.class_name || '默认' },
  {
    title: 'TLS',
    key: 'tls',
    width: 80,
    render: (row) => h(NTag, { size: 'small', type: row.tls ? 'success' : 'default', bordered: false }, () => (row.tls ? 'HTTPS' : 'HTTP'))
  },
  {
    title: '路由规则',
    key: 'rules',
    minWidth: 320,
    render: (row) =>
      row.rules.map((r) => `${r.host || '*'}${r.path || '/'} → ${r.service_name}:${r.service_port}`).join(' ; ') || '—'
  },
  { title: '创建时间', key: 'created_at', width: 120, render: (row) => h(RelativeTime, { seconds: row.created_at }) }
]
</script>

<template>
  <div class="k8s-page">
    <page-header title="服务与路由" description="查看 Kubernetes Services 端口暴露与 Ingress 域名路由">
      <template #actions>
        <n-select v-model:value="namespace" :options="namespaceOptions" size="small" style="width: 180px" />
        <n-button size="small" :loading="loading" @click="load">刷新</n-button>
      </template>
    </page-header>

    <n-alert v-if="errorText" type="error" :bordered="false" style="margin-bottom: 12px">{{ errorText }}</n-alert>

    <n-tabs type="line">
      <n-tab-pane name="services" :tab="`Services (${services.length})`">
        <n-data-table :columns="serviceColumns" :data="services" :loading="loading" :bordered="false" :scroll-x="880" />
      </n-tab-pane>
      <n-tab-pane name="ingresses" :tab="`Ingresses (${ingresses.length})`">
        <n-data-table :columns="ingressColumns" :data="ingresses" :loading="loading" :bordered="false" :scroll-x="900" />
      </n-tab-pane>
    </n-tabs>
  </div>
</template>
