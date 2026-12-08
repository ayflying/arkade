<script setup lang="ts">
/**
 * 可复用的存储卷文件浏览器（内嵌版）
 *
 * 用于编排详情「存储卷」页签等需要就地操作卷内文件的场景：
 * 直接复用 `useVolumeFiles`、`useVolumeActions`、`useVolumeDownload`、
 * `useUnsavedGuard` 与既有 `Volume*` 原子组件，保持和独立卷文件页
 * 完全一致的读写、乐观锁（expected_sha256）、2 MiB/4 MiB 大小限制、
 * 取消读取释放并发槽位、以及未保存离开保护语义。
 */
import { computed, onMounted, onUnmounted, ref, watch } from 'vue'
import { NAlert, NButton } from 'naive-ui'
import VolumeToolbar from './VolumeToolbar.vue'
import VolumeEntryTable from './VolumeEntryTable.vue'
import VolumeFileBox from './VolumeFileBox.vue'
import VolumeCreateDialog from './VolumeCreateDialog.vue'
import VolumeRenameDialog from './VolumeRenameDialog.vue'
import { useVolumeFiles } from '@/composables/useVolumeFiles'
import { useVolumeActions } from '@/composables/useVolumeActions'
import { useUnsavedGuard } from '@/composables/useUnsavedGuard'
import { downloadFile, useVolumeDownload } from '@/composables/useVolumeDownload'
import type { VolumeEntry } from '@/types/volumeFile'
import { VOLUME_DIR_MAX_ENTRIES } from '@/types/volumeFile'
import { toastError, toastSuccess } from '@/utils/feedback'

interface Props {
  agentId: string
  volume: string
  online: boolean
}

const props = defineProps<Props>()

/** 当前目录相对路径：内嵌模式下留在组件内部，不污染编排详情页 URL */
const currentPath = ref('')
const agentIdRef = computed<string | null>(() => (props.agentId !== '' ? props.agentId : null))
const volumeRef = computed<string>(() => props.volume)

const store = useVolumeFiles({
  agentId: agentIdRef,
  volume: volumeRef,
  currentPath
})
const actions = useVolumeActions({ store, currentPath })
const { downloadingName, downloadEntry, downloadPath } = useVolumeDownload(
  () => agentIdRef.value,
  () => volumeRef.value,
  () => currentPath.value,
  () => props.online
)

const fileBoxRef = ref<InstanceType<typeof VolumeFileBox> | null>(null)
const uploading = ref(false)

const atEntryLimit = computed(() => store.entries.value.length >= VOLUME_DIR_MAX_ENTRIES)
const showFileBox = computed(
  () =>
    store.fileResult.value !== null ||
    store.fileLoading.value ||
    store.fileError.value !== '' ||
    store.fileTooLarge.value
)

const { confirmLeaveDirty } = useUnsavedGuard({
  isDirty: () => fileBoxRef.value?.isDirty ?? false,
  onLeaveConfirmed: () => {
    store.closeFile()
  }
})

/** 切卷或切服务器时重置路径、关掉旧文件面板并刷新目录 */
watch(
  () => [props.agentId, props.volume] as const,
  () => {
    store.closeFile()
    currentPath.value = ''
    if (props.online && props.agentId !== '' && props.volume !== '') {
      void store.loadEntries()
    }
  }
)

watch(
  () => props.online,
  (online) => {
    if (online && props.agentId !== '' && props.volume !== '') {
      void store.loadEntries()
    }
  }
)

onMounted(() => {
  if (props.online && props.agentId !== '' && props.volume !== '') {
    void store.loadEntries()
  }
})

onUnmounted(() => {
  // 卸载时真正中断在途读取，释放 Agent 侧并发槽位
  store.invalidateFileRequests()
})

async function navigateTo(path: string): Promise<void> {
  const normalized = path
    .split('/')
    .filter((s) => s !== '')
    .join('/')
  if (normalized === currentPath.value) return
  if (!(await confirmLeaveDirty())) return
  store.closeFile()
  currentPath.value = normalized
  if (props.online) {
    void store.loadEntries()
  }
}

async function handleOpen(entry: VolumeEntry): Promise<void> {
  const path = currentPath.value === '' ? entry.name : `${currentPath.value}/${entry.name}`
  if (entry.kind === 'directory') {
    await navigateTo(path)
    return
  }
  if (entry.kind === 'file') {
    if (!(await confirmLeaveDirty())) return
    await store.openFile(path, entry.size)
  }
}

