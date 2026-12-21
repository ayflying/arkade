<script setup lang="ts">
/**
 * 共享「新建编排」表单组件（Docker Compose 与 Kubernetes/K3s 共用）。
 *
 * 抽成单一自定义组件的原因：
 * - 两边的新建体验完全一致（编排名 → 大面积 YAML 编辑器 + 行数提示 → 折叠打码 .env 编辑区），
 *   样式、间距、编辑器配置只维护这一处，后续修改两边同步生效。
 * - 极少数引擎专属字段通过具名插槽（#after-name、#after-editor）注入，不破坏统一结构。
 */
import { computed, ref } from 'vue'
import { NForm, NFormItem, NInput } from 'naive-ui'
import type { FormInst, FormRules } from 'naive-ui'
import StackFileEditor from './StackFileEditor.vue'
import StackEnvEditor from '@/components/stack/StackEnvEditor.vue'

interface Props {
  name: string
  content: string
  envContent: string
  namePlaceholder: string
  namePattern: RegExp
  namePatternMessage: string
  contentLabel: string
  contentHint: string
  contentAriaLabel: string
  contentEmptyMessage?: string
  disabled?: boolean
}

const props = withDefaults(defineProps<Props>(), {
  contentEmptyMessage: 'YAML 内容不能为空',
  disabled: false
})

const emit = defineEmits<{
  'update:name': [value: string]
  'update:content': [value: string]
  'update:envContent': [value: string]
}>()

const formRef = ref<FormInst | null>(null)

const formModel = computed(() => ({
  name: props.name,
  content: props.content
}))

const editor = ref<InstanceType<typeof StackFileEditor>>()

const rules = computed<FormRules>(() => ({
  name: [
    { required: true, message: '请输入编排名', trigger: ['input', 'blur'] },
    {
      validator: (_rule, value: string) => {
        if (value === '') return true
        if (!props.namePattern.test(value)) {
          return new Error(props.namePatternMessage)
        }
        return true
      },
      trigger: ['input', 'blur']
    }
  ],
  content: [
    { required: true, message: props.contentEmptyMessage, trigger: ['input', 'blur'] },
    {
      validator: (_rule, value: string) => {
        if (value.trim() === '') return new Error(props.contentEmptyMessage)
        return true
      },
      trigger: ['input', 'blur']
    }
  ]
}))

async function validate(): Promise<void> {
  if (!props.content.trim()) editor.value?.showYaml()
  await formRef.value?.validate()
}

defineExpose({ validate })
</script>

<template>
  <div class="stack-create-card">
    <n-form ref="formRef" :model="formModel" :rules="rules" label-placement="top">
      <n-form-item label="编排名称" path="name">
        <div class="stack-create-name">
          <n-input
            :value="props.name"
            :placeholder="props.namePlaceholder.split('（')[0]"
            :disabled="props.disabled"
            @update:value="emit('update:name', $event)"
          />
          <span>{{ props.namePatternMessage }}</span>
        </div>
      </n-form-item>

      <slot name="after-name" />

      <n-form-item :show-label="false" path="content">
        <stack-file-editor
          ref="editor"
          :label="props.contentLabel"
          :hint="props.contentHint"
          :model-value="props.content"
          :editor-label="props.contentAriaLabel"
          :disabled="props.disabled"
          @update:model-value="emit('update:content', $event)"
        >
          <template #env>
            <stack-env-editor
              default-open
              :model-value="props.envContent"
              :disabled="props.disabled"
              @update:model-value="emit('update:envContent', $event)"
            />
          </template>
        </stack-file-editor>
      </n-form-item>

      <slot name="after-editor" />

    </n-form>
    <div class="stack-create-footer"><slot name="footer" /></div>
  </div>
</template>

<style scoped>
.stack-create-name, .stack-create-footer {
  display: flex;
  align-items: center;
  flex-wrap: wrap;
  gap: 8px 16px;
  width: 100%;
}
.stack-create-name :deep(.n-input) { max-width: 462px; }
.stack-create-name > span { color: var(--arkade-text-secondary); font-size: 13px; }
.stack-create-footer {
  position: sticky;
  bottom: 0;
  z-index: 10;
  background: var(--arkade-surface-bg);
  padding: 14px 0 max(12px, env(safe-area-inset-bottom));
}
@media (max-width: 767.98px) {
  .stack-create-footer :deep(.n-button) { min-height: 44px; }
}
/* 横屏或软键盘压缩视口时，让出编辑区。 */
@media (max-height: 520px) {
  .stack-create-footer { position: static; }
}
</style>
