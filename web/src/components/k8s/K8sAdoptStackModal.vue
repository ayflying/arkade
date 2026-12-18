<script setup lang="ts">
/**
 * 接管已有 K8s / K3s 资源为 Arkade 应用编排弹窗（两步向导）：
 * - 第 1 步：按命名空间扫描未纳管资源，支持按 app 标签一键联动勾选同组资源；
 * - 第 2 步：展示自动清洗掉运行时只读字段后的干净多文档 YAML，命名后无感打标签纳管（不重建 Pod）。
 */
import { computed, h, ref, watch } from 'vue'
import {
  NAlert,
  NButton,
  NCheckbox,
  NDataTable,
  NForm,
  NFormItem,
  NInput,
  NModal,
  NSelect,
  NSpace,
  NTag,
  type DataTableColumns
} from 'naive-ui'
import CodeEditor from '@/components/common/CodeEditor.vue'
import { adoptK8sStack, listK8sAdoptCandidates, previewK8sAdoptYAML } from '@/api/k8s'
import { useK8sNamespaces } from '@/composables/useK8sNamespaces'
import type { K8sAdoptCandidate, K8sResourceRef } from '@/types/k8s'
import { toastError, toastSuccess } from '@/utils/feedback'

interface Props {
  show: boolean
  agentId: string
}
const props = defineProps<Props>()
const emit = defineEmits<{
  'update:show': [value: boolean]
  adopted: [stackName: string]
}>()

const SYSTEM_NAMESPACES = new Set(['kube-system', 'kube-public', 'kube-node-lease', 'arkade-system'])
const STACK_NAME_PATTERN = /^[a-z0-9][a-z0-9_-]{0,63}$/

const agentIdRef = computed(() => props.agentId)
const { namespace, namespaceOptions } = useK8sNamespaces(agentIdRef)

const step = ref<1 | 2>(1)
const loading = ref(false)
const previewing = ref(false)
const submitting = ref(false)
const errorText = ref('')

const hideSystemNs = ref(true)
const keyword = ref('')
const candidates = ref<K8sAdoptCandidate[]>([])
const checkedKeys = ref<string[]>([])

const stackName = ref('')
const stackNote = ref('')
const previewYaml = ref('')

function rowKeyOf(item: K8sAdoptCandidate): string {
  return `${item.api_version}|${item.kind}|${item.namespace}|${item.name}`
}

const filteredCandidates = computed(() => {
  const kw = keyword.value.trim().toLowerCase()
  return candidates.value.filter((item) => {
    if (hideSystemNs.value && namespace.value === '' && SYSTEM_NAMESPACES.has(item.namespace)) {
      return false
    }
    if (!kw) return true
    return (
      item.name.toLowerCase().includes(kw) ||
      item.kind.toLowerCase().includes(kw) ||
      item.namespace.toLowerCase().includes(kw) ||
      (item.app_label ?? '').toLowerCase().includes(kw)
    )
  })
})

const selectedItems = computed<K8sAdoptCandidate[]>(() => {
  const keySet = new Set(checkedKeys.value)
  return candidates.value.filter((item) => keySet.has(rowKeyOf(item)))
})

async function loadCandidates(): Promise<void> {
  if (!props.agentId) return
  loading.value = true
  errorText.value = ''
  try {
    candidates.value = await listK8sAdoptCandidates(props.agentId, namespace.value)
  } catch (err) {
    errorText.value = err instanceof Error ? err.message : '扫描集群未纳管资源失败'
  } finally {
    loading.value = false
  }
}

watch(
  () => props.show,
  (show) => {
    if (!show) return
    step.value = 1
    checkedKeys.value = []
    stackName.value = ''
    stackNote.value = ''
    previewYaml.value = ''
    errorText.value = ''
    void loadCandidates()
  }
)

watch(namespace, () => {
  if (props.show && step.value === 1) {
    checkedKeys.value = []
    void loadCandidates()
  }
})

function sanitizeStackName(raw: string): string {
  const normalized = raw.toLowerCase().replace(/[^a-z0-9_-]+/g, '-').replace(/^[^a-z0-9]+/, '').slice(0, 64)
  return normalized
}

