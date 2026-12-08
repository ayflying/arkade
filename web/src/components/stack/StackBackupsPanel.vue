<script setup lang="ts">
/**
 * 编排历史备份管理面板。
 *
 * 展示 Agent 本机保留的历史备份，支持：
 *   - 刷新与浏览每份备份的时间、体积、包含文件与数据卷；
 *   - 流式下载完整 .tar.gz 备份归档（含 .env，后端要求管理权限）；
 *   - 从历史备份安全恢复编排配置与可选数据卷（强制二次确认，恢复数据卷时可选自动停服）；
 *   - 删除过期历史备份。
 */
import { computed, h, onMounted, ref, watch } from 'vue'
import {
  NAlert,
  NButton,
  NCheckbox,
  NDataTable,
  NEmpty,
  NModal,
  NSpace,
  NTag,
  NTooltip,
  type DataTableColumns
} from 'naive-ui'
import {
  deleteStackBackup,
  listStackBackups,
  restoreStackBackup,
  stackBackupDownloadUrl
} from '@/api/stackBackups'
import type { StackBackupImportResponse, StackBackupRecord } from '@/types/stackBackup'
import StackBackupScheduleCard from './StackBackupScheduleCard.vue'
import StackBackupImportModal from './StackBackupImportModal.vue'
import { useCurrentAgent } from '@/composables/useCurrentAgent'
import { CAP_COMPOSE_BACKUP_IMPORT, capabilityBlockReason } from '@/utils/agentCapabilities'
import { formatAbsoluteTime, formatRelativeTime } from '@/utils/formatTime'
import { formatBytes } from '@/utils/formatSize'
import { confirmAction } from '@/utils/confirm'
import { toastError, toastSuccess, toastWarning } from '@/utils/feedback'

const props = defineProps<{
  agentId: string
  stackName: string
  online: boolean
}>()

const emit = defineEmits<{ changed: [] }>()

const loading = ref(false)
const error = ref('')
const backups = ref<StackBackupRecord[]>([])
const busyId = ref('')

const { agent } = useCurrentAgent()
const importBlockReason = computed(() =>
  capabilityBlockReason(agent.value, CAP_COMPOSE_BACKUP_IMPORT, '上传备份包')
)
const importModalOpen = ref(false)

function handleImported(res: StackBackupImportResponse): void {
  if (res.restored) {
    emit('changed')
  }
  void load()
}

// 恢复弹窗状态
const restoreModalOpen = ref(false)
const restoreTarget = ref<StackBackupRecord | null>(null)
const restoreVolumes = ref(false)
const stopBeforeRestore = ref(true)
const restoring = ref(false)

async function load(): Promise<void> {
  if (!props.agentId || !props.stackName) return
  if (!props.online) {
    error.value = '服务器离线，无法读取本机历史备份。'
    backups.value = []
    return
  }
  loading.value = true
  error.value = ''
  try {
    const res = await listStackBackups(props.agentId, props.stackName)
    backups.value = res.backups
  } catch (err) {
    error.value = err instanceof Error ? err.message : '加载备份列表失败'
  } finally {
    loading.value = false
  }
}

function openRestore(row: StackBackupRecord): void {
  restoreTarget.value = row
  restoreVolumes.value = false
  stopBeforeRestore.value = true
  restoreModalOpen.value = true
}

function triggerDownload(row: StackBackupRecord): void {
  const url = stackBackupDownloadUrl(props.agentId, props.stackName, row.id)
  const link = document.createElement('a')
  link.href = url
  link.download = `${props.stackName}-${row.id}.tar.gz`
  link.rel = 'noopener'
  document.body.appendChild(link)
  link.click()
  document.body.removeChild(link)
}

