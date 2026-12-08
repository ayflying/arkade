<script setup lang="ts">
import { computed, ref, watch } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import { NAlert, NButton, NSpin, NTabPane, NTabs, NTag, NTooltip } from 'naive-ui'
import PageHeader from '@/components/common/PageHeader.vue'
import StackContainersTable from '@/components/stack/StackContainersTable.vue'
import StackContainerLogs from '@/components/stack/StackContainerLogs.vue'
import StackBackupsPanel from '@/components/stack/StackBackupsPanel.vue'
import StackVolumesPanel from '@/components/stack/StackVolumesPanel.vue'
import StackDriftDiffModal from '@/components/stack/StackDriftDiffModal.vue'
import ManagedStackConfigPanel from '@/components/stack/ManagedStackConfigPanel.vue'
import ExternalStackConfigSection from '@/components/stack/ExternalStackConfigSection.vue'
import ManagedStackActions from '@/components/stack/ManagedStackActions.vue'
import StackStateTag from '@/components/stack/StackStateTag.vue'
import { stackContainerCounts } from '@/components/stack/stackDetailModel'
import { useCurrentAgent } from '@/composables/useCurrentAgent'
import { useStackDetail } from '@/composables/useStackDetail'
import { useAutoAdoptRetry } from '@/composables/useAutoAdoptRetry'
import type { StackState } from '@/types/stack'
import {
  CAP_COMPOSE_BACKUP_LIST,
  CAP_COMPOSE_CONFIG_READ,
  capabilityBlockReason
} from '@/utils/agentCapabilities'

const route = useRoute(), router = useRouter()
const { agentId, agent, displayName, isOnline } = useCurrentAgent()
const driftBlockReason = computed(() =>
  capabilityBlockReason(agent.value, CAP_COMPOSE_CONFIG_READ, '配置漂移对比')
)
const backupBlockReason = computed(() =>
  capabilityBlockReason(agent.value, CAP_COMPOSE_BACKUP_LIST, '编排备份管理')
)
const stackName = computed(() => String(route.params.name ?? ''))
const target = () => [agentId.value ?? '', stackName.value] as const
const detail = useStackDetail(target)
const stack = detail.stack
const activeTab = ref('containers')
const volumesPanelRef = ref<InstanceType<typeof StackVolumesPanel> | null>(null)
const driftModalOpen = ref(false)
const projectKey = computed(() => JSON.stringify(target()))
const state = computed<StackState>(() => {
  const value = stack.value?.status
  return ['running', 'stopped', 'partial', 'offline', 'busy'].includes(value ?? '') ? value as StackState : 'unknown'
})
const managed = computed(() => stack.value?.managed === true ? stack.value : null)
const counts = computed(() => stack.value
  ? stackContainerCounts(stack.value, detail.containers.value, detail.containersError.value)
  : null)
watch(projectKey, () => { activeTab.value = 'containers' })
// 重试只清掉"已暂停自动扫描"的结论，真正的扫描由后台下一轮完成。
const adoptRetry = useAutoAdoptRetry(
  { agentId: () => agentId.value ?? '', stackName: () => stackName.value },
  () => detail.load()
)
/** 离开「存储卷」页签前确认是否有未保存的文件编辑，防止误切页签丢失草稿 */
async function handleBeforeTabLeave(_nextName: string | number, oldName: string | number | null): Promise<boolean> {
  if (oldName === 'volumes' && volumesPanelRef.value !== null) {
    return await volumesPanelRef.value.confirmLeaveDirty()
  }
  return true
}
function back() { void router.push({ name: 'agent-stacks', params: { id: agentId.value ?? '' } }) }
</script>

