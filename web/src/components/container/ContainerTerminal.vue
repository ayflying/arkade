<script setup lang="ts">
/**
 * 容器交互式 PTY 终端（基于 @xterm/xterm + 独立 WebSocket 通道）
 *
 * 与「控制台」（一次性 container.exec）的区别：
 * - 真正分配 PTY，支持 cd / export 上下文保持、Tab 补全、Ctrl+C、vim / top 等全屏交互程序；
 * - 远程 Agent 走独立的 /agent/terminal 反向隧道，不占用控制信令队列；
 * - 组件卸载或切换容器时必定关闭 WebSocket 并销毁 xterm 实例，防止孤儿连接与内存泄漏。
 */
import { computed, nextTick, onBeforeUnmount, onMounted, ref, watch } from 'vue'
import { NAlert, NButton, NInput, NSelect, NSpace, NTag, NTooltip } from 'naive-ui'
import { Terminal } from '@xterm/xterm'
import { FitAddon } from '@xterm/addon-fit'
import '@xterm/xterm/css/xterm.css'
import { containerTerminalWsUrl } from '@/api/containers'
import type { Agent } from '@/types/agent'
import { CAP_CONTAINER_TERMINAL, capabilityBlockReason } from '@/utils/agentCapabilities'

interface Props {
  agentId: string
  containerId: string
  agent: Agent | undefined
  state: string
  /** 当前页签是否可见；切换回本页签时自动重新适配窗口行列数 */
  active: boolean
}

const props = defineProps<Props>()

const SHELL_OPTIONS = [
  { label: '/bin/sh（最通用）', value: '/bin/sh' },
  { label: '/bin/bash', value: '/bin/bash' },
  { label: '/bin/ash（Alpine/BusyBox）', value: '/bin/ash' },
  { label: '/bin/dash', value: '/bin/dash' }
]

const shell = ref('/bin/sh')
const user = ref('')
const workdir = ref('')

type ConnStatus = 'idle' | 'connecting' | 'connected' | 'closed'
const status = ref<ConnStatus>('idle')
const errorText = ref('')

const hostRef = ref<HTMLElement | null>(null)
let term: Terminal | null = null
let fitAddon: FitAddon | null = null
let ws: WebSocket | null = null
let resizeObserver: ResizeObserver | null = null
const encoder = new TextEncoder()
const decoder = new TextDecoder()

const isRunning = computed(() => props.state.trim().toLowerCase() === 'running')

const blockReason = computed<string | null>(() => {
  const capReason = capabilityBlockReason(props.agent, CAP_CONTAINER_TERMINAL, '交互式终端')
  if (capReason !== null) return capReason
  if (!isRunning.value) return '容器未在运行中，无法打开交互式终端'
  return null
})

const statusLabel = computed(() => {
  switch (status.value) {
    case 'connecting':
      return { text: '连接中', type: 'info' as const }
    case 'connected':
      return { text: '已连接', type: 'success' as const }
    case 'closed':
      return { text: '已断开', type: 'warning' as const }
    default:
      return { text: '未连接', type: 'default' as const }
  }
})

function ensureTerminal(): void {
  if (term !== null || hostRef.value === null) return
  term = new Terminal({
    cursorBlink: true,
    fontSize: 13,
    fontFamily: 'ui-monospace, SFMono-Regular, Menlo, Monaco, Consolas, monospace',
    scrollback: 2000,
    theme: {
      background: '#0f172a',
      foreground: '#e2e8f0',
      cursor: '#38bdf8'
    }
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
    sendResize(cols, rows)
  })

  if (typeof ResizeObserver !== 'undefined') {
    resizeObserver = new ResizeObserver(() => {
      if (props.active && fitAddon) {
        try {
          fitAddon.fit()
        } catch {
          // 容器尺寸尚未稳定时忽略
        }
      }
    })
    resizeObserver.observe(hostRef.value)
  }
}

function sendResize(cols: number, rows: number): void {
  if (!ws || ws.readyState !== WebSocket.OPEN) return
  ws.send(JSON.stringify({ type: 'resize', cols, rows }))
}

function closeSocket(silent = false): void {
  const current = ws
  ws = null
  if (current) {
    current.onopen = null
    current.onmessage = null
    current.onerror = null
    current.onclose = null
    if (current.readyState === WebSocket.OPEN || current.readyState === WebSocket.CONNECTING) {
      current.close(1000, 'client disconnect')
    }
  }
  if (!silent && status.value !== 'idle') {
    status.value = 'closed'
  }
}

