<script setup lang="ts">
/**
 * K8s Pod 容器日志查看抽屉（支持多容器切换、历史崩溃日志 previous、时间戳与行数选择）。
 */
import { computed, ref, watch } from 'vue'
import { NAlert, NButton, NDrawer, NDrawerContent, NSelect, NSpace, NSpin, NSwitch } from 'naive-ui'
import { getK8sPodLogs } from '@/api/k8s'
import type { K8sPodSummary } from '@/types/k8s'
import { toastError } from '@/utils/feedback'

interface Props {
  show: boolean
  agentId: string
  pod: K8sPodSummary | null
}

const props = defineProps<Props>()
const emit = defineEmits<{ (e: 'update:show', v: boolean): void }>()

const container = ref('')
const tail = ref(200)
const previous = ref(false)
const timestamps = ref(false)
const loading = ref(false)
const lines = ref<string[]>([])
const truncated = ref(false)
const errorText = ref('')

const containerOptions = computed(() =>
  (props.pod?.containers ?? []).map((c) => ({ label: c.name, value: c.name }))
)
const tailOptions = [
  { label: '最近 100 行', value: 100 },
  { label: '最近 200 行', value: 200 },
  { label: '最近 500 行', value: 500 },
  { label: '最近 2000 行', value: 2000 }
]

async function fetchLogs(): Promise<void> {
  if (!props.pod || !props.agentId) return
  loading.value = true
  errorText.value = ''
  try {
    const res = await getK8sPodLogs(props.agentId, props.pod.namespace, props.pod.name, {
      container: container.value || undefined,
      tail: tail.value,
      previous: previous.value,
      timestamps: timestamps.value
    })
    lines.value = res.lines ?? []
    truncated.value = Boolean(res.truncated)
  } catch (err) {
    lines.value = []
    errorText.value = err instanceof Error ? err.message : '拉取日志失败'
    toastError(errorText.value)
  } finally {
    loading.value = false
  }
}

watch(
  () => [props.show, props.pod?.namespace, props.pod?.name] as const,
  ([show]) => {
    if (show && props.pod) {
      container.value = props.pod.containers[0]?.name ?? ''
      previous.value = false
      void fetchLogs()
    }
  }
)
</script>

<template>
  <n-drawer :show="show" :width="860" placement="right" @update:show="(v: boolean) => emit('update:show', v)">
    <n-drawer-content :title="pod ? `Pod 日志：${pod.namespace} / ${pod.name}` : 'Pod 日志'" closable>
      <n-space align="center" style="margin-bottom: 12px" wrap>
        <n-select
          v-if="containerOptions.length > 0"
          v-model:value="container"
          :options="containerOptions"
          size="small"
          style="width: 180px"
          @update:value="fetchLogs"
        />
        <n-select v-model:value="tail" :options="tailOptions" size="small" style="width: 130px" @update:value="fetchLogs" />
        <n-space align="center" size="small">
          <span style="font-size: 12px">上次崩溃日志</span>
          <n-switch v-model:value="previous" size="small" @update:value="fetchLogs" />
        </n-space>
        <n-space align="center" size="small">
          <span style="font-size: 12px">时间戳</span>
          <n-switch v-model:value="timestamps" size="small" @update:value="fetchLogs" />
        </n-space>
        <n-button size="small" :loading="loading" @click="fetchLogs">刷新</n-button>
      </n-space>

      <n-alert v-if="errorText" type="error" :bordered="false" style="margin-bottom: 10px">{{ errorText }}</n-alert>
      <n-alert v-if="truncated" type="warning" :bordered="false" style="margin-bottom: 10px">
        日志已达到 2 MiB 上限，仅展示末尾内容。
      </n-alert>

      <n-spin :show="loading">
        <pre class="k8s-log-pre">{{ lines.length > 0 ? lines.join('\n') : '（暂无日志输出）' }}</pre>
      </n-spin>
    </n-drawer-content>
  </n-drawer>
</template>

<style scoped>
.k8s-log-pre {
  margin: 0;
  padding: 12px;
  min-height: 420px;
  max-height: calc(100vh - 180px);
  overflow: auto;
  border-radius: 6px;
  background: #0f172a;
  color: #e2e8f0;
  font-family: var(--arkade-mono-font, monospace);
  font-size: 12px;
  line-height: 1.55;
  white-space: pre-wrap;
  word-break: break-all;
}
</style>
