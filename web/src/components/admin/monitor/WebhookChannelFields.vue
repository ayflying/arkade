<script setup lang="ts">
import { NButton, NCheckbox, NFormItem, NInput, NSpace } from 'naive-ui';
import type { Channel } from '@/api/monitor';
import type { WebhookDraft } from './monitorForm';

const enabled = defineModel<boolean>('enabled', { required: true });
const draft = defineModel<WebhookDraft>('draft', { required: true });

defineProps<{
  channel: Channel;
  label: string;
  placeholder: string;
  withSecret?: boolean;
  secretPlaceholder?: string;
  disabled: boolean;
  dirty: boolean;
}>();

defineEmits<{ test: [channel: Channel] }>();
</script>

<template>
  <section>
    <n-checkbox v-model:checked="enabled" :disabled="disabled">启用{{ label }}通知</n-checkbox>
    <n-form-item :label="`${label}地址（${draft.has_webhook ? '已配置，留空保持' : '未配置'}）`">
      <n-input
        v-model:value="draft.webhook"
        type="password"
        show-password-on="click"
        autocomplete="new-password"
        :placeholder="placeholder"
        :disabled="disabled || draft.clear_webhook"
      />
    </n-form-item>
    <n-checkbox v-model:checked="draft.clear_webhook" :disabled="disabled">清除已保存的{{ label }}地址</n-checkbox>
    <template v-if="withSecret">
      <n-form-item :label="`签名密钥（${draft.has_secret ? '已配置，留空保持' : '未配置'}）`">
        <n-input
          v-model:value="draft.secret"
          type="password"
          show-password-on="click"
          autocomplete="new-password"
          :placeholder="secretPlaceholder ?? '可选，留空保持原值'"
          :disabled="disabled || draft.clear_secret"
        />
      </n-form-item>
    </template>
    <n-space align="center" style="margin-top: 8px">
      <n-checkbox v-if="withSecret" v-model:checked="draft.clear_secret" :disabled="disabled">清除签名密钥</n-checkbox>
      <n-button :disabled="disabled || dirty" @click="$emit('test', channel)">测试{{ label }}（请先保存）</n-button>
    </n-space>
  </section>
</template>
