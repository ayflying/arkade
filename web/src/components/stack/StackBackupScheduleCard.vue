<script setup lang="ts">
/**
 * 编排定时备份策略配置卡片。
 *
 * 交互设计：
 * - 默认提供直观的频率与时间选择器（每天 / 每周 / 每月 / 每隔几小时），自动生成 5 段 Cron；
 * - 保留「自定义 Cron」模式以兼容复杂表达式与历史配置；
 * - 任意调整后实时向 Hub 查询按服务器本地时区推算的未来 5 次执行时间，避免填错或时区误解。
 */
import { computed, onMounted, onUnmounted, reactive, ref, watch } from 'vue'
import {
  NAlert,
  NButton,
  NCheckbox,
  NInput,
  NRadioButton,
  NRadioGroup,
  NSelect,
  NSpace,
  NSwitch,
  NTag
} from 'naive-ui'
import {
  deleteStackBackupSchedule,
  getStackBackupSchedule,
  previewStackBackupSchedule,
  saveStackBackupSchedule
} from '@/api/stackBackups'
import type { StackBackupSchedule, StackBackupSchedulePreview } from '@/types/stackBackup'
import {
  buildCronFromState,
  defaultScheduleFormState,
  describeScheduleState,
  formatUnixInOffset,
  INTERVAL_HOUR_OPTIONS,
  parseCronToState,
  type ScheduleMode,
  WEEKDAY_OPTIONS
} from '@/utils/backupScheduleCron'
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
const includeVolumes = ref(false)
const error = ref('')

const form = reactive(defaultScheduleFormState())

// 执行时间预览状态（以后端 Hub 服务器时区计算结果为准）
const previewLoading = ref(false)
const preview = ref<StackBackupSchedulePreview | null>(null)
const previewFetchError = ref('')
let previewTimer: ReturnType<typeof setTimeout> | null = null
let previewSeq = 0

const hourOptions = Array.from({ length: 24 }, (_, i) => ({
  label: `${String(i).padStart(2, '0')} 时`,
  value: i
}))

const minuteOptions = Array.from({ length: 60 }, (_, i) => ({
  label: `${String(i).padStart(2, '0')} 分`,
  value: i
}))

const monthDayOptions = Array.from({ length: 31 }, (_, i) => ({
  label: `每月 ${i + 1} 日`,
  value: i + 1
}))

const intervalOptions = INTERVAL_HOUR_OPTIONS.map((h) => ({
  label: h === 1 ? '每 1 小时' : `每 ${h} 小时`,
  value: h
}))

const computedCron = computed(() => buildCronFromState(form))
const ruleSummary = computed(() => describeScheduleState(form))

const serverTimezoneLabel = computed(
  () => preview.value?.server_timezone || schedule.value?.server_timezone || ''
)

const serverOffsetSeconds = computed(() => {
  if (preview.value && typeof preview.value.server_offset_seconds === 'number') {
    return preview.value.server_offset_seconds
  }
  if (schedule.value && typeof schedule.value.server_offset_seconds === 'number') {
    return schedule.value.server_offset_seconds
  }
  return -new Date().getTimezoneOffset() * 60
})

const canSave = computed(() => {
  if (loading.value || saving.value) return false
  if (!computedCron.value.trim()) return false
  if (preview.value && !preview.value.valid) return false
  return true
})

function applyFormFromCron(expr: string): void {
  const parsed = parseCronToState(expr)
  form.mode = parsed.mode
  form.hour = parsed.hour
  form.minute = parsed.minute
  form.weekdays = parsed.weekdays
  form.monthDay = parsed.monthDay
  form.intervalHours = parsed.intervalHours
  form.customCron = parsed.customCron
}

function handleModeChange(nextMode: ScheduleMode): void {
  if (nextMode === 'custom') {
    // 切到自定义模式时带入当前可视化表达式，方便在此基础上微调。
    form.customCron = buildCronFromState(form)
  }
  form.mode = nextMode
}

function toggleWeekday(day: number): void {
  const exists = form.weekdays.includes(day)
  if (exists) {
    // 至少保留一天，避免出现空星期列表
    if (form.weekdays.length <= 1) return
    form.weekdays = form.weekdays.filter((d) => d !== day)
  } else {
    form.weekdays = [...form.weekdays, day]
  }
}

async function fetchPreview(expr: string): Promise<void> {
  if (!props.agentId || !props.stackName) return
  const trimmed = expr.trim()
  if (!trimmed) {
    preview.value = {
      valid: false,
      error: '请输入 5 段 Cron 表达式（分 时 日 月 周）',
      cron_expr: '',
      server_timezone: serverTimezoneLabel.value,
      server_offset_seconds: serverOffsetSeconds.value,
      upcoming_runs: []
    }
    previewFetchError.value = ''
    return
  }
  const seq = ++previewSeq
  previewLoading.value = true
  previewFetchError.value = ''
  try {
    const res = await previewStackBackupSchedule(props.agentId, props.stackName, trimmed, 5)
    if (seq !== previewSeq) return
    preview.value = res
  } catch (e) {
    if (seq !== previewSeq) return
    previewFetchError.value = e instanceof Error ? e.message : '预览执行时间失败'
  } finally {
    if (seq === previewSeq) {
      previewLoading.value = false
    }
  }
}

