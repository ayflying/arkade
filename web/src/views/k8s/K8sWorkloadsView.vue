<script setup lang="ts">
/**
 * Kubernetes / K3s 工作负载列表页（Deployment / StatefulSet / DaemonSet）。
 * 支持按命名空间筛选、扩缩副本数、滚动重启、更新容器镜像与查看详情/事件/YAML。
 */
import { computed, h, ref, watch } from 'vue'
import {
  NAlert,
  NButton,
  NDataTable,
  NDrawer,
  NDrawerContent,
  NInput,
  NInputNumber,
  NModal,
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
import {
  getK8sWorkload,
  listK8sWorkloads,
  restartK8sWorkload,
  scaleK8sWorkload,
  setK8sWorkloadImage
} from '@/api/k8s'
import type { K8sWorkloadDetail, K8sWorkloadSummary } from '@/types/k8s'
import { confirmAction } from '@/utils/confirm'
import { toastError, toastSuccess } from '@/utils/feedback'

interface Props {
  id: string
}
const props = defineProps<Props>()
const agentIdRef = computed(() => props.id)
const { namespace, namespaceOptions } = useK8sNamespaces(agentIdRef)

const keyword = ref('')
const loading = ref(false)
const errorText = ref('')
const workloads = ref<K8sWorkloadSummary[]>([])

// 扩缩容弹窗
const scaleModal = ref(false)
const scaleTarget = ref<K8sWorkloadSummary | null>(null)
const scaleReplicas = ref(1)
const scaleSaving = ref(false)

// 更新镜像弹窗
const imageModal = ref(false)
const imageTarget = ref<K8sWorkloadSummary | null>(null)
const imageContainer = ref('')
const imageValue = ref('')
const imageSaving = ref(false)

// 详情抽屉
const detailShow = ref(false)
const detailLoading = ref(false)
const detail = ref<K8sWorkloadDetail | null>(null)

const filtered = computed(() => {
  const kw = keyword.value.trim().toLowerCase()
  if (!kw) return workloads.value
  return workloads.value.filter(
    (w) =>
      w.name.toLowerCase().includes(kw) ||
      w.namespace.toLowerCase().includes(kw) ||
      w.kind.toLowerCase().includes(kw) ||
      w.images.some((i) => i.toLowerCase().includes(kw))
  )
})

async function load(): Promise<void> {
  if (!props.id) return
  loading.value = true
  errorText.value = ''
  try {
    workloads.value = await listK8sWorkloads(props.id, namespace.value)
  } catch (err) {
    errorText.value = err instanceof Error ? err.message : '加载工作负载失败'
  } finally {
    loading.value = false
  }
}

watch([() => props.id, namespace], () => { void load() }, { immediate: true })

async function openDetail(row: K8sWorkloadSummary): Promise<void> {
  detailShow.value = true
  detailLoading.value = true
  detail.value = null
  try {
    detail.value = await getK8sWorkload(props.id, row.kind, row.namespace, row.name)
  } catch (err) {
    toastError(err instanceof Error ? err.message : '加载工作负载详情失败')
  } finally {
    detailLoading.value = false
  }
}

function openScale(row: K8sWorkloadSummary): void {
  scaleTarget.value = row
  scaleReplicas.value = row.desired
  scaleModal.value = true
}

async function submitScale(): Promise<void> {
  if (!scaleTarget.value) return
  scaleSaving.value = true
  try {
    const res = await scaleK8sWorkload(
      props.id,
      scaleTarget.value.kind,
      scaleTarget.value.namespace,
      scaleTarget.value.name,
      scaleReplicas.value
    )
    toastSuccess(res.message || '副本数已更新')
    scaleModal.value = false
    await load()
  } catch (err) {
    toastError(err instanceof Error ? err.message : '扩缩容失败')
  } finally {
    scaleSaving.value = false
  }
}

async function handleRestart(row: K8sWorkloadSummary): Promise<void> {
  const ok = await confirmAction({
    title: `滚动重启 ${row.kind}「${row.name}」？`,
    content: `将在命名空间 ${row.namespace} 触发滚动重建 Pod，过程通常无中断。`,
    positiveText: '确认重启'
  })
  if (!ok) return
  try {
    const res = await restartK8sWorkload(props.id, row.kind, row.namespace, row.name)
    toastSuccess(res.message || '已触发滚动重启')
    await load()
  } catch (err) {
    toastError(err instanceof Error ? err.message : '滚动重启失败')
  }
}

function openImageModal(row: K8sWorkloadSummary): void {
  imageTarget.value = row
  imageContainer.value = ''
  imageValue.value = row.images[0] ?? ''
  imageModal.value = true
}

async function submitImage(): Promise<void> {
  if (!imageTarget.value || !imageValue.value.trim()) return
  imageSaving.value = true
  try {
    const res = await setK8sWorkloadImage(
      props.id,
      imageTarget.value.kind,
      imageTarget.value.namespace,
      imageTarget.value.name,
      imageContainer.value.trim(),
      imageValue.value.trim()
    )
    toastSuccess(res.message || '镜像已更新')
    imageModal.value = false
    await load()
  } catch (err) {
    toastError(err instanceof Error ? err.message : '更新镜像失败')
  } finally {
    imageSaving.value = false
  }
}

const columns: DataTableColumns<K8sWorkloadSummary> = [
  {
    title: '名称',
    key: 'name',
    minWidth: 200,
    render: (row) =>
      h('div', { style: 'display:flex;align-items:center;gap:6px;flex-wrap:wrap' }, [
        h('a', { style: 'cursor:pointer;font-weight:500', onClick: () => void openDetail(row) }, row.name),
        row.stack_name
          ? h(NTag, { size: 'tiny', type: 'info', bordered: false }, () => `编排:${row.stack_name}`)
          : null
      ])
  },
  {
    title: '类型',
    key: 'kind',
    width: 120,
    render: (row) => h(NTag, { size: 'small', bordered: false }, () => row.kind)
  },
  { title: '命名空间', key: 'namespace', width: 140 },
  {
    title: '就绪 / 期望',
    key: 'ready',
    width: 120,
    render: (row) => {
      const healthy = row.desired > 0 && row.ready >= row.desired
      return h(
        NTag,
        { size: 'small', type: healthy ? 'success' : row.desired === 0 ? 'default' : 'warning', bordered: false },
        () => `${row.ready} / ${row.desired}`
      )
    }
  },
  {
    title: '镜像',
    key: 'images',
    minWidth: 220,
    ellipsis: { tooltip: true },
    render: (row) => row.images.join(', ') || '—'
  },
  {
    title: '创建时间',
    key: 'created_at',
    width: 120,
    render: (row) => h(RelativeTime, { seconds: row.created_at })
  },
  {
    title: '操作',
    key: 'actions',
    width: 240,
    render: (row) =>
      h(NSpace, { size: 6 }, () => [
        h(NButton, { size: 'tiny', secondary: true, onClick: () => void openDetail(row) }, () => '详情'),
        row.kind !== 'DaemonSet'
          ? h(NButton, { size: 'tiny', secondary: true, onClick: () => openScale(row) }, () => '扩缩容')
          : null,
        h(NButton, { size: 'tiny', secondary: true, onClick: () => openImageModal(row) }, () => '换镜像'),
        h(NButton, { size: 'tiny', type: 'warning', secondary: true, onClick: () => void handleRestart(row) }, () => '重启')
      ])
  }
]
</script>

<template>
  <div class="k8s-page">
    <page-header title="工作负载" description="管理集群中的 Deployment、StatefulSet 与 DaemonSet">
      <template #actions>
        <n-select v-model:value="namespace" :options="namespaceOptions" size="small" style="width: 180px" />
        <n-input v-model:value="keyword" size="small" clearable placeholder="搜索名称 / 镜像" style="width: 200px" />
        <n-button size="small" :loading="loading" @click="load">刷新</n-button>
      </template>
    </page-header>

    <n-alert v-if="errorText" type="error" :bordered="false" style="margin-bottom: 12px">{{ errorText }}</n-alert>

    <n-data-table :columns="columns" :data="filtered" :loading="loading" :bordered="false" :scroll-x="960" />

    <n-modal v-model:show="scaleModal" preset="card" title="调整副本数" style="width: 420px">
      <p v-if="scaleTarget" style="margin: 0 0 12px">
        目标：<strong>{{ scaleTarget.namespace }} / {{ scaleTarget.name }}</strong>（{{ scaleTarget.kind }}）
      </p>
      <n-input-number v-model:value="scaleReplicas" :min="0" :max="500" style="width: 100%" />
      <template #footer>
        <n-space justify="end">
          <n-button @click="scaleModal = false">取消</n-button>
          <n-button type="primary" :loading="scaleSaving" @click="submitScale">确认调整</n-button>
        </n-space>
      </template>
    </n-modal>

    <n-modal v-model:show="imageModal" preset="card" title="更新容器镜像" style="width: 520px">
      <p v-if="imageTarget" style="margin: 0 0 12px">
        目标：<strong>{{ imageTarget.namespace }} / {{ imageTarget.name }}</strong>
      </p>
      <n-space vertical>
        <n-input v-model:value="imageContainer" placeholder="容器名（留空默认更新第一个容器）" />
        <n-input v-model:value="imageValue" placeholder="例如 nginx:1.27-alpine" />
      </n-space>
      <template #footer>
        <n-space justify="end">
          <n-button @click="imageModal = false">取消</n-button>
          <n-button type="primary" :loading="imageSaving" @click="submitImage">确认更新</n-button>
        </n-space>
      </template>
    </n-modal>

    <n-drawer v-model:show="detailShow" :width="820" placement="right">
      <n-drawer-content :title="detail ? `${detail.kind}: ${detail.namespace}/${detail.name}` : '工作负载详情'" closable>
        <n-tabs v-if="detail" type="line">
          <n-tab-pane name="yaml" tab="YAML 配置">
            <pre class="k8s-yaml-pre">{{ detail.yaml || '（无 YAML）' }}</pre>
          </n-tab-pane>
          <n-tab-pane name="events" :tab="`事件 (${detail.events.length})`">
            <div v-if="detail.events.length === 0" style="color: var(--arkade-text-tertiary)">暂无相关事件</div>
            <div v-for="(ev, idx) in detail.events" :key="idx" class="k8s-event-item">
              <n-tag size="tiny" :type="ev.type === 'Warning' ? 'warning' : 'info'" :bordered="false">{{ ev.reason }}</n-tag>
              <span style="margin-left: 8px">{{ ev.message }}</span>
            </div>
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