async function closeFile(): Promise<void> {
  if (!(await confirmLeaveDirty())) return
  store.closeFile()
}

async function handleSave(content: string, expectedSha256: string): Promise<void> {
  const savedPath = await store.saveFile(content, expectedSha256)
  if (savedPath === null) {
    toastError(store.fileError.value !== '' ? store.fileError.value : '保存失败')
    return
  }
  // 防竞态：仅当保存完成时仍停留在同一个文件才更新已保存基线
  if (savedPath !== store.openFilePath.value) return
  const result = store.fileResult.value
  if (result !== null) fileBoxRef.value?.markSaved(result)
  toastSuccess('已保存')
}

function handleDownload(): void {
  const path = store.openFilePath.value
  if (path === '' || store.fileTooLarge.value) return
  const name = path.split('/').at(-1) ?? 'download'
  if (store.fileDownloadOnly.value) {
    void downloadPath(path)
    return
  }
  downloadFile(name, store.fileResult.value?.data_base64 ?? '')
}

async function handleUpload(file: File): Promise<void> {
  if (uploading.value) return
  uploading.value = true
  try {
    await store.uploadCreate(file)
    toastSuccess(`已上传 ${file.name}`)
  } catch (err) {
    toastError(err instanceof Error ? err.message : '上传失败')
  } finally {
    uploading.value = false
  }
}

function refresh(): Promise<void> {
  if (!props.online || props.agentId === '' || props.volume === '') return Promise.resolve()
  return store.loadEntries()
}

defineExpose({
  confirmLeaveDirty,
  refresh
})
</script>

<template>
  <div class="vol-browser">
    <n-alert type="warning" :bordered="false" class="vol-browser__notice">
      这里显示的是容器正在读写的<strong>真实数据</strong>，所有写操作<strong>立即生效、无回滚</strong>。
      数据库文件<strong>不能</strong>当普通文本编辑——保存会损坏它，请先停止容器或使用专用工具。
    </n-alert>

    <volume-toolbar
      :volume="volume"
      :path="currentPath"
      :disabled="!online"
      :uploading="uploading"
      @navigate="navigateTo"
      @create="actions.openCreate"
      @upload="handleUpload"
    />

    <div v-if="store.listError.value !== ''" class="vol-browser__error">
      <n-alert type="error" :bordered="false">{{ store.listError.value }}</n-alert>
      <n-button size="small" quaternary @click="store.loadEntries">重试</n-button>
    </div>

    <n-alert v-if="atEntryLimit" type="info" :bordered="false" class="vol-browser__notice">
      当前目录已达 {{ VOLUME_DIR_MAX_ENTRIES }} 项上限。
    </n-alert>

    <volume-file-box
      v-if="showFileBox"
      ref="fileBoxRef"
      :result="store.fileResult.value"
      :loading="store.fileLoading.value"
      :saving="store.fileSaving.value"
      :error-text="store.fileError.value"
      :too-large="store.fileTooLarge.value"
      :download-only="store.fileDownloadOnly.value"
      :file-path="store.openFilePath.value"
      @save="handleSave"
      @download="handleDownload"
      @close="closeFile"
      @retry="store.retryRead"
      @cancel="store.cancelRead"
    />

    <volume-entry-table
      :entries="store.entries.value"
      :loading="store.listLoading.value"
      :disabled="!online || store.listError.value !== ''"
      :downloading-name="downloadingName"
      :busy-name="store.busyName.value"
      @open="handleOpen"
      @download="downloadEntry"
      @rename="actions.openRename"
      @remove="actions.confirmRemove"
    />

    <volume-create-dialog
      :show="actions.createShow.value"
      :kind="actions.createKind.value"
      :loading="actions.creating.value"
      :error-text="actions.createError.value"
      @update:show="actions.createShow.value = $event"
      @submit="actions.submitCreate"
    />
    <volume-rename-dialog
      :show="actions.renameShow.value"
      :initial-name="actions.renameTarget.value?.name ?? ''"
      :loading="actions.renaming.value"
      :error-text="actions.renameError.value"
      @update:show="actions.renameShow.value = $event"
      @submit="actions.submitRename"
    />
  </div>
</template>

<style scoped>
.vol-browser {
  display: flex;
  flex-direction: column;
  gap: 10px;
}

.vol-browser__notice {
  font-size: 13px;
  line-height: 1.7;
}

.vol-browser__error {
  display: flex;
  align-items: center;
  gap: 8px;
}

.vol-browser__error :deep(.n-alert) {
  flex: 1;
}
</style>
