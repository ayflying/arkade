<script setup lang="ts">
/**
 * 新增 / 编辑通知通道弹窗：
 * 先下拉选择通知类型，再动态仅展示该类型专属的配置项；同类型支持添加多个通道实例。
 */
import { computed, ref, watch } from 'vue'
import {
  NAlert,
  NButton,
  NCheckbox,
  NDynamicTags,
  NForm,
  NFormItem,
  NInput,
  NInputNumber,
  NModal,
  NSelect,
  NSpace,
  NSwitch
} from 'naive-ui'
import type { Channel, ChannelItemInput, ChannelItemView } from '@/api/monitor'

const props = defineProps<{
  show: boolean
  editing: ChannelItemView | null
  saving: boolean
}>()

const emit = defineEmits<{
  'update:show': [value: boolean]
  submit: [payload: ChannelItemInput]
}>()

const CHANNEL_KIND_OPTIONS: Array<{ label: string; value: Channel }> = [
  { label: '钉钉机器人', value: 'dingtalk' },
  { label: '企业微信机器人', value: 'wecom' },
  { label: '飞书机器人', value: 'feishu' },
  { label: '通用 Webhook', value: 'webhook' },
  { label: '邮件 SMTP', value: 'email' }
]

const TLS_OPTIONS = [
  { label: 'STARTTLS（通常为 587）', value: 'starttls' },
  { label: 'TLS（通常为 465）', value: 'tls' }
]

const WEBHOOK_PLACEHOLDERS: Record<Exclude<Channel, 'email'>, string> = {
  dingtalk: '输入官方钉钉机器人地址（https://oapi.dingtalk.com/robot/send?access_token=...）',
  wecom: '输入官方企业微信机器人地址（https://qyapi.weixin.qq.com/cgi-bin/webhook/send?key=...）',
  feishu: '输入官方飞书机器人地址（https://open.feishu.cn/open-apis/bot/v2/hook/...）',
  webhook: '输入 HTTP/HTTPS 接收地址（自动附加 JSON 载荷与可选 X-Arkade-Signature 签名头）'
}

const formError = ref('')
const name = ref('')
const kind = ref<Channel>('dingtalk')
const enabled = ref(true)
const webhook = ref('')
const secret = ref('')
const clearWebhook = ref(false)
const clearSecret = ref(false)
const host = ref('')
const port = ref(587)
const tlsMode = ref<'starttls' | 'tls'>('starttls')
const username = ref('')
const fromAddr = ref('')
const toList = ref<string[]>([])
const password = ref('')
const clearPassword = ref(false)

const isEdit = computed(() => props.editing !== null)
const withSecret = computed(() => kind.value === 'dingtalk' || kind.value === 'feishu' || kind.value === 'webhook')

function resetForm(item: ChannelItemView | null): void {
  formError.value = ''
  webhook.value = ''
  secret.value = ''
  clearWebhook.value = false
  clearSecret.value = false
  password.value = ''
  clearPassword.value = false
  if (item) {
    name.value = item.name
    kind.value = item.kind
    enabled.value = item.enabled
    host.value = item.email?.host ?? ''
    port.value = item.email?.port ?? 587
    tlsMode.value = item.email?.tls_mode ?? 'starttls'
    username.value = item.email?.username ?? ''
    fromAddr.value = item.email?.from ?? ''
    toList.value = [...(item.email?.to ?? [])]
  } else {
    name.value = ''
    kind.value = 'dingtalk'
    enabled.value = true
    host.value = ''
    port.value = 587
    tlsMode.value = 'starttls'
    username.value = ''
    fromAddr.value = ''
    toList.value = []
  }
}

watch(
  () => [props.show, props.editing] as const,
  ([visible, item]) => {
    if (visible) resetForm(item)
  }
)

function handleSubmit(): void {
  formError.value = ''
  const trimmedName = name.value.trim()
  if (!trimmedName) {
    formError.value = '请填写通道名称（例如「运维钉钉群」）'
    return
  }
  if (kind.value === 'email') {
    if (!host.value.trim() || !fromAddr.value.trim() || toList.value.length === 0) {
      formError.value = '请填写 SMTP 服务器、发件人地址和至少一个收件人邮箱'
      return
    }
    if (!Number.isInteger(port.value) || port.value < 1 || port.value > 65535) {
      formError.value = 'SMTP 端口必须在 1–65535 之间'
      return
    }
    emit('submit', {
      name: trimmedName,
      kind: 'email',
      enabled: enabled.value,
      host: host.value.trim(),
      port: port.value,
      tls_mode: tlsMode.value,
      username: username.value.trim(),
      from: fromAddr.value.trim(),
      to: [...toList.value],
      ...(clearPassword.value ? { clear_password: true } : password.value ? { password: password.value } : {})
    })
    return
  }

  const hasSavedWebhook = Boolean(props.editing?.has_webhook)
  if (clearWebhook.value || (!webhook.value.trim() && !hasSavedWebhook)) {
    formError.value = '请填写机器人或 Webhook 接收地址'
    return
  }
  emit('submit', {
    name: trimmedName,
    kind: kind.value,
    enabled: enabled.value,
    ...(clearWebhook.value ? { clear_webhook: true } : webhook.value.trim() ? { webhook: webhook.value.trim() } : {}),
    ...(withSecret.value
      ? clearSecret.value
        ? { clear_secret: true }
        : secret.value
          ? { secret: secret.value }
          : {}
      : {})
  })
}
</script>

