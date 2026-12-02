<script setup lang="ts">
/**
 * 容器网络接入与断开管理卡片
 *
 * 在容器详情「概览」页展示已接入的网络，允许运维人员按需将容器热接入指定网络
 * （可选别名与静态 IPv4），或将容器从现有网络断开。
 *
 * host / none 等特殊网络模式不支持挂载自定义桥接网络，界面会给出明确提示而非盲目提交。
 */
import { computed, onMounted, ref, watch } from 'vue'
import { NButton, NInput, NPopconfirm, NSelect, NSpace, NTag, NTooltip } from 'naive-ui'
import { connectNetwork, disconnectNetwork, listNetworks } from '@/api/resources'
import { ApiError } from '@/types/api'
import type { Agent } from '@/types/agent'
import type { ContainerNetwork } from '@/types/container'
import type { NetworkInfo } from '@/types/resource'
import {
  CAP_NETWORK_CONNECT,
  CAP_NETWORK_DISCONNECT,
  capabilityBlockReason
} from '@/utils/agentCapabilities'
import { toastError, toastSuccess } from '@/utils/feedback'

interface Props {
  agentId: string
  containerId: string
  agent: Agent | undefined
  networks: ContainerNetwork[]
  networkMode: string
  disabled?: boolean
}

const props = withDefaults(defineProps<Props>(), {
  disabled: false
})

const emit = defineEmits<{
  changed: []
}>()

const allNetworks = ref<NetworkInfo[]>([])
const loadingNetworks = ref(false)
const submitting = ref(false)
const disconnectingName = ref('')

const selectedNetworkId = ref<string | null>(null)
const aliasText = ref('')
const ipv4Text = ref('')

const isRestrictedMode = computed(() => {
  const mode = props.networkMode.trim().toLowerCase()
  return mode === 'host' || mode === 'none' || mode.startsWith('container:')
})

const connectBlockReason = computed<string | null>(() => {
  if (isRestrictedMode.value) {
    return `当前网络模式为 ${props.networkMode}，不支持动态接入自定义网络`
  }
  return capabilityBlockReason(props.agent, CAP_NETWORK_CONNECT, '容器接入网络')
})

const disconnectBlockReason = computed<string | null>(() => {
  if (isRestrictedMode.value) {
    return `当前网络模式为 ${props.networkMode}，不支持动态断开网络`
  }
  return capabilityBlockReason(props.agent, CAP_NETWORK_DISCONNECT, '容器断开网络')
})

const attachedNames = computed(() => new Set(props.networks.map((n) => n.name)))

const availableNetworkOptions = computed(() =>
  allNetworks.value
    .filter((n) => {
      const driver = (n.driver || '').toLowerCase()
      if (driver === 'host' || driver === 'null') return false
      return !attachedNames.value.has(n.name)
    })
    .map((n) => ({
      label: n.scope ? `${n.name} (${n.driver} · ${n.scope})` : `${n.name} (${n.driver})`,
      value: n.id || n.name
    }))
)

async function loadNetworks(): Promise<void> {
  if (!props.agentId || connectBlockReason.value !== null) {
    allNetworks.value = []
    return
  }
  loadingNetworks.value = true
  try {
    const res = await listNetworks(props.agentId)
    allNetworks.value = res.networks ?? []
  } catch {
    // 读取可选网络列表失败不阻塞详情页主视图
    allNetworks.value = []
  } finally {
    loadingNetworks.value = false
  }
}

function resolveNetworkTarget(name: string): string {
  const found = allNetworks.value.find((n) => n.name === name)
  return found?.id || name
}

async function handleConnect(): Promise<void> {
  if (!selectedNetworkId.value || connectBlockReason.value !== null) return
  const aliases = aliasText.value
    .split(',')
    .map((s) => s.trim())
    .filter((s) => s !== '')
  const ipv4 = ipv4Text.value.trim()
  submitting.value = true
  try {
    await connectNetwork(props.agentId, selectedNetworkId.value, {
      container_id: props.containerId,
      aliases: aliases.length > 0 ? aliases : undefined,
      ipv4_address: ipv4 || undefined
    })
    toastSuccess('容器已接入目标网络')
    selectedNetworkId.value = null
    aliasText.value = ''
    ipv4Text.value = ''
    emit('changed')
  } catch (err) {
    toastError(err instanceof ApiError ? err.message : '容器接入网络失败')
  } finally {
    submitting.value = false
  }
}

async function handleDisconnect(netName: string): Promise<void> {
  if (disconnectBlockReason.value !== null) return
  disconnectingName.value = netName
  try {
    await disconnectNetwork(props.agentId, resolveNetworkTarget(netName), {
      container_id: props.containerId
    })
    toastSuccess(`已将容器从网络「${netName}」断开`)
    emit('changed')
  } catch (err) {
    toastError(err instanceof ApiError ? err.message : '容器断开网络失败')
  } finally {
    disconnectingName.value = ''
  }
}

