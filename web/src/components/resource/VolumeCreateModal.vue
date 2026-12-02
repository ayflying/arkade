<script setup lang="ts">
/**
 * 新建存储卷弹窗（名称、驱动默认 local）。
 */
import { reactive, ref, watch } from 'vue'
import { NButton, NForm, NFormItem, NInput, NModal } from 'naive-ui'
import { createVolume } from '@/api/resources'
import { toastError, toastSuccess } from '@/utils/feedback'

const props = defineProps<{
  show: boolean
  agentId: string
}>()

const emit = defineEmits<{
  'update:show': [value: boolean]
  created: []
}>()

const form = reactive({
  name: '',
  driver: 'local'
})
const saving = ref(false)

watch(() => props.show, (v) => {
  if (v) {
    form.name = ''
    form.driver = 'local'
  }
})

async function submit(): Promise<void> {
  const name = form.name.trim()
  if (!name) {
    toastError('请输入存储卷名称')
    return
  }
  saving.value = true
  try {
    const res = await createVolume(props.agentId, {
      name,
      driver: form.driver.trim() || 'local'
    })
    toastSuccess(`已创建存储卷「${res.name}」`)
    emit('created')
    emit('update:show', false)
  } catch (err) {
    toastError(err instanceof Error ? err.message : '创建存储卷失败')
  } finally {
    saving.value = false
  }
}
</script>

<template>
  <n-modal
    :show="show"
    preset="card"
    title="新建存储卷"
    style="max-width: 440px; width: 92vw"
    :mask-closable="!saving"
    @update:show="(v: boolean) => emit('update:show', v)"
  >
    <n-form label-placement="top" size="small">
      <n-form-item label="存储卷名称" required>
        <n-input v-model:value="form.name" placeholder="例如 shared-assets" :disabled="saving" />
      </n-form-item>
      <n-form-item label="驱动（默认 local）">
        <n-input v-model:value="form.driver" placeholder="local" :disabled="saving" />
      </n-form-item>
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
