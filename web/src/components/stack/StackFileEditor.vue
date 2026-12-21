<script setup lang="ts">
import { computed, nextTick, ref, useId } from 'vue'
import CodeEditor from '@/components/common/CodeEditor.vue'

const props = defineProps<{
  label: string
  editorLabel: string
  hint?: string
  disabled?: boolean
}>()
const content = defineModel<string>({ required: true })
const env = ref(false)
const fullscreen = ref(false)
const dialogId = `stack-file-${useId()}`
const dialog = ref<HTMLDialogElement>()
const toggle = ref<HTMLButtonElement>()
const lines = computed(() => content.value.split('\n').length)

// 原生对话框限制焦点、支持 Esc；移动原编辑器而不是重建它，保留撤销栈和选区。
async function toggleScreen(): Promise<void> {
  if (fullscreen.value) {
    dialog.value?.close()
  } else {
    fullscreen.value = true
    await nextTick()
    dialog.value?.showModal()
    toggle.value?.focus()
  }
}
async function restoreEditor(): Promise<void> {
  fullscreen.value = false
  await nextTick()
  toggle.value?.focus({ preventScroll: true })
}
defineExpose({ showYaml: () => { env.value = false } })
</script>

<template>
  <div class="file-editor">
    <dialog :id="dialogId" ref="dialog" aria-label="全屏编辑配置" @close="restoreEditor" />
    <Teleport defer :to="`#${dialogId}`" :disabled="!fullscreen">
      <section class="files" :class="{ 'files--full': fullscreen }" aria-label="编排文件">
        <div class="files__bar">
          <button type="button" :aria-pressed="!env" :title="props.hint" @click="env = false">
            <svg viewBox="0 0 20 20" aria-hidden="true"><path d="M8 3Q5 3 5 6V8Q5 10 2 10Q5 10 5 12V14Q5 17 8 17 M12 3Q15 3 15 6V8Q15 10 18 10Q15 10 15 12V14Q15 17 12 17"/></svg>
            {{ props.label }}
          </button>
          <button type="button" :aria-pressed="env" @click="env = true">环境变量 (.env)</button>
          <button ref="toggle" type="button" class="files__expand" :aria-label="fullscreen ? '退出全屏' : '全屏'" @click="toggleScreen">
            <svg viewBox="0 0 20 20" aria-hidden="true"><path :d="fullscreen ? 'M3 8H8V3M17 12H12V17M8 8L2 2M12 12L18 18' : 'M3 12V17H8M12 3H17V8M3 17L17 3'"/></svg>
            <span>{{ fullscreen ? '退出全屏' : '全屏' }}</span>
          </button>
        </div>
        <code-editor v-show="!env" v-model="content" :aria-label="props.editorLabel" :disabled="props.disabled" :min-height="0" :max-height="10000" />
        <!-- 离开环境变量时卸载明文输入框；草稿仍由父表单持有。 -->
        <div v-if="env" class="files__env"><slot name="env" /></div>
        <div v-else class="files__meta">
          <strong>YAML</strong><span>缩进：2 个空格</span><span>{{ lines }} 行</span>UTF-8
        </div>
      </section>
    </Teleport>
  </div>
</template>

<style scoped>
.file-editor { width: 100%; min-width: 0; }
dialog {
  width: 100%; height: 100%; height: 100dvh; max-width: none; max-height: none;
  margin: 0; border: 0; padding: 0; color: inherit; background: var(--arkade-surface-bg);
}
.files {
  display: flex; flex-direction: column; overflow: hidden;
  background: var(--arkade-surface-bg); border: 1px solid var(--arkade-border-color); border-radius: 10px;
  height: clamp(330px, 55vh, 610px); min-width: 0;
}
.files--full { height: 100%; border-radius: 0; border: none; }
.files__bar, .files__meta {
  display: flex; align-items: center; gap: 18px; padding: 0 16px; flex-shrink: 0;
  color: var(--arkade-text-secondary); font-size: 13px;
}
.files__bar { background: var(--arkade-page-bg); border-bottom: 1px solid var(--arkade-border-color); }
button {
  display: inline-flex; align-items: center; justify-content: center; gap: 6px; min-height: 46px;
  color: inherit; background: transparent; border: 0; cursor: pointer; font: inherit; padding: 4px;
}
button[aria-pressed='true'] { color: var(--arkade-primary); box-shadow: inset 0 -3px currentColor; font-weight: 600; }
button:hover { color: var(--arkade-primary); }
button:focus-visible { outline: 2px solid var(--arkade-primary); outline-offset: -3px; }
svg { width: 16px; height: 16px; flex: none; fill: none; stroke: currentColor; stroke-width: 1.6; }
.files__expand, .files__meta span:last-child { margin-left: auto; }
.files__meta { min-height: 38px; border-top: 1px solid var(--arkade-border-color); font-variant-numeric: tabular-nums; }
.files__env, .files :deep(.code-editor) { flex: 1; min-height: 0; }
.files__env { overflow: auto; padding: 12px; }
.files :deep(.cm-scroller) { font-size: 15px; }
@media (max-width: 560px) {
  .files__bar, .files__meta { gap: 6px; padding: 0 6px; font-size: 12px; }
  .files__expand { min-width: 34px; }
  .files__expand span, button[aria-pressed] svg { display: none; }
}
</style>
