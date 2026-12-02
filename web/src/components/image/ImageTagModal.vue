<script setup lang="ts">
/**
 * 镜像手动打标签弹窗（POST /api/agents/:id/images/:imageID/tag）。
 */
import { reactive, ref, watch } from 'vue'
import { NButton, NForm, NFormItem, NInput, NModal } from 'naive-ui'
import { tagImage } from '@/api/resources'
import { shortImageId } from '@/utils/formatSize'
import { toastError, toastSuccess } from '@/utils/feedback'

const props = defineProps<{
  show: boolean
  agentId: string
  imageId: string
  currentTags: string[]
}>()

const emit = defineEmits<{
  'update:show': [value: boolean]
  tagged: []
}>()

const form = reactive({
  repo: '',
  tag: 'latest'
})
const saving = ref(false)

watch(() => props.show, (v) => {
  if (!v) return
  const first = props.currentTags[0] ?? ''
  if (first && first.includes(':')) {
    const idx = first.lastIndexOf(':')
    form.repo = first.slice(0, idx)
    form.tag = ''
  } else {
    form.repo = first
    form.tag = 'latest'
  }
})

async function submit(): Promise<void> {
  const repo = form.repo.trim()
  if (!repo) {
    toastError('请输入目标仓库名')
    return
  }
  saving.value = true
  try {
    const res = await tagImage(props.agentId, props.imageId, {
      repo,
      tag: form.tag.trim() || 'latest'
    })
    toastSuccess(`已添加标签 ${res.repo}:${res.tag}`)
    emit('tagged')
    emit('update:show', false)
  } catch (err) {
    toastError(err instanceof Error ? err.message : '镜像打标签失败')
  } finally {
    saving.value = false
  }
}
</script>

<template>
  <n-modal
    :show="show"
    preset="card"
    :title="`为镜像打标签 · ${shortImageId(imageId)}`"
    style="max-width: 460px; width: 92vw"
    :mask-closable="!saving"
    @update:show="(v: boolean) => emit('update:show', v)"
  >
    <n-form label-placement="top" size="small">
      <n-form-item label="目标仓库名（Repository）" required>
        <n-input v-model:value="form.repo" placeholder="例如 registry.example.com/team/app" :disabled="saving" />
      </n-form-item>
      <n-form-item label="新标签（Tag，留空默认 latest）">
        <n-input v-model:value="form.tag" placeholder="例如 v1.0.0" :disabled="saving" />
      </n-form-item>
    </n-form>
    <template #footer>
      <div class="res-modal-footer">
        <n-button size="small" :disabled="saving" @click="emit('update:show', false)">取消</n-button>
        <n-button size="small" type="primary" :loading="saving" @click="submit">确认打标签</n-button>
      </div>
    </template>
  </n-modal>
</template>

<style scoped>
.res-modal-footer { display: flex; justify-content: flex-end; gap: 8px; }
</style>