async function confirmRestore(): Promise<void> {
  const target = restoreTarget.value
  if (!target) return
  restoring.value = true
  try {
    const res = await restoreStackBackup(props.agentId, props.stackName, target.id, {
      restore_volumes: restoreVolumes.value && target.volumes.length > 0,
      stop_before_restore: stopBeforeRestore.value,
      confirmation: true
    })
    restoreModalOpen.value = false
    if (res.warnings && res.warnings.length > 0) {
      toastWarning(`备份 ${target.id} 已恢复：${res.warnings.join('；')}`)
    } else {
      const volText = res.restored_volumes.length > 0
        ? `（含 ${res.restored_volumes.length} 个数据卷）`
        : ''
      toastSuccess(`已从备份 ${target.id} 恢复编排配置${volText}`)
    }
    emit('changed')
    await load()
  } catch (err) {
    toastError(err instanceof Error ? err.message : '恢复备份失败')
  } finally {
    restoring.value = false
  }
}

async function handleDelete(row: StackBackupRecord): Promise<void> {
  const ok = await confirmAction({
    title: '删除历史备份',
    content: `确定永久删除备份「${row.id}」（${formatBytes(row.size_bytes)}）吗？此操作不可撤销。`,
    positiveText: '删除',
    negativeText: '取消',
    danger: true
  })
  if (!ok) return
  busyId.value = row.id
  try {
    await deleteStackBackup(props.agentId, props.stackName, row.id)
    toastSuccess(`已删除备份 ${row.id}`)
    await load()
  } catch (err) {
    toastError(err instanceof Error ? err.message : '删除备份失败')
  } finally {
    busyId.value = ''
  }
}

const columns: DataTableColumns<StackBackupRecord> = [
  {
    title: '备份标识',
    key: 'id',
    minWidth: 170,
    render: (row) => h('div', { class: 'backup-id' }, [
      h('span', { class: 'backup-id__code' }, row.id),
      row.volume_failed
        ? h(NTag, { size: 'tiny', type: 'warning', bordered: false }, () => '卷备份不完整')
        : null
    ])
  },
  {
    title: '备份时间',
    key: 'created_at',
    minWidth: 165,
    render: (row) => h('div', { title: formatAbsoluteTime(row.created_at) }, [
      h('div', formatAbsoluteTime(row.created_at)),
      h('div', { class: 'backup-muted' }, formatRelativeTime(row.created_at))
    ])
  },
  {
    title: '体积',
    key: 'size_bytes',
    width: 100,
    render: (row) => formatBytes(row.size_bytes)
  },
  {
    title: '包含内容',
    key: 'contents',
    minWidth: 200,
    render: (row) => {
      const tags = [
        h(NTag, { size: 'small', bordered: false }, () => `${row.files.length} 个文件`)
      ]
      if (row.has_env) {
        tags.push(h(NTag, { size: 'small', type: 'info', bordered: false }, () => '.env'))
      }
      if (row.volumes.length > 0) {
        tags.push(
          h(NTag, { size: 'small', type: 'success', bordered: false }, () => `${row.volumes.length} 个数据卷`)
        )
      }
      return h(NSpace, { size: 6, wrap: true }, () => tags)
    }
  },
  {
    title: '操作',
    key: 'actions',
    width: 220,
    render: (row) => h(NSpace, { size: 8 }, () => [
      h(
        NButton,
        {
          size: 'tiny',
          disabled: !props.online || busyId.value === row.id,
          onClick: () => triggerDownload(row)
        },
        () => '下载'
      ),
      h(
        NButton,
        {
          size: 'tiny',
          type: 'primary',
          secondary: true,
          disabled: !props.online || busyId.value === row.id,
          onClick: () => openRestore(row)
        },
        () => '恢复'
      ),
      h(
        NButton,
        {
          size: 'tiny',
          type: 'error',
          tertiary: true,
          loading: busyId.value === row.id,
          disabled: !props.online,
          onClick: () => void handleDelete(row)
        },
        () => '删除'
      )
    ])
  }
]

onMounted(() => { void load() })
watch(() => [props.agentId, props.stackName, props.online], () => { void load() })
</script>

