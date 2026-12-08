<script setup lang="ts">
/**
 * 上传外部备份包（.tar.gz）恢复 / 新建编排弹窗。
 *
 * 复用在两处：
 * 1. 容器编排列表页（/agents/:id/stacks）：删掉编排后或换到新服务器时，上传本地下载的 .tar.gz
 *    直接新建已纳管编排并还原配置与数据卷；
 * 2. 编排详情页 → 备份管理：为已有编排上传外部备份包，可选择「仅存入历史备份列表」或「立即恢复覆盖」。
 */
import { computed, onUnmounted, ref, watch } from 'vue'
import { NAlert, NButton, NCheckbox, NInput, NModal, NProgress, NSpace } from 'naive-ui'
import {
  BACKUP_IMPORT_MAX_BYTES,
  importStackBackup,
  inferStackNameFromBackupFilename
} from '@/api/stackBackups'
import type { StackBackupImportResponse } from '@/types/stackBackup'
import { formatBytes } from '@/utils/formatSize'
import { toastError, toastSuccess, toastWarning } from '@/utils/feedback'

interface Props {
  show: boolean
  agentId: string
  /** 预设编排名；从详情页打开时传入当前编排名并配合 lockStackName 锁定 */
  stackName?: string
  lockStackName?: boolean
}

const props = withDefaults(defineProps<Props>(), {
  stackName: '',
  lockStackName: false
})

const emit = defineEmits<{
  (e: 'update:show', value: boolean): void
  (e: 'restored', result: StackBackupImportResponse): void
}>()

const fileInputRef = ref<HTMLInputElement | null>(null)
const selectedFile = ref<File | null>(null)
const targetName = ref('')
const restoreNow = ref(true)
const restoreVolumes = ref(true)
const stopBeforeRestore = ref(true)
const overwriteExisting = ref(false)

const uploading = ref(false)
const uploadLoaded = ref(0)
const uploadTotal = ref(0)
const errorText = ref('')
let abortCtrl: AbortController | null = null

const uploadPercent = computed(() => {
  if (uploadTotal.value <= 0) return 0
  return Math.min(100, Math.round((uploadLoaded.value / uploadTotal.value) * 100))
})

const uploadDoneProcessing = computed(
  () => uploading.value && uploadTotal.value > 0 && uploadLoaded.value >= uploadTotal.value
)

const canSubmit = computed(() => {
  if (uploading.value || !selectedFile.value) return false
  if (!targetName.value.trim()) return false
  return true
})

function resetForm(): void {
  selectedFile.value = null
  targetName.value = props.stackName || ''
  restoreNow.value = true
  restoreVolumes.value = true
  stopBeforeRestore.value = true
  // 详情页锁定当前已有编排时，勾选立即恢复默认允许覆盖当前编排；列表页新建默认关闭防误覆盖。
  overwriteExisting.value = props.lockStackName
  uploadLoaded.value = 0
  uploadTotal.value = 0
  errorText.value = ''
  if (fileInputRef.value) {
    fileInputRef.value.value = ''
  }
}

watch(
  () => props.show,
  (open) => {
    if (open) {
      resetForm()
    } else if (abortCtrl) {
      abortCtrl.abort()
      abortCtrl = null
    }
  },
  { immediate: true }
)

onUnmounted(() => {
  if (abortCtrl) {
    abortCtrl.abort()
    abortCtrl = null
  }
})

function pickFile(): void {
  fileInputRef.value?.click()
}

function handleFileChange(event: Event): void {
  const input = event.target as HTMLInputElement
  const file = input.files?.[0] ?? null
  errorText.value = ''
  if (!file) {
    selectedFile.value = null
    return
  }
  const lower = file.name.toLowerCase()
  if (!lower.endsWith('.tar.gz') && !lower.endsWith('.tgz')) {
    selectedFile.value = null
    errorText.value = '请选择从 Arkade 下载的 .tar.gz 编排备份包'
    return
  }
  if (file.size <= 0) {
    selectedFile.value = null
    errorText.value = '备份文件为空，请重新选择'
    return
  }
  if (file.size > BACKUP_IMPORT_MAX_BYTES) {
    selectedFile.value = null
    errorText.value = `备份包大小 ${formatBytes(file.size)} 超过 256 MiB 上限，请在服务器本机目录手工恢复`
    return
  }
  selectedFile.value = file
  if (!props.lockStackName && !targetName.value.trim()) {
    const inferred = inferStackNameFromBackupFilename(file.name)
    if (inferred) {
      targetName.value = inferred
    }
  }
}

function handleCancel(): void {
  if (uploading.value && abortCtrl) {
    abortCtrl.abort()
    return
  }
  emit('update:show', false)
}

async function handleSubmit(): Promise<void> {
  const file = selectedFile.value
  const name = targetName.value.trim()
  if (!file || !name) return

  errorText.value = ''
  uploading.value = true
  uploadLoaded.value = 0
  uploadTotal.value = file.size
  abortCtrl = new AbortController()

  try {
    const res = await importStackBackup(
      props.agentId,
      name,
      file,
      {
        restore_now: props.lockStackName ? restoreNow.value : true,
        restore_volumes: restoreVolumes.value,
        stop_before_restore: stopBeforeRestore.value,
        overwrite_existing: props.lockStackName ? true : overwriteExisting.value,
        confirmation: true
      },
      {
        signal: abortCtrl.signal,
        onProgress: (loaded, total) => {
          uploadLoaded.value = loaded
          uploadTotal.value = total
        }
      }
    )

    emit('update:show', false)
    if (res.warnings && res.warnings.length > 0) {
      toastWarning(`备份已处理：${res.warnings.join('；')}`)
    } else if (!res.restored) {
      toastSuccess(`备份包已导入历史列表（备份 ID：${res.backup.id}）`)
    } else {
      const volText = res.restored_volumes.length > 0 ? `（含 ${res.restored_volumes.length} 个数据卷）` : ''
      const actionText = res.created_stack ? '已恢复并新建编排' : '已恢复编排配置'
      toastSuccess(`${actionText}「${res.name}」${volText}，请核对后手动启动容器`)
    }
    emit('restored', res)
  } catch (err) {
    if (err instanceof DOMException && err.name === 'AbortError') {
      errorText.value = '已取消上传'
    } else {
      const msg = err instanceof Error ? err.message : '上传恢复备份失败'
      errorText.value = msg
      toastError(msg)
    }
  } finally {
    uploading.value = false
    abortCtrl = null
  }
}
</script>