function schedulePreview(immediate = false): void {
  if (previewTimer) {
    clearTimeout(previewTimer)
    previewTimer = null
  }
  const expr = computedCron.value
  if (immediate) {
    void fetchPreview(expr)
    return
  }
  previewTimer = setTimeout(() => {
    void fetchPreview(expr)
  }, 220)
}

async function load(): Promise<void> {
  if (!props.agentId || !props.stackName) return
  loading.value = true
  error.value = ''
  try {
    const res = await getStackBackupSchedule(props.agentId, props.stackName)
    schedule.value = res
    enabled.value = res.enabled
    includeVolumes.value = res.include_volumes
    applyFormFromCron(res.cron_expr || '0 3 * * *')
    schedulePreview(true)
  } catch (e) {
    error.value = e instanceof Error ? e.message : '加载定时备份策略失败'
  } finally {
    loading.value = false
  }
}

async function handleSave(): Promise<void> {
  const expr = computedCron.value.trim()
  if (!expr) {
    toastError('请配置备份执行时间')
    return
  }
  saving.value = true
  try {
    const saved = await saveStackBackupSchedule(props.agentId, props.stackName, {
      enabled: enabled.value,
      cron_expr: expr,
      include_volumes: includeVolumes.value
    })
    schedule.value = saved
    toastSuccess(saved.enabled ? '定时备份策略已启用并保存' : '定时备份策略已保存（当前暂停）')
    schedulePreview(true)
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
      updated_at: 0,
      server_timezone: schedule.value?.server_timezone,
      server_offset_seconds: schedule.value?.server_offset_seconds
    }
    enabled.value = false
    includeVolumes.value = false
    applyFormFromCron('0 3 * * *')
    schedulePreview(true)
    toastSuccess('定时备份策略已移除')
  } catch (e) {
    toastError(e instanceof Error ? e.message : '移除定时备份策略失败')
  } finally {
    saving.value = false
  }
}

watch(computedCron, () => {
  if (!loading.value) {
    schedulePreview(false)
  }
})

