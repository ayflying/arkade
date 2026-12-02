import type { Config, ConfigInput, ConfigView, EmailView, WebhookChannelInput, WebhookChannelView } from '@/api/monitor';

export const defaultConfig = (): Config => ({
  enabled: false, interval_seconds: 30, duration_seconds: 120, repeat_seconds: 1800,
  offline_seconds: 120, cpu_percent: 80, memory_percent: 80, recovery_notify: true,
  excluded_agents: [], excluded_containers: [], dingtalk_enabled: false, email_enabled: false,
  wecom_enabled: false, feishu_enabled: false, webhook_enabled: false,
});

export interface WebhookDraft {
  webhook: string;
  secret: string;
  clear_webhook: boolean;
  clear_secret: boolean;
  has_webhook: boolean;
  has_secret: boolean;
}

export interface ChannelDraft {
  webhook: string;
  secret: string;
  password: string;
  clear_webhook: boolean;
  clear_secret: boolean;
  clear_password: boolean;
  has_webhook: boolean;
  has_secret: boolean;
  wecom: WebhookDraft;
  feishu: WebhookDraft;
  generic_webhook: WebhookDraft;
  email: EmailView;
}

function makeWebhookDraft(v?: WebhookChannelView): WebhookDraft {
  return {
    webhook: '',
    secret: '',
    clear_webhook: false,
    clear_secret: false,
    has_webhook: Boolean(v?.has_webhook),
    has_secret: Boolean(v?.has_secret),
  };
}

function buildWebhookPayload(d: WebhookDraft, includeSecret: boolean): WebhookChannelInput {
  return {
    ...(d.clear_webhook ? { clear_webhook: true } : d.webhook.trim() ? { webhook: d.webhook.trim() } : {}),
    ...(includeSecret ? (d.clear_secret ? { clear_secret: true } : d.secret ? { secret: d.secret } : {}) : {}),
  };
}

export function channelDraft(view: ConfigView): ChannelDraft {
  return {
    // 即使服务端意外返回完整 URL，也不回填含 access_token 的地址。
    webhook: '', secret: '', password: '', clear_webhook: false, clear_secret: false,
    clear_password: false, has_webhook: view.channels.dingtalk.has_webhook,
    has_secret: view.channels.dingtalk.has_secret,
    wecom: makeWebhookDraft(view.channels.wecom),
    feishu: makeWebhookDraft(view.channels.feishu),
    generic_webhook: makeWebhookDraft(view.channels.webhook),
    email: { ...view.channels.email, to: [...(view.channels.email.to ?? [])] },
  };
}

export function monitorPayload(version: number, config: Config, draft: ChannelDraft): ConfigInput {
  const { has_password: _hasPassword, ...email } = draft.email;
  return {
    version,
    config: {
      ...config,
      wecom_enabled: Boolean(config.wecom_enabled),
      feishu_enabled: Boolean(config.feishu_enabled),
      webhook_enabled: Boolean(config.webhook_enabled),
      excluded_agents: [...config.excluded_agents],
      excluded_containers: [...config.excluded_containers],
    },
    channels: {
      dingtalk: {
        ...(draft.clear_webhook ? { clear_webhook: true } : draft.webhook.trim() ? { webhook: draft.webhook.trim() } : {}),
        ...(draft.clear_secret ? { clear_secret: true } : draft.secret ? { secret: draft.secret } : {}),
      },
      wecom: buildWebhookPayload(draft.wecom, false),
      feishu: buildWebhookPayload(draft.feishu, true),
      webhook: buildWebhookPayload(draft.generic_webhook, true),
      email: { ...email, to: [...email.to], ...(draft.clear_password ? { clear_password: true } : draft.password ? { password: draft.password } : {}) },
    },
  };
}

export function configIssue(config: Config, draft: ChannelDraft): string {
  const ranges = [
    ['interval_seconds', 10, 3600], ['duration_seconds', 0, 86400],
    ['repeat_seconds', 60, 604800], ['offline_seconds', 30, 86400],
  ] as const;
  for (const [key, min, max] of ranges) {
    if (!Number.isInteger(config[key]) || config[key] < min || config[key] > max) return `时间必须为整数秒：采集 10–3600、持续 0–86400、重复 60–604800、失联 30–86400`;
  }
  if (!Number.isFinite(config.cpu_percent) || config.cpu_percent <= 0 || config.cpu_percent > 12800) return 'CPU 阈值必须大于 0 且不超过 12800%（一个核为 100%）';
  if (!Number.isFinite(config.memory_percent) || config.memory_percent <= 0 || config.memory_percent > 100) return '内存阈值必须大于 0 且不超过 100%';
  if (config.disk_percent !== undefined && (!Number.isFinite(config.disk_percent) || config.disk_percent < 0 || config.disk_percent > 100)) return '宿主机磁盘告警阈值必须在 0（关闭）到 100% 之间';
  if (!Number.isInteger(draft.email.port) || draft.email.port < 1 || draft.email.port > 65535) return 'SMTP 端口必须在 1–65535 之间';
  if (config.dingtalk_enabled && (draft.clear_webhook || (!draft.webhook.trim() && !draft.has_webhook))) return '启用钉钉通知前请配置机器人地址';
  if (config.wecom_enabled && (draft.wecom.clear_webhook || (!draft.wecom.webhook.trim() && !draft.wecom.has_webhook))) return '启用企业微信通知前请配置机器人地址';
  if (config.feishu_enabled && (draft.feishu.clear_webhook || (!draft.feishu.webhook.trim() && !draft.feishu.has_webhook))) return '启用飞书通知前请配置机器人地址';
  if (config.webhook_enabled && (draft.generic_webhook.clear_webhook || (!draft.generic_webhook.webhook.trim() && !draft.generic_webhook.has_webhook))) return '启用通用 Webhook 通知前请配置接收地址';
  if (config.email_enabled && (!draft.email.host.trim() || !draft.email.from.trim() || !draft.email.to.length)) return '启用邮件通知前请填写服务器、发件人和收件人';
  return '';
}
