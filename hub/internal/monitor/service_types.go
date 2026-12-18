package monitor

import "arkade/hub/internal/notify"

// 凭据仅在写接口接受；读取只提供是否设置，不回显Webhook的access_token。
type DingTalkUpdate struct {
	Webhook      string `json:"webhook"`
	Secret       string `json:"secret"`
	ClearWebhook bool   `json:"clear_webhook"`
	ClearSecret  bool   `json:"clear_secret"`
}
type EmailUpdate struct {
	Host          string   `json:"host"`
	Port          int      `json:"port"`
	TLSMode       string   `json:"tls_mode"`
	Username      string   `json:"username"`
	From          string   `json:"from"`
	To            []string `json:"to"`
	Password      string   `json:"password"`
	ClearPassword bool     `json:"clear_password"`
}
type ChannelsUpdate struct {
	DingTalk DingTalkUpdate `json:"dingtalk"`
	Email    EmailUpdate    `json:"email"`
	WeCom    DingTalkUpdate `json:"wecom"`
	Feishu   DingTalkUpdate `json:"feishu"`
	Webhook  DingTalkUpdate `json:"webhook"`
}
type Update struct {
	Version  int64          `json:"version"`
	Config   Config         `json:"config"`
	Channels ChannelsUpdate `json:"channels"`
}
type DingTalkView struct {
	Webhook    string `json:"webhook"`
	HasWebhook bool   `json:"has_webhook"`
	HasSecret  bool   `json:"has_secret"`
}
type EmailView struct {
	Host        string   `json:"host"`
	Port        int      `json:"port"`
	TLSMode     string   `json:"tls_mode"`
	Username    string   `json:"username"`
	From        string   `json:"from"`
	To          []string `json:"to"`
	HasPassword bool     `json:"has_password"`
}
type ChannelsView struct {
	DingTalk DingTalkView `json:"dingtalk"`
	Email    EmailView    `json:"email"`
	WeCom    DingTalkView `json:"wecom"`
	Feishu   DingTalkView `json:"feishu"`
	Webhook  DingTalkView `json:"webhook"`
}
type ConfigView struct {
	Version      int64             `json:"version"`
	Config       Config            `json:"config"`
	Channels     ChannelsView      `json:"channels"`
	ChannelItems []ChannelItemView `json:"channel_items"`
}

// ChannelItem 是持久化在 config_json 里的多实例通知通道非敏感元数据。
type ChannelItem struct {
	ID      string     `json:"id"`
	Name    string     `json:"name"`
	Kind    string     `json:"kind"` // dingtalk | wecom | feishu | webhook | email
	Enabled bool       `json:"enabled"`
	Email   *EmailView `json:"email,omitempty"`
}

// ChannelItemView 是返回给前端的脱敏通道视图（只告知是否已配置密钥，永不回显明文）。
type ChannelItemView struct {
	ID         string     `json:"id"`
	Name       string     `json:"name"`
	Kind       string     `json:"kind"`
	Enabled    bool       `json:"enabled"`
	HasWebhook bool       `json:"has_webhook,omitempty"`
	HasSecret  bool       `json:"has_secret,omitempty"`
	Email      *EmailView `json:"email,omitempty"`
}

// ChannelItemInput 是新增/编辑单个通知通道的写入请求体。
type ChannelItemInput struct {
	Name          string   `json:"name"`
	Kind          string   `json:"kind"`
	Enabled       bool     `json:"enabled"`
	Webhook       string   `json:"webhook,omitempty"`
	Secret        string   `json:"secret,omitempty"`
	ClearWebhook  bool     `json:"clear_webhook,omitempty"`
	ClearSecret   bool     `json:"clear_secret,omitempty"`
	Host          string   `json:"host,omitempty"`
	Port          int      `json:"port,omitempty"`
	TLSMode       string   `json:"tls_mode,omitempty"`
	Username      string   `json:"username,omitempty"`
	From          string   `json:"from,omitempty"`
	To            []string `json:"to,omitempty"`
	Password      string   `json:"password,omitempty"`
	ClearPassword bool     `json:"clear_password,omitempty"`
}

// ChannelSecret 加密保存在 secrets_ciphertext 中，按通道 ID 索引。
type ChannelSecret struct {
	Webhook       string `json:"webhook,omitempty"`
	Secret        string `json:"secret,omitempty"`
	EmailPassword string `json:"email_password,omitempty"`
}

type storedConfig struct {
	Config           Config        `json:"config"`
	Email            EmailView     `json:"email"`
	ChannelItems     []ChannelItem `json:"channel_items,omitempty"`
	ChannelsMigrated bool          `json:"channels_migrated,omitempty"`
}
type credentials struct {
	DingTalk       notify.DingTalkConfig    `json:"dingtalk"`
	EmailPassword  string                   `json:"email_password"`
	WeCom          notify.WeComConfig       `json:"wecom"`
	Feishu         notify.FeishuConfig      `json:"feishu"`
	Webhook        notify.WebhookConfig     `json:"webhook"`
	ChannelSecrets map[string]ChannelSecret `json:"channel_secrets,omitempty"`
}