onMounted(() => { void load() })
watch(() => [props.agentId, props.stackName], () => { void load() })
onUnmounted(() => {
  if (previewTimer) clearTimeout(previewTimer)
})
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
        <n-tag v-if="serverTimezoneLabel" size="small" :bordered="false" type="info">
          服务器时区：{{ serverTimezoneLabel }}
        </n-tag>
      </div>
      <n-switch v-model:value="enabled" :disabled="loading || saving" />
    </div>

    <n-alert v-if="error" type="warning" :bordered="false" style="margin-bottom: 10px">{{ error }}</n-alert>

    <n-space vertical size="small">
      <!-- 频率模式切换 -->
      <div class="sched-card__row">
        <span class="sched-card__label">执行频率</span>
        <n-radio-group
          :value="form.mode"
          size="small"
          :disabled="loading || saving"
          @update:value="(v: ScheduleMode) => handleModeChange(v)"
        >
          <n-radio-button value="daily">每天</n-radio-button>
          <n-radio-button value="weekly">每周</n-radio-button>
          <n-radio-button value="monthly">每月</n-radio-button>
          <n-radio-button value="interval">每隔几小时</n-radio-button>
          <n-radio-button value="custom">自定义 Cron</n-radio-button>
        </n-radio-group>
      </div>

      <!-- 不同模式下的可视化时间选择控件 -->
      <div class="sched-card__row">
        <span class="sched-card__label">执行时间</span>

        <template v-if="form.mode === 'daily'">
          <n-select
            v-model:value="form.hour"
            size="small"
            style="width: 96px"
            :options="hourOptions"
            :disabled="loading || saving"
          />
          <n-select
            v-model:value="form.minute"
            size="small"
            style="width: 96px"
            :options="minuteOptions"
            :disabled="loading || saving"
          />
        </template>

        <template v-else-if="form.mode === 'weekly'">
          <div class="sched-card__weekdays">
            <n-button
              v-for="w in WEEKDAY_OPTIONS"
              :key="w.value"
              size="tiny"
              :type="form.weekdays.includes(w.value) ? 'primary' : 'default'"
              :secondary="form.weekdays.includes(w.value)"
              :disabled="loading || saving"
              @click="toggleWeekday(w.value)"
            >
              {{ w.label }}
            </n-button>
          </div>
          <n-select
            v-model:value="form.hour"
            size="small"
            style="width: 96px"
            :options="hourOptions"
            :disabled="loading || saving"
          />
          <n-select
            v-model:value="form.minute"
            size="small"
            style="width: 96px"
            :options="minuteOptions"
            :disabled="loading || saving"
          />
        </template>

        <template v-else-if="form.mode === 'monthly'">
          <n-select
            v-model:value="form.monthDay"
            size="small"
            style="width: 118px"
            :options="monthDayOptions"
            :disabled="loading || saving"
          />
          <n-select
            v-model:value="form.hour"
            size="small"
            style="width: 96px"
            :options="hourOptions"
            :disabled="loading || saving"
          />
          <n-select
            v-model:value="form.minute"
            size="small"
            style="width: 96px"
            :options="minuteOptions"
            :disabled="loading || saving"
          />
          <span v-if="form.monthDay > 28" class="sched-card__hint">
            提示：没有 {{ form.monthDay }} 日的月份将自动跳过
          </span>
        </template>

        <template v-else-if="form.mode === 'interval'">
          <n-select
            v-model:value="form.intervalHours"
            size="small"
            style="width: 112px"
            :options="intervalOptions"
            :disabled="loading || saving"
          />
          <span class="sched-card__hint">的第</span>
          <n-select
            v-model:value="form.minute"
            size="small"
            style="width: 96px"
            :options="minuteOptions"
            :disabled="loading || saving"
          />
        </template>

        <template v-else>
          <n-input
            v-model:value="form.customCron"
            size="small"
            style="max-width: 260px"
            placeholder="例如 0 3 * * *（分 时 日 月 周）"
            :disabled="loading || saving"
          />
          <span class="sched-card__hint">5 段格式：分 时 日 月 周</span>
        </template>
      </div>

      <!-- 规则摘要 + 未来执行时间预览 -->
      <div class="sched-card__preview">
        <div class="sched-card__preview-head">
          <span class="sched-card__summary">{{ ruleSummary }}</span>
          <code class="sched-card__cron">{{ computedCron || '—' }}</code>
        </div>

        <div v-if="previewFetchError" class="sched-card__err">
          {{ previewFetchError }}
        </div>
        <div v-else-if="preview && !preview.valid" class="sched-card__err">
          表达式有误：{{ preview.error || '格式不合法' }}
        </div>
        <div v-else class="sched-card__runs">
          <span class="sched-card__runs-label">
            {{ previewLoading ? '正在计算预计执行时间…' : '预计接下来 5 次执行：' }}
          </span>
          <div v-if="preview && preview.upcoming_runs.length > 0" class="sched-card__run-list">
            <n-tag
              v-for="(ts, idx) in preview.upcoming_runs"
              :key="ts"
              size="tiny"
              :bordered="false"
              :type="idx === 0 ? 'success' : 'default'"
            >
              {{ formatUnixInOffset(ts, serverOffsetSeconds) }}
            </n-tag>
          </div>
        </div>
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
          <n-button size="small" type="primary" :loading="saving" :disabled="!canSave" @click="void handleSave()">
            保存计划
          </n-button>
        </n-space>
      </n-space>

      <div v-if="schedule?.configured" class="sched-card__meta">
        <span v-if="schedule.enabled && schedule.next_run_at > 0">
          已生效下次执行：{{ formatUnixInOffset(schedule.next_run_at, serverOffsetSeconds) }}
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
  gap: 8px;
  flex-wrap: wrap;
  margin-bottom: 10px;
}
.sched-card__title {
  display: flex;
  align-items: center;
  gap: 8px;
  flex-wrap: wrap;
}
.sched-card__row {
  display: flex;
  align-items: center;
  gap: 8px;
  flex-wrap: wrap;
}
.sched-card__label {
  font-size: 12px;
  color: var(--arkade-text-tertiary);
  min-width: 56px;
}
.sched-card__weekdays {
  display: flex;
  align-items: center;
  gap: 4px;
  flex-wrap: wrap;
}
.sched-card__hint {
  font-size: 12px;
  color: var(--arkade-text-tertiary);
}
.sched-card__preview {
  padding: 8px 10px;
  border-radius: 6px;
  background: var(--arkade-surface-bg-subtle, rgba(128, 128, 128, 0.06));
  border: 1px dashed var(--arkade-border-color);
  display: flex;
  flex-direction: column;
  gap: 6px;
}
.sched-card__preview-head {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 8px;
  flex-wrap: wrap;
}
.sched-card__summary {
  font-size: 13px;
  font-weight: 500;
  color: var(--arkade-text-primary);
}
.sched-card__cron {
  font-family: var(--arkade-font-mono, monospace);
  font-size: 12px;
  padding: 1px 6px;
  border-radius: 4px;
  background: var(--arkade-border-color);
}
.sched-card__runs {
  display: flex;
  flex-direction: column;
  gap: 6px;
}
.sched-card__runs-label {
  font-size: 12px;
  color: var(--arkade-text-tertiary);
}
.sched-card__run-list {
  display: flex;
  gap: 6px;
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
  font-size: 12px;
  color: var(--n-error-color, #d03050);
}
</style>
