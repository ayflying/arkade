<script setup lang="ts">
/**
 * 集群节点标签管理弹窗：
 * - 自动区分系统保留标签（kubernetes.io/*、k3s.io/* 等只读展示，防止误删破坏集群调度）
 *   与用户自定义标签（可增删改，例如 gpu=true、role=db）。
 */
import { computed, ref, watch } from 'vue'
import { NButton, NInput, NModal, NSpace, NTag } from 'naive-ui'
import { updateK8sNodeLabels } from '@/api/k8s'
import type { K8sNodeInfo } from '@/types/k8s'
import { toastError, toastSuccess } from '@/utils/feedback'

interface Props {
  show: boolean
  agentId: string
  node: K8sNodeInfo | null
}
const props = defineProps<Props>()
const emit = defineEmits<{
  'update:show': [value: boolean]
  saved: []
}>()

interface LabelRow {
  key: string
  value: string
}

const saving = ref(false)
const customRows = ref<LabelRow[]>([])
const initialCustomKeys = ref<string[]>([])

function isSystemLabelKey(key: string): boolean {
  return (
    key.startsWith('kubernetes.io/') ||
    key.startsWith('beta.kubernetes.io/') ||
    key.startsWith('node-role.kubernetes.io/') ||
    key.startsWith('node.kubernetes.io/') ||
    key.startsWith('k3s.io/') ||
    key.startsWith('feature.node.kubernetes.io/')
  )
}

const systemLabels = computed<LabelRow[]>(() => {
  const labels = props.node?.labels ?? {}
  return Object.keys(labels)
    .filter(isSystemLabelKey)
    .sort()
    .map((key) => ({ key, value: labels[key] ?? '' }))
})

watch(
  () => [props.show, props.node] as const,
  ([show, node]) => {
    if (!show || !node) return
    const labels = node.labels ?? {}
    const custom = Object.keys(labels)
      .filter((k) => !isSystemLabelKey(k))
      .sort()
      .map((key) => ({ key, value: labels[key] ?? '' }))
    customRows.value = custom.length > 0 ? custom : [{ key: '', value: '' }]
    initialCustomKeys.value = custom.map((r) => r.key)
  },
  { immediate: true }
)

function addRow(): void {
  customRows.value.push({ key: '', value: '' })
}

function removeRow(index: number): void {
  customRows.value.splice(index, 1)
}

async function handleSave(): Promise<void> {
  if (!props.node || saving.value) return
  const patch: Record<string, string | null> = {}
  const keptKeys = new Set<string>()
  const orig = props.node.labels ?? {}

  for (const row of customRows.value) {
    const k = row.key.trim()
    const v = row.value.trim()
    if (!k && !v) continue
    if (!k) {
      toastError('标签键不能为空')
      return
    }
    if (isSystemLabelKey(k)) {
      toastError(`禁止修改系统保留标签：${k}`)
      return
    }
    keptKeys.add(k)
    if (orig[k] !== v) {
      patch[k] = v
    }
  }
  for (const oldKey of initialCustomKeys.value) {
    if (!keptKeys.has(oldKey)) {
      patch[oldKey] = null
    }
  }

  if (Object.keys(patch).length === 0) {
    emit('update:show', false)
    return
  }

  saving.value = true
  try {
    await updateK8sNodeLabels(props.agentId, props.node.name, patch)
    toastSuccess(`节点「${props.node.name}」标签已更新`)
    emit('saved')
    emit('update:show', false)
  } catch (err) {
    toastError(err instanceof Error ? err.message : '更新节点标签失败')
  } finally {
    saving.value = false
  }
}
</script>

<template>
  <n-modal
    :show="props.show"
    preset="card"
    :title="props.node ? `节点标签管理 · ${props.node.name}` : '节点标签管理'"
    style="width: 620px; max-width: 94vw"
    @update:show="emit('update:show', $event)"
  >
    <div class="label-section">
      <div class="label-section__head">
        <span class="label-section__title">自定义调度标签（可编辑）</span>
        <n-button size="tiny" secondary @click="addRow">添加标签</n-button>
      </div>
      <div class="label-rows">
        <div v-for="(row, idx) in customRows" :key="idx" class="label-row">
          <n-input v-model:value="row.key" size="small" placeholder="键，例如 gpu 或 role" :disabled="saving" />
          <span class="label-row__eq">=</span>
          <n-input v-model:value="row.value" size="small" placeholder="值，例如 true 或 db" :disabled="saving" />
          <n-button size="small" quaternary type="error" :disabled="saving" @click="removeRow(idx)">删除</n-button>
        </div>
        <div v-if="customRows.length === 0" class="label-empty">暂无自定义标签，可点击右上角「添加标签」。</div>
      </div>
    </div>

    <div v-if="systemLabels.length > 0" class="label-section label-section--sys">
      <div class="label-section__title">系统内置标签（只读）</div>
      <n-space size="small" wrap style="margin-top: 8px">
        <n-tag v-for="item in systemLabels" :key="item.key" size="small" :bordered="false">
          {{ item.key }}{{ item.value ? `=${item.value}` : '' }}
        </n-tag>
      </n-space>
    </div>

    <template #footer>
      <n-space justify="end">
        <n-button size="small" :disabled="saving" @click="emit('update:show', false)">取消</n-button>
        <n-button size="small" type="primary" :loading="saving" @click="handleSave">保存标签</n-button>
      </n-space>
    </template>
  </n-modal>
</template>

<style scoped>
.label-section + .label-section {
  margin-top: 16px;
}

.label-section__head {
  display: flex;
  align-items: center;
  justify-content: space-between;
  margin-bottom: 10px;
}

.label-section__title {
  font-size: 13px;
  font-weight: 600;
  color: var(--arkade-text-primary);
}

.label-rows {
  display: flex;
  flex-direction: column;
  gap: 8px;
}

.label-row {
  display: grid;
  grid-template-columns: 1fr auto 1fr auto;
  align-items: center;
  gap: 8px;
}

.label-row__eq {
  color: var(--arkade-text-tertiary);
  font-family: var(--arkade-mono-font);
}

.label-empty {
  font-size: 12px;
  color: var(--arkade-text-tertiary);
  padding: 6px 0;
}

.label-section--sys {
  padding-top: 12px;
  border-top: 1px solid var(--arkade-border-color);
}
</style>