<template>
  <div class="stack-detail">
    <page-header :title="stackName" :subtitle="`编排详情 · ${displayName}`">
      <template #actions>
        <n-button size="small" @click="back">返回编排列表</n-button>
        <n-button size="small" :loading="detail.loading.value" @click="detail.load">刷新</n-button>
      </template>
    </page-header>
    <n-alert v-if="detail.error.value" type="error">{{ detail.error.value }}</n-alert>
    <n-spin v-if="!stack && detail.loading.value" size="small" />
    <template v-if="stack">
      <section class="stack-detail__summary">
        <div class="stack-detail__identity">
          <stack-state-tag :state="state" />
          <n-tag size="small" :bordered="false">{{ stack.managed ? '已纳管' : '外部项目' }}</n-tag>
          <span class="stack-detail__counts">{{ counts?.running ?? '—' }} / {{ counts?.total ?? '—' }} 个容器运行中</span>
        </div>
        <n-alert v-if="!isOnline" type="warning" :bordered="false">服务器离线，无法获取实时容器与日志，执行操作暂不可用。</n-alert>
        <n-alert v-if="managed?.drift" type="warning" :bordered="false" title="配置漂移">
          <div class="stack-detail__adopt">
            <span>服务器上的 compose.yml 与 Hub 记录不一致。保存并部署会覆盖服务器配置，请先确认线上改动。</span>
            <n-tooltip :disabled="!driftBlockReason">
              <template #trigger>
                <n-button size="tiny" :disabled="driftBlockReason !== null" @click="driftModalOpen = true">查看漂移对比</n-button>
              </template>
              {{ driftBlockReason }}
            </n-tooltip>
          </div>
        </n-alert>
        <n-alert v-if="managed && managed.synced_at === 0" type="warning" :bordered="false" title="尚未同步到服务器">{{ managed.sync_hint || '配置已记录在 Hub，但尚未成功下发。请检查同步状态，在此期间不要启动或重建。' }}</n-alert>
        <n-alert v-if="!stack.managed" type="info" :bordered="false">外部项目的配置编辑只保存 Hub 草稿，不修改服务器文件、不启动或重启容器。登记与复制需要管理权限。</n-alert>
        <n-alert v-if="!stack.managed && stack.auto_adopt_reason" type="warning" :bordered="false">
          <div class="stack-detail__adopt">
            <span>{{ stack.auto_adopt_reason }}</span>
            <n-button size="tiny" :loading="adoptRetry.retrying.value" @click="adoptRetry.retry()">重新扫描</n-button>
          </div>
        </n-alert>
        <managed-stack-actions v-if="managed" :key="projectKey" :agent-id="agentId ?? ''" :stack-name="stackName" :online="isOnline" :busy="state === 'busy'" :unsynced="managed.synced_at === 0" @changed="detail.load" />
      </section>
      <section class="stack-detail__content">
        <n-tabs v-model:value="activeTab" type="line" :on-before-leave="handleBeforeTabLeave">
          <n-tab-pane name="containers" tab="容器">
            <n-alert v-if="detail.containersError.value" type="warning">{{ detail.containersError.value }}</n-alert>
            <stack-containers-table v-else :containers="detail.containers.value" :agent-id="agentId ?? ''" :direct-address="agent?.direct_address ?? ''" />
          </n-tab-pane>
          <n-tab-pane name="config" tab="配置" display-directive="show:lazy">
            <managed-stack-config-panel v-if="managed" :key="projectKey + ':managed'" :agent-id="agentId ?? ''" :stack-name="stackName" :online="isOnline" @changed="detail.load" />
            <external-stack-config-section v-else :key="projectKey + ':external'" :agent-id="agentId ?? ''" :stack-name="stackName" :online="isOnline" @changed="detail.load" />
          </n-tab-pane>
          <n-tab-pane name="logs" tab="日志">
            <stack-container-logs v-if="activeTab === 'logs'" :key="projectKey" :agent-id="agentId ?? ''" :containers="detail.containers.value" :online="isOnline" />
          </n-tab-pane>
          <n-tab-pane v-if="managed" name="backups" tab="备份管理">
            <n-alert v-if="isOnline && backupBlockReason" type="warning" :bordered="false">
              {{ backupBlockReason }}
            </n-alert>
            <stack-backups-panel v-else-if="activeTab === 'backups'" :key="projectKey" :agent-id="agentId ?? ''" :stack-name="stackName" :online="isOnline" @changed="detail.load" />
          </n-tab-pane>
          <n-tab-pane name="volumes" tab="存储卷">
            <stack-volumes-panel
              v-if="activeTab === 'volumes'"
              ref="volumesPanelRef"
              :key="projectKey"
              :agent-id="agentId ?? ''"
              :stack-name="stackName"
              :containers="detail.containers.value"
              :online="isOnline"
            />
          </n-tab-pane>
        </n-tabs>
      </section>
      <stack-drift-diff-modal
        v-if="managed"
        v-model:show="driftModalOpen"
        :agent-id="agentId ?? ''"
        :stack-name="stackName"
        :online="isOnline"
        @resolved="detail.load"
      />
    </template>
  </div>
</template>

<style scoped>
.stack-detail { display: flex; flex-direction: column; gap: 16px; }
.stack-detail__summary, .stack-detail__content { background: var(--arkade-surface-bg); border: 1px solid var(--arkade-border-color); border-radius: 8px; padding: 16px; }
.stack-detail__summary { display: flex; flex-direction: column; gap: 12px; }
.stack-detail__identity { display: flex; align-items: center; gap: 12px; flex-wrap: wrap; }
.stack-detail__counts { font-size: 13px; color: var(--arkade-text-tertiary); }
/* 原因文字与「重新扫描」按钮同一行；窄屏时按钮换行到下面，避免挤成一坨。 */
.stack-detail__adopt { display: flex; align-items: flex-start; gap: 12px; flex-wrap: wrap; }
@media (max-width: 767.98px) { .stack-detail__summary, .stack-detail__content { padding: 12px; } }
</style>