function selectByAppGroup(item: K8sAdoptCandidate): void {
  if (!item.app_label) return
  const groupKeys = candidates.value
    .filter((c) => c.namespace === item.namespace && c.app_label === item.app_label)
    .map(rowKeyOf)
  const merged = new Set([...checkedKeys.value, ...groupKeys])
  checkedKeys.value = [...merged]
  if (stackName.value.trim() === '') {
    stackName.value = sanitizeStackName(item.app_label)
  }
}

function kindTagType(kind: string): 'info' | 'success' | 'warning' | 'default' {
  if (kind === 'Deployment' || kind === 'StatefulSet' || kind === 'DaemonSet') return 'info'
  if (kind === 'Service' || kind === 'Ingress') return 'success'
  if (kind === 'Secret' || kind === 'PersistentVolumeClaim') return 'warning'
  return 'default'
}

const columns: DataTableColumns<K8sAdoptCandidate> = [
  { type: 'selection' },
  {
    title: '类型',
    key: 'kind',
    width: 135,
    render: (row) => h(NTag, { size: 'small', type: kindTagType(row.kind), bordered: false }, () => row.kind)
  },
  { title: '资源名称', key: 'name', minWidth: 160 },
  { title: '命名空间', key: 'namespace', width: 120 },
  {
    title: '应用标签',
    key: 'app_label',
    width: 170,
    render: (row) => {
      if (!row.app_label) return '—'
      return h(NSpace, { size: 6, align: 'center' }, () => [
        h('span', row.app_label),
        h(
          NButton,
          { size: 'tiny', quaternary: true, type: 'primary', onClick: () => selectByAppGroup(row) },
          () => '同组全选'
        )
      ])
    }
  },
  {
    title: '摘要',
    key: 'summary',
    minWidth: 150,
    ellipsis: { tooltip: true },
    render: (row) => {
      const parts: string[] = []
      if (row.ready_summary) parts.push(`就绪 ${row.ready_summary}`)
      if (row.images && row.images.length > 0) parts.push(row.images.join(', '))
      return parts.join(' · ') || '—'
    }
  }
]

function buildResourceRefs(): K8sResourceRef[] {
  return selectedItems.value.map((item) => ({
    api_version: item.api_version,
    kind: item.kind,
    namespace: item.namespace,
    name: item.name
  }))
}

async function handleNextStep(): Promise<void> {
  if (selectedItems.value.length === 0) {
    toastError('请先勾选至少一个要接管的资源')
    return
  }
  previewing.value = true
  errorText.value = ''
  try {
    const first = selectedItems.value[0]!
    const res = await previewK8sAdoptYAML(props.agentId, {
      namespace: first.namespace,
      resources: buildResourceRefs()
    })
    previewYaml.value = res.yaml
    if (stackName.value.trim() === '') {
      stackName.value = sanitizeStackName(first.app_label || first.name)
    }
    step.value = 2
  } catch (err) {
    const msg = err instanceof Error ? err.message : '生成 YAML 预览失败'
    errorText.value = msg
    toastError(msg)
  } finally {
    previewing.value = false
  }
}

async function handleConfirmAdopt(): Promise<void> {
  const name = stackName.value.trim()
  if (!STACK_NAME_PATTERN.test(name)) {
    toastError('编排名称需以小写字母或数字开头，仅允许小写字母、数字、下划线和连字符（最多 64 字符）')
    return
  }
  if (previewYaml.value.trim() === '') {
    toastError('YAML 内容不能为空')
    return
  }
  const refs = buildResourceRefs()
  if (refs.length === 0) {
    toastError('已选资源为空，请返回上一步重新选择')
    return
  }

  submitting.value = true
  errorText.value = ''
  try {
    const res = await adoptK8sStack(props.agentId, {
      name,
      namespace: refs[0]!.namespace || namespace.value || 'default',
      content: previewYaml.value,
      note: stackNote.value.trim(),
      resources: refs
    })
    toastSuccess(`已无感接管 ${res.applied?.length ?? refs.length} 个资源为编排「${name}」（v${res.stack.version}）`)
    emit('adopted', name)
    emit('update:show', false)
  } catch (err) {
    const msg = err instanceof Error ? err.message : '接管编排失败'
    errorText.value = msg
    toastError(msg)
  } finally {
    submitting.value = false
  }
}
</script>

