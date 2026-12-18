<script setup lang="ts">
/**
 * Kubernetes / K3s 配置与存储页（ConfigMaps / Secrets / PVCs）。
 * Secret 列表不返回任何密文；点击查看详情需要管理员权限，且页面默认打码，需手动切换明文显示。
 */
import { computed, h, ref, watch } from 'vue'
import {
  NAlert,
  NButton,
  NDataTable,
  NDrawer,
  NDrawerContent,
  NSelect,
  NSpace,
  NTabPane,
  NTabs,
  NTag,
  type DataTableColumns
} from 'naive-ui'
import PageHeader from '@/components/common/PageHeader.vue'
import RelativeTime from '@/components/common/RelativeTime.vue'
import { useK8sNamespaces } from '@/composables/useK8sNamespaces'
import { useAuthStore } from '@/stores/auth'
import {
  getK8sConfigMap,
  getK8sSecret,
  listK8sConfigMaps,
  listK8sPVCs,
  listK8sSecrets
} from '@/api/k8s'
import type {
  K8sConfigMapDetail,
  K8sConfigMapSummary,
  K8sPVCItem,
  K8sSecretDetail,
  K8sSecretSummary
} from '@/types/k8s'
import { toastError } from '@/utils/feedback'

interface Props {
  id: string
}
const props = defineProps<Props>()
const agentIdRef = computed(() => props.id)
const { namespace, namespaceOptions } = useK8sNamespaces(agentIdRef)
const auth = useAuthStore()

const loading = ref(false)
const errorText = ref('')
const configMaps = ref<K8sConfigMapSummary[]>([])
const secrets = ref<K8sSecretSummary[]>([])
const pvcs = ref<K8sPVCItem[]>([])

const cmShow = ref(false)
const cmDetail = ref<K8sConfigMapDetail | null>(null)

const secretShow = ref(false)
const secretDetail = ref<K8sSecretDetail | null>(null)
const secretRevealed = ref(false)

async function load(): Promise<void> {
  if (!props.id) return
  loading.value = true
  errorText.value = ''
  try {
    const [cms, secs, claims] = await Promise.all([
      listK8sConfigMaps(props.id, namespace.value),
      listK8sSecrets(props.id, namespace.value),
      listK8sPVCs(props.id, namespace.value)
    ])
    configMaps.value = cms
    secrets.value = secs
    pvcs.value = claims
  } catch (err) {
    errorText.value = err instanceof Error ? err.message : '加载配置与存储失败'
  } finally {
    loading.value = false
  }
}

watch([() => props.id, namespace], () => { void load() }, { immediate: true })

async function viewConfigMap(row: K8sConfigMapSummary): Promise<void> {
  cmShow.value = true
  cmDetail.value = null
  try {
    cmDetail.value = await getK8sConfigMap(props.id, row.namespace, row.name)
  } catch (err) {
    toastError(err instanceof Error ? err.message : '读取 ConfigMap 失败')
  }
}

async function viewSecret(row: K8sSecretSummary): Promise<void> {
  secretShow.value = true
  secretDetail.value = null
  secretRevealed.value = false
  try {
    secretDetail.value = await getK8sSecret(props.id, row.namespace, row.name)
  } catch (err) {
    toastError(err instanceof Error ? err.message : '读取 Secret 失败（需管理员权限）')
  }
}

const cmColumns: DataTableColumns<K8sConfigMapSummary> = [
  { title: '名称', key: 'name', minWidth: 200 },
  { title: '命名空间', key: 'namespace', width: 140 },
  { title: '键名', key: 'keys', minWidth: 260, ellipsis: { tooltip: true }, render: (row) => row.keys.join(', ') || '—' },
  { title: '创建时间', key: 'created_at', width: 120, render: (row) => h(RelativeTime, { seconds: row.created_at }) },
  {
    title: '操作',
    key: 'actions',
    width: 100,
    render: (row) => h(NButton, { size: 'tiny', secondary: true, onClick: () => void viewConfigMap(row) }, () => '查看')
  }
]

const secretColumns: DataTableColumns<K8sSecretSummary> = [
  { title: '名称', key: 'name', minWidth: 200 },
  { title: '命名空间', key: 'namespace', width: 140 },
  { title: '类型', key: 'type', width: 180, render: (row) => h(NTag, { size: 'small', bordered: false }, () => row.type || 'Opaque') },
  { title: '键名', key: 'keys', minWidth: 240, ellipsis: { tooltip: true }, render: (row) => row.keys.join(', ') || '—' },
  {
    title: '操作',
    key: 'actions',
    width: 120,
    render: (row) =>
      h(
        NButton,
        { size: 'tiny', secondary: true, disabled: !auth.isAdmin, onClick: () => void viewSecret(row) },
        () => (auth.isAdmin ? '查看(脱敏)' : '仅管理员')
      )
  }
]