onMounted(() => {
  void loadNetworks()
})

watch(
  () => [props.agentId, props.containerId, props.networks.length] as const,
  () => {
    void loadNetworks()
  }
)
</script>

<template>
  <section class="net-card">
    <div class="net-card__header">
      <h4 class="net-card__title">网络接入管理</h4>
      <span class="net-card__hint">支持运行中热接入或断开自定义网络</span>
    </div>

    <div v-if="networks.length === 0" class="net-card__empty">当前未接入任何网络。</div>
    <div v-else class="net-card__list">
      <div v-for="n in networks" :key="n.name" class="net-card__row">
        <div class="net-card__meta">
          <n-tag size="small" :bordered="false">{{ n.name }}</n-tag>
          <span v-if="n.ip_address" class="net-card__ip">{{ n.ip_address }}</span>
          <span v-else class="net-card__muted">未分配 IP</span>
        </div>

        <n-tooltip :disabled="disconnectBlockReason === null" trigger="hover">
          <template #trigger>
            <n-popconfirm
              :disabled="disabled || disconnectingName !== '' || disconnectBlockReason !== null"
              positive-text="断开"
              negative-text="取消"
              @positive-click="handleDisconnect(n.name)"
            >
              <template #trigger>
                <n-button
                  size="tiny"
                  type="warning"
                  secondary
                  :loading="disconnectingName === n.name"
                  :disabled="disabled || disconnectingName !== '' || disconnectBlockReason !== null"
                >
                  断开
                </n-button>
              </template>
              确认将容器从网络「{{ n.name }}」断开？该网络内的服务通信将中断。
            </n-popconfirm>
          </template>
          {{ disconnectBlockReason }}
        </n-tooltip>
      </div>
    </div>

    <div class="net-card__connect">
      <n-space align="center" :size="8" wrap>
        <n-select
          v-model:value="selectedNetworkId"
          size="small"
          style="min-width: 220px"
          placeholder="选择要接入的网络"
          clearable
          filterable
          :loading="loadingNetworks"
          :options="availableNetworkOptions"
          :disabled="disabled || submitting || connectBlockReason !== null"
        />
        <n-input
          v-model:value="aliasText"
          size="small"
          style="width: 170px"
          placeholder="可选别名（逗号分隔）"
          :disabled="disabled || submitting || connectBlockReason !== null"
        />
        <n-input
          v-model:value="ipv4Text"
          size="small"
          style="width: 150px"
          placeholder="可选静态 IPv4"
          :disabled="disabled || submitting || connectBlockReason !== null"
        />
        <n-tooltip :disabled="connectBlockReason === null" trigger="hover">
          <template #trigger>
            <n-button
              size="small"
              type="primary"
              secondary
              :loading="submitting"
              :disabled="
                disabled ||
                submitting ||
                connectBlockReason !== null ||
                selectedNetworkId === null
              "
              @click="handleConnect"
            >
              接入网络
            </n-button>
          </template>
          {{ connectBlockReason }}
        </n-tooltip>
      </n-space>
      <div v-if="connectBlockReason !== null" class="net-card__reason">
        {{ connectBlockReason }}
      </div>
    </div>
  </section>
</template>

<style scoped>
.net-card {
  margin-top: 20px;
  padding-top: 16px;
  border-top: 1px solid var(--arkade-border-color);
  display: flex;
  flex-direction: column;
  gap: 10px;
}

.net-card__header {
  display: flex;
  align-items: baseline;
  gap: 10px;
  flex-wrap: wrap;
}

.net-card__title {
  margin: 0;
  font-size: 13px;
  font-weight: 600;
  color: var(--arkade-text-primary);
}

.net-card__hint,
.net-card__muted,
.net-card__empty,
.net-card__reason {
  font-size: 12px;
  color: var(--arkade-text-tertiary);
}

.net-card__list {
  display: flex;
  flex-direction: column;
  gap: 6px;
}

.net-card__row {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 12px;
  padding: 6px 10px;
  background: var(--arkade-page-bg);
  border: 1px solid var(--arkade-border-color);
  border-radius: 6px;
}

.net-card__meta {
  display: flex;
  align-items: center;
  gap: 8px;
  flex-wrap: wrap;
}

.net-card__ip {
  font-family: var(--arkade-mono-font);
  font-size: 12px;
  color: var(--arkade-text-primary);
}

.net-card__connect {
  display: flex;
  flex-direction: column;
  gap: 6px;
}
</style>
