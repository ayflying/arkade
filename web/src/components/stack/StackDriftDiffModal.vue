<script setup lang="ts">
/**
 * 编排配置漂移 Diff 对比与显式解决弹窗。
 *
 * 严格遵循「绝不自动合并」原则：
 *   - 仅展示 Hub 当前版本与服务器实时落盘文件的行级 Diff 及 .env 键级差异；
 *   - 由管理员明确二选一：「以服务器为准同步到 Hub」或「以 Hub 为准下发覆盖服务器」。
 */
import { ref, watch } from 'vue'
import { NAlert, NButton, NModal, NSpin, NTag } from 'naive-ui'
import StackDiffViewer from './StackDiffViewer.vue'
import { getStackDriftDiff, resolveStackDrift } from '@/api/stackRevisions'
import type { DriftDiffResponse, DriftResolveStrategy } from '@/types/stackRevision'
import { confirmAction } from '@/utils/confirm'
import { toastError, toastSuccess } from '@/utils/feedback'

const props = defineProps<{
  show: boolean
  agentId: string
  stackName: string
  online: boolean
}>()

const emit = defineEmits<{
  'update:show': [value: boolean]
  resolved: []
}>()

const loading = ref(false)
const resolving = ref(false)
const error = ref('')
const data = ref<DriftDiffResponse | null>(null)

async function load(): Promise<void> {
  if (!props.show || !props.agentId || !props.stackName) return
  if (!props.online) {
    error.value = '服务器离线，无法读取线上配置进行对比。'
    data.value = null
    return
  }
  loading.value = true
  error.value = ''
  try {
    data.value = await getStackDriftDiff(props.agentId, props.stackName)
  } catch (err) {
    error.value = err instanceof Error ? err.message : '拉取漂移对比失败'
  } finally {
    loading.value = false
  }
}

async function handleResolve(strategy: DriftResolveStrategy): Promise<void> {
  if (!data.value) return
  const title = strategy === 'adopt_live' ? '以服务器为准同步到 Hub' : '以 Hub 为准覆盖服务器'
  const content = strategy === 'adopt_live'
    ? '将用服务器当前的 compose.yml 与 .env 更新 Hub 记录（生成新版本），不重启容器。确认执行吗？'
    : '将用 Hub 当前配置覆盖服务器上的文件并执行 compose up，可能重建容器。确认执行吗？'
  const ok = await confirmAction({
    title,
    content,
    positiveText: '确认执行',
    negativeText: '取消',
    danger: strategy === 'push_hub'
  })
  if (!ok) return

  resolving.value = true
  try {
    const res = await resolveStackDrift(props.agentId, props.stackName, strategy, data.value.hub_version)
    toastSuccess(strategy === 'adopt_live'
      ? `已同步服务器配置到 Hub（当前版本 v${res.version}）`
      : `已将 Hub 配置 v${res.version} 下发并同步到服务器`)
    emit('resolved')
    emit('update:show', false)
  } catch (err) {
    toastError(err instanceof Error ? err.message : '解决漂移失败')
  } finally {
    resolving.value = false
  }
}

watch(() => props.show, (visible) => {
  if (visible) void load()
})
</script>

<template>
  <n-modal
    :show="show"
    preset="card"
    :title="`配置漂移对比 · ${stackName}`"
    style="max-width: 860px; width: 94vw"
    :mask-closable="!resolving"
    @update:show="(v: boolean) => emit('update:show', v)"
  >
    <div class="drift-modal">
      <n-spin v-if="loading" size="small" />
      <n-alert v-else-if="error" type="error" :bordered="false">
        {{ error }} <n-button size="tiny" @click="load">重试</n-button>
      </n-alert>
      <template v-else-if="data">
        <div class="drift-modal__summary">
          <n-tag :type="data.in_sync ? 'success' : 'warning'" :bordered="false">
            {{ data.in_sync ? '两端配置一致' : (data.live_exists ? '存在配置漂移' : '服务器尚未落盘') }}
          </n-tag>
          <span class="drift-modal__meta">Hub 版本：v{{ data.hub_version }}</span>
          <n-button size="tiny" :loading="loading" @click="load">重新对比</n-button>
        </div>

        <stack-diff-viewer
          :compose-diff="data.compose_diff"
          :env-diff="data.env_diff"
          :old-label="`Hub v${data.hub_version}`"
          new-label="服务器当前文件"
        />

        <div v-if="!data.in_sync" class="drift-modal__actions">
          <n-button
            size="small"
            :disabled="!data.live_exists || resolving"
            :loading="resolving"
            @click="handleResolve('adopt_live')"
          >
            以服务器为准同步到 Hub
          </n-button>
          <n-button
            size="small"
            type="primary"
            :disabled="resolving"
            :loading="resolving"
            @click="handleResolve('push_hub')"
          >
            以 Hub 为准覆盖服务器并部署
          </n-button>
        </div>
      </template>
    </div>
  </n-modal>
</template>

<style scoped>
.drift-modal { display: flex; flex-direction: column; gap: 14px; }
.drift-modal__summary { display: flex; align-items: center; gap: 10px; flex-wrap: wrap; }
.drift-modal__meta { font-size: 13px; color: var(--arkade-text-tertiary); }
.drift-modal__actions { display: flex; justify-content: flex-end; gap: 10px; flex-wrap: wrap; padding-top: 8px; border-top: 1px solid var(--arkade-border-color); }
</style>