<template>
  <div class="stack-backups">
    <stack-backup-schedule-card :agent-id="agentId" :stack-name="stackName" />
    <div class="stack-backups__toolbar">
      <span class="stack-backups__hint">
        历史备份保存在服务器本机（默认自动保留最近 10 份，可通过 Agent 环境变量 BACKUP_MAX_KEEP 调整）。
      </span>
      <n-space size="small">
        <n-tooltip :disabled="!importBlockReason">
          <template #trigger>
            <n-button size="small" :disabled="!online || importBlockReason !== null" @click="importModalOpen = true">
              上传备份包
            </n-button>
          </template>
          {{ importBlockReason }}
        </n-tooltip>
        <n-button size="small" :loading="loading" :disabled="!online" @click="load">刷新备份</n-button>
      </n-space>
    </div>

    <n-alert v-if="error" type="warning" :bordered="false">{{ error }}</n-alert>

    <n-data-table
      v-if="backups.length > 0 || loading"
      :columns="columns"
      :data="backups"
      :loading="loading"
      :row-key="(row: StackBackupRecord) => row.id"
      size="small"
    />
    <n-empty
      v-else-if="!error"
      description="暂无历史备份，可在上方操作区点击「备份」创建。"
    />

    <n-modal
      v-model:show="restoreModalOpen"
      preset="card"
      title="从历史备份恢复编排"
      style="max-width: 520px"
      :mask-closable="!restoring"
    >
      <div v-if="restoreTarget" class="restore-modal">
        <n-alert type="warning" :bordered="false">
          将使用备份 <strong>{{ restoreTarget.id }}</strong> 覆盖服务器上的 compose.yml{{ restoreTarget.has_env ? ' 与 .env' : '' }}，并同步更新 Hub 记录。恢复配置不会自动重建容器，请在核对后手动执行启动或重建。
        </n-alert>

        <div v-if="restoreTarget.volumes.length > 0" class="restore-modal__volumes">
          <n-checkbox v-model:checked="restoreVolumes">
            同时恢复 {{ restoreTarget.volumes.length }} 个数据卷（{{ restoreTarget.volumes.join('、') }}）
          </n-checkbox>
          <n-checkbox
            v-if="restoreVolumes"
            v-model:checked="stopBeforeRestore"
            class="restore-modal__subcheck"
          >
            恢复数据卷前自动停止运行中的容器（强烈建议，避免热覆盖损坏数据库）
          </n-checkbox>
          <n-alert v-if="restoreVolumes" type="error" :bordered="false">
            数据卷恢复会直接覆盖卷内现有文件且不可撤销；若不勾选自动停服且容器仍在运行，Agent 将拒绝本次卷恢复。
          </n-alert>
        </div>

        <div class="restore-modal__footer">
          <n-button :disabled="restoring" @click="restoreModalOpen = false">取消</n-button>
          <n-button type="primary" :loading="restoring" @click="confirmRestore">确认恢复</n-button>
        </div>
      </div>
    </n-modal>
    <stack-backup-import-modal
      v-model:show="importModalOpen"
      :agent-id="agentId"
      :stack-name="stackName"
      :lock-stack-name="true"
      @restored="handleImported"
    />
  </div>
</template>

<style scoped>
.stack-backups { display: flex; flex-direction: column; gap: 12px; }
.stack-backups__toolbar { display: flex; align-items: center; justify-content: space-between; gap: 12px; flex-wrap: wrap; }
.stack-backups__hint { font-size: 13px; color: var(--arkade-text-tertiary); }
.backup-id { display: flex; align-items: center; gap: 6px; flex-wrap: wrap; }
.backup-id__code { font-family: var(--arkade-font-mono); font-size: 13px; }
.backup-muted { font-size: 12px; color: var(--arkade-text-tertiary); }
.restore-modal { display: flex; flex-direction: column; gap: 12px; }
.restore-modal__volumes { display: flex; flex-direction: column; gap: 8px; }
.restore-modal__subcheck { margin-left: 20px; }
.restore-modal__footer { display: flex; justify-content: flex-end; gap: 8px; margin-top: 8px; }
</style>