<template>
  <n-modal
    :show="show"
    preset="card"
    :title="isEdit ? `编辑通知通道 · ${editing?.name ?? ''}` : '添加通知通道'"
    style="width: min(600px, 94vw)"
    :mask-closable="!saving"
    @update:show="emit('update:show', $event)"
  >
    <n-alert v-if="formError" type="error" :bordered="false" style="margin-bottom: 12px">{{ formError }}</n-alert>

    <n-form label-placement="top" @submit.prevent="handleSubmit">
      <div class="modal-row">
        <n-form-item label="通道名称">
          <n-input v-model:value="name" placeholder="例如：运维钉钉群 / 研发飞书群" :disabled="saving" />
        </n-form-item>
        <n-form-item label="通知类型">
          <n-select
            v-model:value="kind"
            :options="CHANNEL_KIND_OPTIONS"
            :disabled="saving || isEdit"
          />
        </n-form-item>
      </div>

      <template v-if="kind !== 'email'">
        <n-form-item :label="`接收地址（${editing?.has_webhook ? '已配置，留空保持原值' : '必填'}）`">
          <n-input
            v-model:value="webhook"
            type="password"
            show-password-on="click"
            autocomplete="new-password"
            :placeholder="WEBHOOK_PLACEHOLDERS[kind]"
            :disabled="saving || clearWebhook"
          />
        </n-form-item>
        <n-form-item v-if="withSecret" :label="`签名密钥（${editing?.has_secret ? '已配置，留空保持原值' : '可选'}）`">
          <n-input
            v-model:value="secret"
            type="password"
            show-password-on="click"
            autocomplete="new-password"
            :placeholder="kind === 'webhook' ? '可选，配置后附加 HMAC-SHA256 签名头 X-Arkade-Signature' : '可选，更换地址时请同步重填'"
            :disabled="saving || clearSecret"
          />
        </n-form-item>
        <n-space v-if="isEdit" style="margin-bottom: 12px">
          <n-checkbox v-if="withSecret && editing?.has_secret" v-model:checked="clearSecret" :disabled="saving">
            清除已保存的签名密钥
          </n-checkbox>
        </n-space>
      </template>

      <template v-else>
        <div class="modal-row">
          <n-form-item label="SMTP 服务器"><n-input v-model:value="host" placeholder="smtp.example.com" :disabled="saving" /></n-form-item>
          <n-form-item label="SMTP 端口"><n-input-number v-model:value="port" :min="1" :max="65535" :precision="0" :disabled="saving" style="width: 100%" /></n-form-item>
          <n-form-item label="传输加密"><n-select v-model:value="tlsMode" :options="TLS_OPTIONS" :disabled="saving" /></n-form-item>
          <n-form-item label="SMTP 用户名"><n-input v-model:value="username" autocomplete="off" :disabled="saving" /></n-form-item>
          <n-form-item label="发件人地址"><n-input v-model:value="fromAddr" placeholder="alerts@example.com" :disabled="saving" /></n-form-item>
          <n-form-item :label="`SMTP 密码（${editing?.email?.has_password ? '已配置，留空保持原值' : '可选'}）`">
            <n-input
              v-model:value="password"
              type="password"
              show-password-on="click"
              autocomplete="new-password"
              placeholder="留空保持原值"
              :disabled="saving || clearPassword"
            />
          </n-form-item>
        </div>
        <n-form-item label="收件人邮箱（输入后按回车）">
          <n-dynamic-tags v-model:value="toList" :disabled="saving" />
        </n-form-item>
        <n-checkbox v-if="isEdit && editing?.email?.has_password" v-model:checked="clearPassword" :disabled="saving" style="margin-bottom: 12px">
          清除已保存的 SMTP 密码
        </n-checkbox>
      </template>

      <n-form-item label="立即启用该通道">
        <n-switch v-model:value="enabled" :disabled="saving" />
      </n-form-item>
    </n-form>

    <template #footer>
      <n-space justify="end">
        <n-button :disabled="saving" @click="emit('update:show', false)">取消</n-button>
        <n-button type="primary" :loading="saving" @click="handleSubmit">
          {{ isEdit ? '保存修改' : '确认添加' }}
        </n-button>
      </n-space>
    </template>
  </n-modal>
</template>

<style scoped>
.modal-row {
  display: grid;
  grid-template-columns: repeat(auto-fit, minmax(220px, 1fr));
  gap: 0 16px;
}
</style>
