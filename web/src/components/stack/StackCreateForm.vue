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
import CodeEditor from '@/components/common/CodeEditor.vue'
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

const lineCount = computed(() => props.content.split('\n').length)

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
  await formRef.value?.validate()
}

defineExpose({ validate })
</script>

<template>
  <div class="stack-create-card">
    <n-form ref="formRef" :model="formModel" :rules="rules" label-placement="top">
      <n-form-item label="编排名" path="name">
        <n-input
          :value="props.name"
          :placeholder="props.namePlaceholder"
          :disabled="props.disabled"
          @update:value="emit('update:name', $event)"
        />
      </n-form-item>

      <slot name="after-name" />

      <n-form-item :label="props.contentLabel" path="content">
        <div class="stack-create-editor">
          <div class="stack-create-editor__bar">
            <span class="stack-create-editor__hint">{{ props.contentHint }}</span>
            <span class="stack-create-editor__meta">{{ lineCount }} 行</span>
          </div>
          <code-editor
            :model-value="props.content"
            :aria-label="props.contentAriaLabel"
            :disabled="props.disabled"
            :min-height="380"
            :max-height="560"
            @update:model-value="emit('update:content', $event)"
          />
        </div>
      </n-form-item>

      <slot name="after-editor" />

      <n-form-item label="环境变量 .env">
        <stack-env-editor
          :model-value="props.envContent"
          :disabled="props.disabled"
          class="stack-create-card__env"
          @update:model-value="emit('update:envContent', $event)"
        />
      </n-form-item>
    </n-form>
    <slot name="footer" />
  </div>
</template>

<style scoped>
.stack-create-card {
  background: var(--arkade-surface-bg);
  border-radius: 8px;
  padding: 20px;
}

.stack-create-editor {
  width: 100%;
  border: 1px solid var(--arkade-border-color);
  border-radius: 6px;
  overflow: hidden;
}

.stack-create-editor__bar {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 12px;
  padding: 6px 10px;
  background: var(--arkade-page-bg);
  border-bottom: 1px solid var(--arkade-border-color);
  font-size: 12px;
  color: var(--arkade-text-tertiary);
}

.stack-create-editor__meta {
  flex-shrink: 0;
  font-variant-numeric: tabular-nums;
  white-space: nowrap;
}

.stack-create-card__env {
  width: 100%;
}
</style>
