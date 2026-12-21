<script setup lang="ts">
import { computed } from 'vue'
import { useRouter } from 'vue-router'
import AppIcon from '@/components/common/AppIcon.vue'
import { useAgentsStore } from '@/stores/agents'
import { agentDisplayName, isAgentDisabled } from '@/utils/agentDisplay'
import { mapAgentStatus } from '@/utils/statusMap'
import { agentWorkspaceRoute } from './menuConfig'

const props = defineProps<{
  agentId: string | null
  agentName: string
  activeKey: string | null
  collapsed: boolean
}>()
const emit = defineEmits<{ navigate: [] }>()
const store = useAgentsStore()
const router = useRouter()
const current = computed(() => props.agentId ? store.findById(props.agentId) : undefined)
const label = computed(() => props.agentName || props.agentId || '选择服务器')
const state = computed(() => current.value && !isAgentDisabled(current.value)
  ? mapAgentStatus(current.value.status).type : 'default')

// 使用原生选择器：窄屏调用系统选择面板，不受抽屉宽度与焦点限制。
function switchAgent(event: Event): void {
  const select = event.target as HTMLSelectElement
  const id = select.value
  // 以路由为唯一选中来源，离开编辑器被取消时不能滞留新服务器名。
  select.value = props.agentId ?? ''
  if (id === props.agentId) return
  if (!id) {
    void router.push({ name: 'agents' }).then(() => emit('navigate'))
    return
  }
  const target = store.findById(id)
  if (!target || isAgentDisabled(target) || target.status === 'pending') return
  const name = agentWorkspaceRoute(target.runtime, props.activeKey)
  void router.push({ name, params: { id } }).then(() => emit('navigate'))
}
</script>

<template>
  <!-- 概览独立拉取健康数据，首次进入时共享列表可能尚未填充。此时提供可用的服务器入口。 -->
  <router-link v-if="!agentId && !store.agents.length" class="switcher" :class="{ 'switcher--collapsed': collapsed }"
    :to="{ name: 'agents' }" aria-label="选择服务器" @click="emit('navigate')">
    <app-icon name="server" />
    <span v-if="!collapsed" class="switcher__label">选择服务器</span>
    <app-icon v-if="!collapsed" name="chevron-right" />
  </router-link>
  <label v-else class="switcher" :class="{ 'switcher--collapsed': collapsed }" :title="label">
    <app-icon v-if="collapsed || !agentId" name="server" />
    <span v-else class="switcher__dot" :class="`switcher__dot--${state}`" />
    <span v-if="!collapsed" class="switcher__label">{{ label }}</span>
    <app-icon v-if="!collapsed" class="switcher__arrow" name="chevron-right" />
    <select :value="agentId ?? ''" :aria-label="`切换服务器：${label}`" @change="switchAgent">
      <option value="" :disabled="!agentId">{{ agentId ? '服务器列表' : '选择服务器' }}</option>
      <option v-if="agentId && !current" :value="agentId" disabled>{{ agentId }}</option>
      <option v-for="item in store.agents" :key="item.id" :value="item.id"
        :disabled="isAgentDisabled(item) || item.status === 'pending'">
        {{ agentDisplayName(item) }}（{{ isAgentDisabled(item) ? '已禁用' : mapAgentStatus(item.status).label }}）
      </option>
    </select>
  </label>
</template>

<style scoped>
.switcher {
  position: relative;
  text-decoration: none;
  display: flex;
  align-items: center;
  gap: 10px;
  margin: 12px 14px;
  padding: 0 12px;
  height: 44px;
  background: var(--arkade-surface-bg);
  color: var(--arkade-text-primary);
  border: 1px solid var(--arkade-border-color);
  border-radius: 8px;
}
.switcher--collapsed { margin-inline: 10px; padding: 0; justify-content: center; }
.switcher:hover { border-color: var(--arkade-primary); }
.switcher:focus-within { outline: 2px solid var(--arkade-primary); outline-offset: 2px; }
.switcher select {
  position: absolute;
  inset: 0;
  width: 100%;
  height: 100%;
  opacity: 0;
  cursor: pointer;
  font-size: 16px;
  color: var(--arkade-text-primary);
  background: var(--arkade-surface-bg);
}
.switcher__label {
  flex: 1;
  overflow: hidden;
  white-space: nowrap;
  text-overflow: ellipsis;
  font-weight: 600;
}
.switcher svg { width: 18px; height: 18px; color: var(--arkade-text-secondary); }
.switcher__arrow { transform: rotate(90deg); }
.switcher__dot { width: 8px; height: 8px; border-radius: 50%; background: var(--arkade-text-tertiary); }
.switcher__dot--success { background: var(--arkade-success); }
.switcher__dot--error { background: var(--arkade-danger); }
.switcher__dot--warning { background: var(--arkade-warning); }
</style>