<template>
  <n-modal
    :show="show"
    preset="card"
    :title="lockStackName ? `上传备份包到「${stackName}」` : '从备份包恢复编排'"
    style="max-width: 540px"
    :mask-closable="!uploading"
    :close-on-esc="!uploading"
    @update:show="(v: boolean) => { if (!uploading) emit('update:show', v) }"
  >
    <div class="backup-import">
      <n-alert type="info" :bordered="false">
        上传之前从 Arkade 下载的 <code>.tar.gz</code> 编排备份包（上限 256 MiB）。恢复完成后不会自动启动容器，方便你先核对配置再手动启动。
      </n-alert>

      <div class="backup-import__field">
        <label class="backup-import__label">备份归档文件（.tar.gz）</label>
        <input
          ref="fileInputRef"
          type="file"
          accept=".tar.gz,.tgz,application/gzip"
          style="display: none"
          @change="handleFileChange"
        />
        <div class="backup-import__picker">
          <n-button size="small" :disabled="uploading" @click="pickFile">
            {{ selectedFile ? '重新选择文件' : '选择备份包 (.tar.gz)' }}
          </n-button>
          <span v-if="selectedFile" class="backup-import__file">
            {{ selectedFile.name }}（{{ formatBytes(selectedFile.size) }}）
          </span>
          <span v-else class="backup-import__muted">未选择文件</span>
        </div>
      </div>

      <div class="backup-import__field">
        <label class="backup-import__label">目标编排名称</label>
        <n-input
          v-model:value="targetName"
          size="small"
          :disabled="uploading || lockStackName"
          placeholder="例如 my-blog（选择备份包后会自动按文件名填充）"
        />
        <span v-if="!lockStackName" class="backup-import__muted">
          按原编排名恢复可无缝还原卷数据；若改为新名称，原编排专属数据卷会自动按新名称前缀映射。
        </span>
      </div>

      <div class="backup-import__options">
        <n-checkbox
          v-if="lockStackName"
          v-model:checked="restoreNow"
          :disabled="uploading"
        >
          上传后立即恢复并覆盖当前编排配置（不勾选则仅存入历史备份列表）
        </n-checkbox>

        <template v-if="!lockStackName || restoreNow">
          <n-checkbox v-model:checked="restoreVolumes" :disabled="uploading">
            如果备份包包含数据卷，同时还原数据卷内容
          </n-checkbox>
          <n-checkbox
            v-if="restoreVolumes"
            v-model:checked="stopBeforeRestore"
            class="backup-import__sub"
            :disabled="uploading"
          >
            恢复数据卷前自动停止运行中的容器（建议保持勾选，避免热覆盖损坏数据库）
          </n-checkbox>
          <n-checkbox
            v-if="!lockStackName"
            v-model:checked="overwriteExisting"
            :disabled="uploading"
          >
            若目标服务器上已存在同名编排，允许覆盖其配置
          </n-checkbox>
        </template>
      </div>

      <div v-if="uploading" class="backup-import__progress">
        <n-progress type="line" :percentage="uploadPercent" :processing="uploadDoneProcessing" />
        <span class="backup-import__muted">
          {{
            uploadDoneProcessing
              ? '上传完成，正在服务器校验解包并恢复（含数据卷时可能耗时数分钟）…'
              : `正在上传：${formatBytes(uploadLoaded)} / ${formatBytes(uploadTotal)}`
          }}
        </span>
      </div>

      <n-alert v-if="errorText" type="error" :bordered="false">
        {{ errorText }}
      </n-alert>

      <n-space justify="end" size="small">
        <n-button @click="handleCancel">{{ uploading ? '取消上传' : '取消' }}</n-button>
        <n-button type="primary" :loading="uploading" :disabled="!canSubmit" @click="void handleSubmit()">
          {{ !lockStackName || restoreNow ? '上传并恢复' : '上传到备份列表' }}
        </n-button>
      </n-space>
    </div>
  </n-modal>
</template>

<style scoped>
.backup-import {
  display: flex;
  flex-direction: column;
  gap: 12px;
}
.backup-import__field {
  display: flex;
  flex-direction: column;
  gap: 6px;
}
.backup-import__label {
  font-size: 13px;
  font-weight: 500;
  color: var(--arkade-text-primary);
}
.backup-import__picker {
  display: flex;
  align-items: center;
  gap: 10px;
  flex-wrap: wrap;
}
.backup-import__file {
  font-size: 13px;
  font-family: var(--arkade-font-mono, monospace);
  word-break: break-all;
}
.backup-import__muted {
  font-size: 12px;
  color: var(--arkade-text-tertiary);
}
.backup-import__options {
  display: flex;
  flex-direction: column;
  gap: 8px;
}
.backup-import__sub {
  margin-left: 20px;
}
.backup-import__progress {
  display: flex;
  flex-direction: column;
  gap: 4px;
}
</style>