function connect(): void {
  if (blockReason.value !== null || !props.agentId || !props.containerId) return
  closeSocket(true)
  errorText.value = ''
  ensureTerminal()
  if (fitAddon) {
    try {
      fitAddon.fit()
    } catch {
      // ignore
    }
  }

  const cols = term?.cols ?? 80
  const rows = term?.rows ?? 24
  const url = containerTerminalWsUrl(props.agentId, props.containerId, {
    shell: shell.value,
    user: user.value,
    workdir: workdir.value,
    cols,
    rows
  })

  status.value = 'connecting'
  term?.writeln(`\x1b[90m[Arkade] 正在连接交互终端 (${shell.value})...\x1b[0m`)

  const sock = new WebSocket(url)
  sock.binaryType = 'arraybuffer'
  ws = sock

  sock.onopen = () => {
    if (ws !== sock) return
    status.value = 'connected'
    if (term) {
      sendResize(term.cols, term.rows)
      term.focus()
    }
  }

  sock.onmessage = (ev) => {
    if (ws !== sock || !term) return
    if (ev.data instanceof ArrayBuffer) {
      term.write(new Uint8Array(ev.data))
      return
    }
    if (typeof ev.data === 'string') {
      try {
        const frame = JSON.parse(ev.data) as { type?: string; message?: string }
        if (frame.type === 'exit') {
          term.writeln('\r\n\x1b[90m[Arkade] 容器终端进程已退出。\x1b[0m')
          closeSocket()
          return
        }
        if (frame.type === 'error') {
          const msg = frame.message || '终端连接异常中断'
          errorText.value = msg
          term.writeln(`\r\n\x1b[31m[Arkade] ${msg}\x1b[0m`)
          closeSocket()
          return
        }
      } catch {
        term.write(ev.data)
      }
      return
    }
    if (ev.data instanceof Blob) {
      void ev.data.arrayBuffer().then((buf) => {
        if (ws === sock && term) term.write(decoder.decode(buf))
      })
    }
  }

  sock.onerror = () => {
    if (ws !== sock) return
    errorText.value = '终端 WebSocket 连接失败，请确认具备该服务器管理权限且容器正在运行'
  }

  sock.onclose = () => {
    if (ws !== sock) return
    ws = null
    if (status.value === 'connecting' && errorText.value === '') {
      errorText.value = '终端握手未建立，请确认目标容器支持所选 Shell 且当前账号具备 manage 权限'
    }
    status.value = 'closed'
    term?.writeln('\r\n\x1b[90m[Arkade] 连接已关闭。\x1b[0m')
  }
}

function disconnect(): void {
  closeSocket()
  term?.writeln('\r\n\x1b[90m[Arkade] 已主动断开终端连接。\x1b[0m')
}

function clearScreen(): void {
  term?.clear()
}

onMounted(() => {
  ensureTerminal()
})

watch(
  () => props.active,
  (isActive) => {
    if (isActive) {
      void nextTick(() => {
        ensureTerminal()
        try {
          fitAddon?.fit()
        } catch {
          // ignore
        }
      })
    }
  }
)

watch(
  () => [props.agentId, props.containerId] as const,
  () => {
    closeSocket(true)
    status.value = 'idle'
    errorText.value = ''
    term?.reset()
  }
)

onBeforeUnmount(() => {
  closeSocket(true)
  resizeObserver?.disconnect()
  resizeObserver = null
  term?.dispose()
  term = null
  fitAddon = null
})
</script>

<template>
  <div class="pty-panel">
    <div class="pty-panel__toolbar">
      <n-space align="center" :size="8" wrap>
        <n-select
          v-model:value="shell"
          size="small"
          style="width: 190px"
          :options="SHELL_OPTIONS"
          :disabled="status === 'connecting' || status === 'connected'"
        />
        <n-input
          v-model:value="user"
          size="small"
          style="width: 120px"
          placeholder="用户（可选）"
          :disabled="status === 'connecting' || status === 'connected'"
        />
        <n-input
          v-model:value="workdir"
          size="small"
          style="width: 160px"
          placeholder="工作目录（可选）"
          :disabled="status === 'connecting' || status === 'connected'"
        />

        <n-tooltip :disabled="blockReason === null" trigger="hover">
          <template #trigger>
            <n-button
              v-if="status !== 'connected' && status !== 'connecting'"
              size="small"
              type="primary"
              :disabled="blockReason !== null"
              @click="connect"
            >
              连接终端
            </n-button>
          </template>
          {{ blockReason }}
        </n-tooltip>

        <n-button
          v-if="status === 'connected' || status === 'connecting'"
          size="small"
          type="warning"
          secondary
          @click="disconnect"
        >
          断开
        </n-button>

        <n-button size="small" secondary @click="clearScreen">清屏</n-button>
        <n-tag size="small" :type="statusLabel.type" :bordered="false">
          {{ statusLabel.text }}
        </n-tag>
      </n-space>
    </div>

    <n-alert v-if="blockReason !== null" type="warning" :bordered="false">
      {{ blockReason }}
    </n-alert>

    <n-alert v-if="errorText !== ''" type="error" :bordered="false">
      {{ errorText }}
    </n-alert>

    <div ref="hostRef" class="pty-panel__viewport" />

    <div class="pty-panel__foot">
      独立流式 PTY 通道（与控制面信令隔离），单次会话最长 30 分钟；仅审计会话开启，不记录按键与输出内容。
    </div>
  </div>
</template>

<style scoped>
.pty-panel {
  display: flex;
  flex-direction: column;
  gap: 10px;
}

.pty-panel__toolbar {
  display: flex;
  align-items: center;
  justify-content: space-between;
  flex-wrap: wrap;
  gap: 8px;
}

.pty-panel__viewport {
  height: 460px;
  padding: 8px;
  background: #0f172a;
  border-radius: 8px;
  border: 1px solid var(--arkade-border-color);
  overflow: hidden;
}

.pty-panel__foot {
  font-size: 12px;
  color: var(--arkade-text-tertiary);
}
</style>
