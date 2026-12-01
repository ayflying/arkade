<script setup lang="ts">
import { computed, reactive, ref, watch } from 'vue'
import {
  NAlert,
  NButton,
  NCheckbox,
  NForm,
  NFormItem,
  NInput,
  NModal,
  NSelect,
  NSpace,
  NSwitch
} from 'naive-ui'
import { createRegistry, updateRegistry } from '@/api/registries'
import {
  REGISTRY_KIND_OPTIONS,
  type ImageRegistry,
  type ImageRegistryKind
} from '@/types/registry'

const props = defineProps<{
  show: boolean
  registry: ImageRegistry | null
}>()

const emit = defineEmits<{
  'update:show': [value: boolean]
  saved: []
}>()

const busy = ref(false)
const error = ref('')

const form = reactive({
  name: '',
  kind: 'harbor' as ImageRegistryKind,
  server_address: '',
  username: '',
  password: '',
  clear_password: false,
  rewrite_prefix: '',
  rewrite_target: '',
  enabled: true,
  version: 0
})

const isEdit = computed(() => props.registry !== null)

watch(
  () => [props.show, props.registry] as const,
  ([visible, item]) => {
    if (!visible) return
    error.value = ''
    if (item) {
      form.name = item.name
      form.kind = item.kind
      form.server_address = item.server_address
      form.username = item.username
      form.password = ''
      form.clear_password = false
      form.rewrite_prefix = item.rewrite_prefix
      form.rewrite_target = item.rewrite_target
      form.enabled = item.enabled
      form.version = item.version
    } else {
      form.name = ''
      form.kind = 'harbor'
      form.server_address = ''
      form.username = ''
      form.password = ''
      form.clear_password = false
      form.rewrite_prefix = ''
      form.rewrite_target = ''
      form.enabled = true
      form.version = 0
    }
  },
  { immediate: true }
)

function onKindChange(kind: ImageRegistryKind): void {
  form.kind = kind
  if (!isEdit.value && form.server_address.trim() === '') {
    const preset = REGISTRY_KIND_OPTIONS.find((item) => item.value === kind)
    if (preset && preset.defaultServer) {
      form.server_address = preset.defaultServer
    }
  }
}

function onClearPasswordChange(checked: boolean): void {
  form.clear_password = checked
  if (checked) {
    form.password = ''
  }
}

async function submit(): Promise<void> {
  if (busy.value) return
  error.value = ''
  busy.value = true
  try {
    const payload = {
      name: form.name.trim(),
      kind: form.kind,
      server_address: form.server_address.trim(),
      username: form.username.trim(),
      password: form.clear_password ? '' : form.password,
      clear_password: form.clear_password,
      rewrite_prefix: form.rewrite_prefix.trim(),
      rewrite_target: form.rewrite_target.trim(),
      enabled: form.enabled,
      version: form.version
    }
    if (props.registry) {
      await updateRegistry(props.registry.id, payload)
    } else {
      await createRegistry(payload)
    }
    emit('update:show', false)
    emit('saved')
  } catch (cause) {
    error.value = cause instanceof Error ? cause.message : '保存镜像仓库配置失败'
  } finally {
    busy.value = false
  }
}
</script>

<template>
  <n-modal
    :show="show"
    preset="card"
    style="max-width: 560px; width: 92vw"
    :title="isEdit ? '编辑镜像仓库' : '新增镜像仓库'"
    :mask-closable="!busy"
    @update:show="emit('update:show', $event)"
  >
    <n-space vertical size="medium">
      <n-alert v-if="error" type="error">{{ error }}</n-alert>
      <n-form label-placement="top" :disabled="busy">
        <n-form-item label="仓库名称" required>
          <n-input v-model:value="form.name" placeholder="例如：公司 Harbor、阿里云华东 ACR" />
        </n-form-item>

        <n-form-item label="仓库类型">
          <n-select
            :value="form.kind"
            :options="REGISTRY_KIND_OPTIONS"
            @update:value="onKindChange"
          />
        </n-form-item>

        <n-form-item label="仓库地址（域名或 主机:端口）" required>
          <n-input
            v-model:value="form.server_address"
            placeholder="例如：ghcr.io、harbor.corp.local:8443、docker.io"
          />
        </n-form-item>

        <n-form-item label="用户名（无认证镜像加速可留空）">
          <n-input v-model:value="form.username" autocomplete="off" placeholder="仓库账号或机器人账号" />
        </n-form-item>

        <n-form-item label="密码 / 访问令牌（PAT）">
          <n-space vertical style="width: 100%">
            <n-input
              v-model:value="form.password"
              type="password"
              show-password-on="click"
              autocomplete="new-password"
              :disabled="form.clear_password"
              :placeholder="
                isEdit && registry?.has_password
                  ? '已加密保存；留空表示保持原密码不变'
                  : '请输入密码或只读拉取令牌'
              "
            />
            <n-checkbox
              v-if="isEdit && registry?.has_password"
              :checked="form.clear_password"
              @update:checked="onClearPasswordChange"
            >
              清除已保存的密码（改为匿名/无认证）
            </n-checkbox>
          </n-space>
        </n-form-item>

        <n-form-item label="镜像前缀映射（可选：匹配前缀 → 替换目标）">
          <n-space vertical style="width: 100%">
            <n-input
              v-model:value="form.rewrite_prefix"
              placeholder="匹配前缀，例如：ghcr.io/myorg 或 docker.io"
            />
            <n-input
              v-model:value="form.rewrite_target"
              placeholder="替换目标，例如：harbor.corp.local/myorg"
            />
          </n-space>
        </n-form-item>

        <n-form-item label="启用状态">
          <n-switch v-model:value="form.enabled" />
        </n-form-item>
      </n-form>

      <n-space justify="end">
        <n-button :disabled="busy" @click="emit('update:show', false)">取消</n-button>
        <n-button type="primary" :loading="busy" @click="submit">保存</n-button>
      </n-space>
    </n-space>
  </n-modal>
</template>