<template>
  <n-modal
    :show="props.show"
    preset="card"
    :title="step === 1 ? '接管已有资源为应用编排（1/2 选择资源）' : '接管已有资源为应用编排（2/2 预览并确认）'"
    style="width: 880px; max-width: 96vw"
    @update:show="emit('update:show', $event)"
  >
    <n-alert v-if="errorText" type="error" :bordered="false" style="margin-bottom: 12px">
      {{ errorText }}
    </n-alert>

    <template v-if="step === 1">
      <div class="adopt-toolbar">
        <n-select v-model:value="namespace" :options="namespaceOptions" size="small" style="width: 180px" />
        <n-input v-model:value="keyword" size="small" clearable placeholder="搜索资源名 / 类型 / 应用标签" style="width: 220px" />
        <n-checkbox v-if="namespace === ''" v-model:checked="hideSystemNs">隐藏系统命名空间</n-checkbox>
        <div style="flex: 1" />
        <n-button size="small" :loading="loading" @click="loadCandidates">重新扫描</n-button>
      </div>

      <n-data-table
        v-model:checked-row-keys="checkedKeys"
        :columns="columns"
        :data="filteredCandidates"
        :loading="loading"
        :row-key="rowKeyOf"
        :bordered="false"
        :max-height="380"
        :scroll-x="760"
      />
    </template>

    <template v-else>
      <n-alert type="info" :bordered="false" style="margin-bottom: 12px">
        已自动清洗 uid、resourceVersion、status、clusterIP 等运行时只读字段。确认接管后仅给勾选的 {{ selectedItems.length }} 个资源补打
        <code>arkade.io/stack</code> 标签，<strong>不会重建 Pod、不会中断线上业务</strong>。
      </n-alert>

      <n-form label-placement="top" size="small">
        <div class="adopt-meta-grid">
          <n-form-item label="编排名称" required>
            <n-input v-model:value="stackName" placeholder="例如 my-api（小写字母、数字、-、_）" :disabled="submitting" />
          </n-form-item>
          <n-form-item label="版本备注（可选）">
            <n-input v-model:value="stackNote" placeholder="例如 从集群已有资源无感接管" :disabled="submitting" />
          </n-form-item>
        </div>

        <n-form-item label="清洗后的 manifest.yaml（可微调）">
          <div class="adopt-editor">
            <code-editor v-model="previewYaml" aria-label="接管编排 YAML 预览" :disabled="submitting" :min-height="300" :max-height="440" />
          </div>
        </n-form-item>
      </n-form>
    </template>

    <template #footer>
      <n-space justify="space-between" align="center">
        <span class="adopt-count">
          已选 {{ selectedItems.length }} 个资源
        </span>
        <n-space>
          <n-button v-if="step === 2" size="small" :disabled="submitting" @click="step = 1">上一步</n-button>
          <n-button size="small" :disabled="previewing || submitting" @click="emit('update:show', false)">取消</n-button>
          <n-button
            v-if="step === 1"
            size="small"
            type="primary"
            :loading="previewing"
            :disabled="selectedItems.length === 0"
            @click="handleNextStep"
          >
            下一步：生成 YAML 预览
          </n-button>
          <n-button
            v-else
            size="small"
            type="primary"
            :loading="submitting"
            @click="handleConfirmAdopt"
          >
            确认无感接管
          </n-button>
        </n-space>
      </n-space>
    </template>
  </n-modal>
</template>

<style scoped>
.adopt-toolbar {
  display: flex;
  flex-wrap: wrap;
  align-items: center;
  gap: 10px;
  margin-bottom: 12px;
}

.adopt-meta-grid {
  display: grid;
  grid-template-columns: repeat(auto-fit, minmax(240px, 1fr));
  gap: 0 16px;
}

.adopt-editor {
  width: 100%;
  border: 1px solid var(--arkade-border-color);
  border-radius: 6px;
  overflow: hidden;
}

.adopt-count {
  font-size: 12px;
  color: var(--arkade-text-tertiary);
}
</style>
