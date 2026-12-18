<script setup lang="ts">
/**
 * K8s Pod 容器交互式 PTY 终端抽屉（@xterm/xterm + 独立 /agent/terminal WebSocket 隧道）。
 * 抽屉关闭或组件卸载时必然断开 WebSocket 并销毁终端，绝不泄漏会话。
 */
import { computed, nextTick, onBeforeUnmount, ref, watch } from 'vue'
import { NAlert, NButton, NDrawer, NDrawerContent, NSelect, NSpace, NTag } from 'naive-ui'
import { Terminal } from '@xterm/xterm'
import { FitAddon } from '@xterm/addon-fit'
import '@xterm/xterm/css/xterm.css'
import { k8sPodTerminalWsUrl } from '@/api/k8s'
import type { K8sPodSummary } from '@/types/k8s'

interface Props {
  show: boolean
  agentId: string
  pod: K8sPodSummary | null
}

const props = defineProps<Props>()
const emit = defineEmits<{ (e: 'update:show', v: boolean): void }>()

const SHELL_OPTIONS = [
  { label: '/bin/sh（通用）', value: '/bin/sh' },
  { label: '/bin/bash', value: '/bin/bash' },
  { label: '/bin/ash（Alpine）', value: '/bin/ash' }
]

const container = ref('')
const shell = ref('/bin/sh')
const status = ref<'idle' | 'connecting' | 'connected' | 'closed'>('idle')
const errorText = ref('')
const hostRef = ref<HTMLElement | null>(null)

let term: Terminal | null = null
let fitAddon: FitAddon | null = null
let ws: WebSocket | null = null
const encoder = new TextEncoder()
const decoder = new TextDecoder()

const containerOptions = computed(() =>
  (props.pod?.containers ?? []).map((c) => ({ label: c.name, value: c.name }))
)

const statusMeta = computed(() => {
  switch (status.value) {
    case 'connecting': return { label: '连接中', type: 'info' as const }
    case 'connected': return { label: '已连接', type: 'success' as const }
    case 'closed': return { label: '已断开', type: 'warning' as const }
    default: return { label: '未连接', type: 'default' as const }
  }
})

function disconnect(): void {
  if (ws) {
    try { ws.close() } catch { /* ignore */ }
    ws = null
  }
  if (status.value === 'connected' || status.value === 'connecting') {
    status.value = 'closed'
  }
}

function disposeTerminal(): void {
  disconnect()
  if (term) {
    term.dispose()
    term = null
  }
  fitAddon = null
}

function ensureTerminal(): void {
  if (term || !hostRef.value) return
  term = new Terminal({
    cursorBlink: true,
    fontSize: 13,
    fontFamily: 'ui-monospace, SFMono-Regular, Menlo, Monaco, Consolas, monospace',
    scrollback: 2000,
    theme: { background: '#0f172a', foreground: '#e2e8f0', cursor: '#38bdf8' }
  })
  fitAddon = new FitAddon()
  term.loadAddon(fitAddon)
  term.open(hostRef.value)
  fitAddon.fit()
  term.onData((data) => {
    if (ws && ws.readyState === WebSocket.OPEN) {
      ws.send(encoder.encode(data))
    }
  })
  term.onResize(({ cols, rows }) => {
    if (ws && ws.readyState === WebSocket.OPEN) {
      ws.send(JSON.stringify({ type: 'resize', cols, rows }))
    }
  })
}

async function connect(): Promise<void> {
  if (!props.pod || !props.agentId) return
  disconnect()
  errorText.value = ''
  await nextTick()
  ensureTerminal()
  fitAddon?.fit()
  term?.clear()

  const cols = term?.cols ?? 80
  const rows = term?.rows ?? 24
  const url = k8sPodTerminalWsUrl(props.agentId, props.pod.namespace, props.pod.name, {
    container: container.value || undefined,
    shell: shell.value,
    cols,
    rows
  })

  status.value = 'connecting'
  const socket = new WebSocket(url)
  socket.binaryType = 'arraybuffer'
  ws = socket

  socket.onopen = () => {
    status.value = 'connected'
    term?.focus()
  }
  socket.onmessage = (ev) => {
    if (ev.data instanceof ArrayBuffer) {
      term?.write(decoder.decode(ev.data, { stream: true }))
      return
    }
    if (typeof ev.data === 'string') {
      try {
        const ctrl = JSON.parse(ev.data) as { type?: string; message?: string }
        if (ctrl.type === 'error' && ctrl.message) {
          errorText.value = ctrl.message
          term?.writeln(`\r\n[错误] ${ctrl.message}`)
          return
        }
        if (ctrl.type === 'exit') {
          term?.writeln('\r\n[终端会话已退出]')
          disconnect()
          return
        }
      } catch {
        term?.write(ev.data)
      }
    }
  }
  socket.onerror = () => {
    errorText.value = '终端 WebSocket 连接异常，请确认当前账户具有集群管理权限且 Pod 正在运行'
  }
  socket.onclose = () => {
    if (ws === socket) {
      ws = null
      status.value = 'closed'
    }
  }
}

watch(
  () => [props.show, props.pod?.namespace, props.pod?.name] as const,
  ([show]) => {
    if (show && props.pod) {
      container.value = props.pod.containers[0]?.name ?? ''
      void connect()
    } else {
      disposeTerminal()
    }
  }
)

onBeforeUnmount(() => {
  disposeTerminal()
})
</script>

<template>
  <n-drawer :show="show" :width="900" placement="right" @update:show="(v: boolean) => emit('update:show', v)">
    <n-drawer-content :title="pod ? `Pod 终端：${pod.namespace} / ${pod.name}` : 'Pod 终端'" closable>
      <n-space align="center" style="margin-bottom: 12px" wrap>
        <n-select
          v-if="containerOptions.length > 0"
          v-model:value="container"
          :options="containerOptions"
          size="small"
          style="width: 180px"
        />
        <n-select v-model:value="shell" :options="SHELL_OPTIONS" size="small" style="width: 160px" />
        <n-button size="small" type="primary" @click="connect">重新连接</n-button>
        <n-button size="small" :disabled="status !== 'connected'" @click="disconnect">断开</n-button>
        <n-tag size="small" :type="statusMeta.type" :bordered="false">{{ statusMeta.label }}</n-tag>
      </n-space>

      <n-alert v-if="errorText" type="error" :bordered="false" style="margin-bottom: 10px">{{ errorText }}</n-alert>
      <div ref="hostRef" class="k8s-terminal-host" />
    </n-drawer-content>
  </n-drawer>
</template>

<style scoped>
.k8s-terminal-host {
  width: 100%;
  height: calc(100vh - 180px);
  min-height: 420px;
  padding: 8px;
  border-radius: 6px;
  background: #0f172a;
  box-sizing: border-box;
}
</style>
