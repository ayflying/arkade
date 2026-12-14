<script setup lang="ts">
/**
 * Compose Profiles 启用选择器（新建编排 / 编辑编排共用）
 *
 * 自动从 compose.yml 识别声明的 profiles，提供一键勾选和自定义输入，
 * 变更实时同步到 .env 的 COMPOSE_PROFILES，确保网页、MCP 与服务器本地
 * docker compose 命令行为完全一致。
 */
import { computed, ref } from 'vue'
import { NAlert, NButton, NInput, NTag } from 'naive-ui'
import {
  applyProfilesToEnv,
  parseComposeProfiles,
  readActiveProfilesFromEnv,
  validateProfileName
} from '@/utils/stackProfiles'

const props = withDefaults(
  defineProps<{
    composeContent: string
    envContent: string
    disabled?: boolean
  }>(),
  { disabled: false }
)

const emit = defineEmits<{
  (e: 'update:envContent', value: string): void
}>()

const customInput = ref('')
const inputError = ref('')

const declaredProfiles = computed(() => parseComposeProfiles(props.composeContent))
const activeProfiles = computed(() => readActiveProfilesFromEnv(props.envContent))
const activeSet = computed(() => new Set(activeProfiles.value))

/** 合并 YAML 声明的与当前 .env 已启用的 profile，方便统一展示 */
const allVisibleProfiles = computed(() => {
  const merged = new Set([...declaredProfiles.value, ...activeProfiles.value])
  return Array.from(merged).sort()
})

/** 仅当 YAML 声明了 profiles 或 .env 已设置 COMPOSE_PROFILES 时默认展开展示 */
const hasAnyProfiles = computed(() => allVisibleProfiles.value.length > 0)
const manualOpen = ref(false)
const expanded = computed(() => hasAnyProfiles.value || manualOpen.value)

function updateProfiles(next: string[]): void {
  emit('update:envContent', applyProfilesToEnv(props.envContent, next))
}

function toggleProfile(name: string): void {
  if (props.disabled) return
  if (activeSet.value.has(name)) {
    updateProfiles(activeProfiles.value.filter((p) => p !== name))
  } else {
    updateProfiles([...activeProfiles.value, name])
  }
}

function addCustomProfile(): void {
  if (props.disabled) return
  const name = customInput.value.trim()
  if (name === '') return
  if (!validateProfileName(name)) {
    inputError.value = 'profile 名只能包含字母、数字、下划线、连字符和点，且需以字母或数字开头'
    return
  }
  inputError.value = ''
  if (!activeSet.value.has(name)) {
    updateProfiles([...activeProfiles.value, name])
  }
  customInput.value = ''
}
</script>

<template>
  <div class="profiles-editor">
    <div class="profiles-editor__bar">
      <div class="profiles-editor__title">
        <span>启用 Profiles</span>
        <span class="profiles-editor__hint">自动同步到 .env 中的 COMPOSE_PROFILES</span>
      </div>
      <n-button
        v-if="!hasAnyProfiles"
        size="tiny"
        text
        :disabled="disabled"
        @click="manualOpen = !manualOpen"
      >
        {{ manualOpen ? '收起' : '手动添加' }}
      </n-button>
    </div>

    <template v-if="expanded">
      <n-alert
        v-if="declaredProfiles.length > 0 && activeProfiles.length === 0"
        type="info"
        :bordered="false"
        class="profiles-editor__alert"
      >
        检测到 compose.yml 声明了 profiles（{{ declaredProfiles.join('、') }}），带 profiles 的服务默认不会启动；请点击下方标签启用所需 profile。
      </n-alert>

      <div v-if="allVisibleProfiles.length > 0" class="profiles-editor__tags">
        <n-tag
          v-for="name in allVisibleProfiles"
          :key="name"
          :type="activeSet.has(name) ? 'success' : 'default'"
          :bordered="true"
          size="small"
          class="profiles-editor__tag"
          @click="toggleProfile(name)"
        >
          {{ activeSet.has(name) ? `✓ ${name}` : name }}
        </n-tag>
      </div>

      <div class="profiles-editor__input-row">
        <n-input
          v-model:value="customInput"
          size="small"
          placeholder="输入自定义 profile 名后回车添加（例如 train）"
          :disabled="disabled"
          @keydown.enter.prevent="addCustomProfile"
        />
        <n-button size="small" :disabled="disabled || customInput.trim() === ''" @click="addCustomProfile">
          添加
        </n-button>
      </div>
      <div v-if="inputError" class="profiles-editor__error">{{ inputError }}</div>
    </template>
  </div>
</template>

<style scoped>
.profiles-editor {
  width: 100%;
  border: 1px solid var(--arkade-border-color);
  border-radius: 6px;
  padding: 10px 12px;
  background: var(--arkade-surface-subtle, transparent);
}

.profiles-editor__bar {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 8px;
}

.profiles-editor__title {
  display: flex;
  align-items: center;
  gap: 8px;
  font-size: 13px;
  font-weight: 500;
}

.profiles-editor__hint {
  font-size: 12px;
  font-weight: 400;
  color: var(--arkade-text-secondary, #6b7280);
}

.profiles-editor__alert {
  margin-top: 8px;
}

.profiles-editor__tags {
  display: flex;
  flex-wrap: wrap;
  gap: 6px;
  margin-top: 10px;
}

.profiles-editor__tag {
  cursor: pointer;
  user-select: none;
}

.profiles-editor__input-row {
  display: flex;
  gap: 8px;
  margin-top: 10px;
}

.profiles-editor__error {
  margin-top: 4px;
  font-size: 12px;
  color: #d03050;
}
</style>
