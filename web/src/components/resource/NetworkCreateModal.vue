<script setup lang="ts">
/**
 * 新建容器网络弹窗（驱动、可选 IPAM 子网/网关、internal/attachable）。
 */
import { reactive, ref, watch } from 'vue'
import { NButton, NCheckbox, NForm, NFormItem, NInput, NModal, NSelect, NSpace } from 'naive-ui'
import { createNetwork } from '@/api/resources'
import { toastError, toastSuccess, toastWarning } from '@/utils/feedback'

const props = defineProps<{
  show: boolean
  agentId: string
}>()

const emit = defineEmits<{
  'update:show': [value: boolean]
  created: []
}>()

const DRIVER_OPTIONS = [
  { label: 'bridge（默认桥接）', value: 'bridge' },
  { label: 'overlay（跨机覆盖）', value: 'overlay' },
  { label: 'macvlan', value: 'macvlan' },
  { label: 'ipvlan', value: 'ipvlan' }
]

const form = reactive({
  name: '',
  driver: 'bridge',
  subnet: '',
  gateway: '',
  internal: false,
  attachable: false
})
const saving = ref(false)

watch(() => props.show, (v) => {
  if (v) {
    form.name = ''
    form.driver = 'bridge'
    form.subnet = ''
    form.gateway = ''
    form.internal = false
    form.attachable = false
  }
})

async function submit(): Promise<void> {
  const name = form.name.trim()
  if (!name) {
    toastError('请输入网络名称')
    return
  }
  saving.value = true
  try {
    const res = await createNetwork(props.agentId, {
      name,
      driver: form.driver,
      subnet: form.subnet.trim() || undefined,
      gateway: form.gateway.trim() || undefined,
      internal: form.internal,
      attachable: form.attachable
    })
    if (res.warning) {
      toastWarning(`网络「${res.name}」已创建（注意：${res.warning}）`)
    } else {
      toastSuccess(`已创建网络「${res.name}」`)
    }
    emit('created')
    emit('update:show', false)
  } catch (err) {
    toastError(err instanceof Error ? err.message : '创建网络失败')
  } finally {
    saving.value = false
  }
}
</script>

<template>
  <n-modal
    :show="show"
    preset="card"
    title="新建容器网络"
    style="max-width: 480px; width: 92vw"
    :mask-closable="!saving"
    @update:show="(v: boolean) => emit('update:show', v)"
  >
    <n-form label-placement="top" size="small">
      <n-form-item label="网络名称" required>
        <n-input v-model:value="form.name" placeholder="例如 app-internal" :disabled="saving" />
      </n-form-item>
      <n-form-item label="网络驱动">
        <n-select v-model:value="form.driver" :options="DRIVER_OPTIONS" :disabled="saving" />
      </n-form-item>
      <n-form-item label="子网 CIDR（可选）">
        <n-input v-model:value="form.subnet" placeholder="例如 172.30.0.0/24" :disabled="saving" />
      </n-form-item>
      <n-form-item label="网关 IP（可选，需先填子网）">
        <n-input v-model:value="form.gateway" placeholder="例如 172.30.0.1" :disabled="saving" />
      </n-form-item>
      <n-space vertical :size="6">
        <n-checkbox v-model:checked="form.internal" :disabled="saving">
          仅内部通信（Internal，禁止容器通过该网络访问外网）
        </n-checkbox>
        <n-checkbox v-model:checked="form.attachable" :disabled="saving">
          允许独立容器手动接入（Attachable）
        </n-checkbox>
      </n-space>
    </n-form>
    <template #footer>
      <div class="res-modal-footer">
        <n-button size="small" :disabled="saving" @click="emit('update:show', false)">取消</n-button>
        <n-button size="small" type="primary" :loading="saving" @click="submit">创建</n-button>
      </div>
    </template>
  </n-modal>
</template>

<style scoped>
.res-modal-footer { display: flex; justify-content: flex-end; gap: 8px; }
</style>