const pvcColumns: DataTableColumns<K8sPVCItem> = [
  { title: '名称', key: 'name', minWidth: 180 },
  { title: '命名空间', key: 'namespace', width: 140 },
  {
    title: '状态',
    key: 'status',
    width: 110,
    render: (row) => h(NTag, { size: 'small', type: row.status === 'Bound' ? 'success' : 'warning', bordered: false }, () => row.status)
  },
  { title: '容量', key: 'capacity', width: 100, render: (row) => row.capacity || '—' },
  { title: '访问模式', key: 'access_modes', width: 160, render: (row) => (row.access_modes ?? []).join(', ') || '—' },
  { title: 'StorageClass', key: 'storage_class', width: 160, render: (row) => row.storage_class || '默认' },
  { title: '绑定 PV', key: 'volume_name', minWidth: 180, ellipsis: { tooltip: true }, render: (row) => row.volume_name || '—' }
]
</script>

<template>
  <div class="k8s-page">
    <page-header title="配置与存储" description="查看 ConfigMap 配置项、Secret 密钥（默认脱敏）与持久化存储声明 (PVC)">
      <template #actions>
        <n-select v-model:value="namespace" :options="namespaceOptions" size="small" style="width: 180px" />
        <n-button size="small" :loading="loading" @click="load">刷新</n-button>
      </template>
    </page-header>

    <n-alert v-if="errorText" type="error" :bordered="false" style="margin-bottom: 12px">{{ errorText }}</n-alert>

    <n-tabs type="line">
      <n-tab-pane name="configmaps" :tab="`ConfigMaps (${configMaps.length})`">
        <n-data-table :columns="cmColumns" :data="configMaps" :loading="loading" :bordered="false" :scroll-x="820" />
      </n-tab-pane>
      <n-tab-pane name="secrets" :tab="`Secrets (${secrets.length})`">
        <n-data-table :columns="secretColumns" :data="secrets" :loading="loading" :bordered="false" :scroll-x="880" />
      </n-tab-pane>
      <n-tab-pane name="pvcs" :tab="`存储声明 PVC (${pvcs.length})`">
        <n-data-table :columns="pvcColumns" :data="pvcs" :loading="loading" :bordered="false" :scroll-x="960" />
      </n-tab-pane>
    </n-tabs>

    <n-drawer v-model:show="cmShow" :width="720" placement="right">
      <n-drawer-content :title="cmDetail ? `ConfigMap: ${cmDetail.namespace}/${cmDetail.name}` : 'ConfigMap 详情'" closable>
        <div v-if="cmDetail">
          <div v-for="(val, key) in cmDetail.data" :key="key" class="k8s-kv-block">
            <div class="k8s-kv-key">{{ key }}</div>
            <pre class="k8s-kv-val">{{ val }}</pre>
          </div>
          <div v-if="Object.keys(cmDetail.data).length === 0" style="color: var(--arkade-text-tertiary)">（无文本配置项）</div>
        </div>
      </n-drawer-content>
    </n-drawer>

    <n-drawer v-model:show="secretShow" :width="720" placement="right" @after-leave="() => { secretDetail = null; secretRevealed = false }">
      <n-drawer-content :title="secretDetail ? `Secret: ${secretDetail.namespace}/${secretDetail.name}` : 'Secret 详情'" closable>
        <n-space v-if="secretDetail" justify="space-between" align="center" style="margin-bottom: 12px">
          <n-tag size="small" type="warning" :bordered="false">包含敏感凭据，关闭抽屉后立即清空内存</n-tag>
          <n-button size="small" @click="secretRevealed = !secretRevealed">
            {{ secretRevealed ? '隐藏明文' : '显示明文' }}
          </n-button>
        </n-space>
        <div v-if="secretDetail">
          <div v-for="(val, key) in secretDetail.data" :key="key" class="k8s-kv-block">
            <div class="k8s-kv-key">{{ key }}</div>
            <pre class="k8s-kv-val">{{ secretRevealed ? val : '••••••••••••••••' }}</pre>
          </div>
        </div>
      </n-drawer-content>
    </n-drawer>
  </div>
</template>

<style scoped>
.k8s-kv-block {
  margin-bottom: 14px;
}
.k8s-kv-key {
  font-weight: 600;
  font-size: 13px;
  margin-bottom: 4px;
}
.k8s-kv-val {
  margin: 0;
  padding: 10px;
  border-radius: 6px;
  background: #0f172a;
  color: #e2e8f0;
  font-family: var(--arkade-mono-font, monospace);
  font-size: 12px;
  white-space: pre-wrap;
  word-break: break-all;
}
</style>
