<script setup lang="ts">
/**
 * 编排定时备份策略配置卡片（P3-6）。
 *
 * 与 Agent 侧 BACKUP_MAX_KEEP 自动保留裁剪联动：Hub 按 Cron 到期触发 compose.backup，
 * 无需用户手工值守；提供常用 Cron 快捷预设并展示上次执行状态与下次触发时间。
 */
import { onMounted, ref, watch } from 'vue'
import { NAlert, NButton, NCheckbox, NInput, NSpace, NSwitch, NTag } from 'naive-ui'
import {
  deleteStackBackupSchedule,
  getStackBackupSchedule,
  saveStackBackupSchedule
} from '@/api/stackBackups'
import type { StackBackupSchedule } from '@/types/stackBackup'
import { formatAbsoluteTime } from '@/utils/formatTime'
import { toastError, toastSuccess } from '@/utils/feedback'

const props = defineProps<{
  agentId: string
  stackName: string
}>()

const loading = ref(false)
const saving = ref(false)
const schedule = ref<StackBackupSchedule | null>(null)
const enabled = ref(false)
const cronExpr = ref('0 3 * * *')
const includeVolumes = ref(false)
const error = ref('')

const presets = [
  { label: '每天 03:00', expr: '0 3 * * *' },
  { label: '每 6 小时', expr: '0 */6 * * *' },
  { label: '每周日 04:00', expr: '0 4 * * 0' }
]

async function load(): Promise<void> {
  if (!props.agentId || !props.stackName) return
  loading.value = true
  error.value = ''
  try {
    const res = await getStackBackupSchedule(props.agentId, props.stackName)
    schedule.value = res
    enabled.value = res.enabled
    cronExpr.value = res.cron_expr || '0 3 * * *'
    includeVolumes.value = res.include_volumes
  } catch (e) {
    error.value = e instanceof Error ? e.message : '加载定时备份策略失败'
  } finally {
    loading.value = false
  }
}

async function handleSave(): Promise<void> {
  if (!cronExpr.value.trim()) {
    toastError('请填写 5 段 Cron 表达式（分 时 日 月 周）')
    return
  }
  saving.value = true
  try {
    const saved = await saveStackBackupSchedule(props.agentId, props.stackName, {
      enabled: enabled.value,
      cron_expr: cronExpr.value.trim(),
      include_volumes: includeVolumes.value
    })
    schedule.value = saved
    toastSuccess(saved.enabled ? '定时备份策略已启用并保存' : '定时备份策略已保存（当前暂停）')
  } catch (e) {
    toastError(e instanceof Error ? e.message : '保存定时备份策略失败')
  } finally {
    saving.value = false
  }
}

async function handleClear(): Promise<void> {
  saving.value = true
  try {
    await deleteStackBackupSchedule(props.agentId, props.stackName)
    schedule.value = {
      configured: false,
      enabled: false,
      cron_expr: '0 3 * * *',
      include_volumes: false,
      last_run_at: 0,
      last_status: '',
      next_run_at: 0,
      updated_at: 0
    }
    enabled.value = false
    cronExpr.value = '0 3 * * *'
    includeVolumes.value = false
    toastSuccess('定时备份策略已移除')
  } catch (e) {
    toastError(e instanceof Error ? e.message : '移除定时备份策略失败')
  } finally {
    saving.value = false
  }
}

onMounted(() => { void load() })
watch(() => [props.agentId, props.stackName], () => { void load() })
</script>

<template>
  <div class="sched-card">
    <div class="sched-card__head">
      <div class="sched-card__title">
        <strong>定时备份计划</strong>
        <n-tag v-if="schedule?.configured" size="small" :type="schedule.enabled ? 'success' : 'default'" :bordered="false">
          {{ schedule.enabled ? '已启用' : '已暂停' }}
        </n-tag>
        <n-tag v-else size="small" :bordered="false">未配置</n-tag>
      </div>
      <n-switch v-model:value="enabled" :disabled="loading || saving" />
    </div>

    <n-alert v-if="error" type="warning" :bordered="false" style="margin-bottom: 10px">{{ error }}</n-alert>

    <n-space vertical size="small">
      <div class="sched-card__row">
        <n-input
          v-model:value="cronExpr"
          size="small"
          style="max-width: 240px"
          placeholder="例如 0 3 * * *（分 时 日 月 周）"
          :disabled="loading || saving"
        />
        <n-space size="small">
          <n-button
            v-for="p in presets"
            :key="p.expr"
            size="tiny"
            quaternary
            :disabled="loading || saving"
            @click="cronExpr = p.expr"
          >
            {{ p.label }}
          </n-button>
        </n-space>
      </div>

      <n-space align="center" justify="space-between" wrap>
        <n-checkbox v-model:checked="includeVolumes" :disabled="loading || saving">
          同时打包数据卷（按 Agent 保留上限自动清理旧备份）
        </n-checkbox>
        <n-space size="small">
          <n-button
            v-if="schedule?.configured"
            size="small"
            quaternary
            :disabled="loading || saving"
            @click="void handleClear()"
          >
            移除计划
          </n-button>
          <n-button size="small" type="primary" :loading="saving" :disabled="loading" @click="void handleSave()">
            保存计划
          </n-button>
        </n-space>
      </n-space>

      <div v-if="schedule?.configured" class="sched-card__meta">
        <span v-if="schedule.enabled && schedule.next_run_at > 0">
          下次执行：{{ formatAbsoluteTime(schedule.next_run_at) }}
        </span>
        <span v-if="schedule.last_run_at > 0">
          上次执行：{{ formatAbsoluteTime(schedule.last_run_at) }}（{{ schedule.last_status === 'succeeded' ? '成功' : '失败' }}）
        </span>
        <span v-if="schedule.last_error" class="sched-card__err">{{ schedule.last_error }}</span>
      </div>
    </n-space>
  </div>
</template>

<style scoped>
.sched-card {
  padding: 12px 14px;
  border: 1px solid var(--arkade-border-color);
  border-radius: 6px;
  margin-bottom: 14px;
  background: var(--arkade-surface-subtle, transparent);
}
.sched-card__head {
  display: flex;
  align-items: center;
  justify-content: space-between;
  margin-bottom: 10px;
}
.sched-card__title {
  display: flex;
  align-items: center;
  gap: 8px;
}
.sched-card__row {
  display: flex;
  align-items: center;
  gap: 10px;
  flex-wrap: wrap;
}
.sched-card__meta {
  display: flex;
  gap: 16px;
  flex-wrap: wrap;
  font-size: 12px;
  color: var(--arkade-text-tertiary);
}
.sched-card__err {
  color: var(--n-error-color, #d03050);
}
</style>
