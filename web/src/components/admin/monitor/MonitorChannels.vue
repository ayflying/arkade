<script setup lang="ts">
import { h, ref } from 'vue'
import { NButton, NDataTable, NEmpty, NSpace, NSwitch, NTag, type DataTableColumns } from 'naive-ui'
import type { Channel, ChannelItemInput, ChannelItemView } from '@/api/monitor'
import { confirmAction } from '@/utils/confirm'
import MonitorChannelModal from './MonitorChannelModal.vue'

defineProps<{
  items: ChannelItemView[]
  busy: boolean
}>()

const emit = defineEmits<{
  create: [payload: ChannelItemInput]
  update: [id: string, payload: ChannelItemInput]
  toggle: [id: string, enabled: boolean]
  remove: [id: string]
  test: [item: ChannelItemView]
}>()

const KIND_LABELS: Record<Channel, string> = {
  dingtalk: '钉钉',
  wecom: '企业微信',
  feishu: '飞书',
  webhook: '通用 Webhook',
  email: '邮件'
}

const modalShow = ref(false)
const editingItem = ref<ChannelItemView | null>(null)

function openAdd(): void {
  editingItem.value = null
  modalShow.value = true
}

function openEdit(item: ChannelItemView): void {
  editingItem.value = item
  modalShow.value = true
}

function handleModalSubmit(payload: ChannelItemInput): void {
  if (editingItem.value) {
    emit('update', editingItem.value.id, payload)
  } else {
    emit('create', payload)
  }
  modalShow.value = false
}

async function handleRemove(item: ChannelItemView): Promise<void> {
  const ok = await confirmAction({
    title: `删除通知通道「${item.name}」？`,
    content: '删除后会立即清除该通道已保存的加密密钥，且不再向此目标发送告警。',
    positiveText: '确认删除',
    danger: true
  })
  if (ok) emit('remove', item.id)
}

function summaryOf(item: ChannelItemView): string {
  if (item.kind === 'email') {
    const host = item.email?.host || '未填服务器'
    const port = item.email?.port ?? 587
    const count = item.email?.to?.length ?? 0
    return `${host}:${port} · ${count} 位收件人`
  }
  const parts = [item.has_webhook ? '已配置地址' : '未配置地址']
  if (item.kind !== 'wecom') parts.push(item.has_secret ? '含签名密钥' : '无签名密钥')
  return parts.join(' · ')
}

const columns: DataTableColumns<ChannelItemView> = [
  { title: '通道名称', key: 'name', minWidth: 150 },
  {
    title: '类型',
    key: 'kind',
    width: 120,
    render: (row) => h(NTag, { size: 'small', bordered: false }, () => KIND_LABELS[row.kind] ?? row.kind)
  },
  { title: '配置摘要', key: 'summary', minWidth: 200, render: (row) => summaryOf(row) },
  {
    title: '状态',
    key: 'enabled',
    width: 90,
    render: (row) =>
      h(NSwitch, {
        size: 'small',
        value: row.enabled,
        'onUpdate:value': (v: boolean) => emit('toggle', row.id, v)
      })
  },
  {
    title: '操作',
    key: 'actions',
    width: 190,
    render: (row) =>
      h(NSpace, { size: 6 }, () => [
        h(NButton, { size: 'tiny', secondary: true, onClick: () => emit('test', row) }, () => '测试'),
        h(NButton, { size: 'tiny', secondary: true, onClick: () => openEdit(row) }, () => '编辑'),
        h(NButton, { size: 'tiny', type: 'error', secondary: true, onClick: () => void handleRemove(row) }, () => '删除')
      ])
  }
]
</script>

<template>
  <section class="channels-section">
    <div class="channels-header">
      <div>
        <h3>通知通道</h3>
        <p class="channels-hint">
          通知密钥加密保存，不回显；同一种类型可添加多个通道（如多个钉钉群/邮箱），每条独立开关与测试。测试仅使用已保存的配置。
        </p>
      </div>
      <n-button type="primary" size="small" :disabled="busy" @click="openAdd">添加通知通道</n-button>
    </div>

    <n-empty v-if="items.length === 0" description="暂无通知通道，点击右上角「添加通知通道」新建" />
    <n-data-table
      v-else
      :columns="columns"
      :data="items"
      :row-key="(r: ChannelItemView) => r.id"
      :bordered="false"
      :scroll-x="720"
    />

    <monitor-channel-modal
      v-model:show="modalShow"
      :editing="editingItem"
      :saving="busy"
      @submit="handleModalSubmit"
    />
  </section>
</template>

<style scoped>
.channels-header {
  display: flex;
  align-items: flex-start;
  justify-content: space-between;
  gap: 12px;
  margin-bottom: 12px;
  flex-wrap: wrap;
}
.channels-header h3 {
  margin: 0 0 4px;
}
.channels-hint {
  margin: 0;
  font-size: 13px;
  color: var(--text-color-secondary);
}
</style>
