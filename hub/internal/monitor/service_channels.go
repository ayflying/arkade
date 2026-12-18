package monitor

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"strings"

	"arkade/hub/internal/notify"
	"arkade/hub/internal/store"
	"github.com/gogf/gf/v2/errors/gerror"
)

const maxMonitorChannels = 50

var channelKindDefaults = map[string]string{
	"dingtalk": "钉钉通知",
	"wecom":    "企业微信通知",
	"feishu":   "飞书通知",
	"webhook":  "通用 Webhook",
	"email":    "邮件通知",
}

func isValidChannelKind(kind string) bool {
	_, ok := channelKindDefaults[kind]
	return ok
}

func newChannelID() string {
	var b [6]byte
	if _, err := rand.Read(b[:]); err != nil {
		return "ch-fallback"
	}
	return "ch-" + hex.EncodeToString(b[:])
}

// ensureChannelsMigrated 将旧版 5 个单实例通道平滑投影为多实例列表（内存态无副作用，写入时落库）。
// 仅在尚未迁移且旧版确有配置或启用时生成对应条目，保留老 ID（dingtalk/wecom/feishu/webhook/email）
// 以便无缝衔接历史投递记录与在途告警状态。
func ensureChannelsMigrated(data *storedConfig, secrets *credentials) {
	if secrets.ChannelSecrets == nil {
		secrets.ChannelSecrets = map[string]ChannelSecret{}
	}
	if data.ChannelsMigrated {
		return
	}
	if len(data.ChannelItems) > 0 {
		data.ChannelsMigrated = true
		return
	}
	addLegacyWebhook := func(kind, webhook, secret string, enabled bool) {
		if webhook == "" && secret == "" && !enabled {
			return
		}
		data.ChannelItems = append(data.ChannelItems, ChannelItem{
			ID:      kind,
			Name:    channelKindDefaults[kind],
			Kind:    kind,
			Enabled: enabled,
		})
		secrets.ChannelSecrets[kind] = ChannelSecret{Webhook: webhook, Secret: secret}
	}
	addLegacyWebhook("dingtalk", secrets.DingTalk.Webhook, secrets.DingTalk.Secret, data.Config.DingTalkEnabled)
	addLegacyWebhook("wecom", secrets.WeCom.Webhook, "", data.Config.WeComEnabled)
	addLegacyWebhook("feishu", secrets.Feishu.Webhook, secrets.Feishu.Secret, data.Config.FeishuEnabled)
	addLegacyWebhook("webhook", secrets.Webhook.URL, secrets.Webhook.Secret, data.Config.WebhookEnabled)
	if data.Email.Host != "" || secrets.EmailPassword != "" || data.Config.EmailEnabled {
		em := data.Email
		if em.To == nil {
			em.To = []string{}
		}
		data.ChannelItems = append(data.ChannelItems, ChannelItem{
			ID:      "email",
			Name:    channelKindDefaults["email"],
			Kind:    "email",
			Enabled: data.Config.EmailEnabled,
			Email:   &em,
		})
		secrets.ChannelSecrets["email"] = ChannelSecret{EmailPassword: secrets.EmailPassword}
	}
	data.ChannelsMigrated = true
}

func buildChannelItemViews(items []ChannelItem, secrets credentials) []ChannelItemView {
	out := make([]ChannelItemView, 0, len(items))
	for _, it := range items {
		sec := secrets.ChannelSecrets[it.ID]
		v := ChannelItemView{
			ID:      it.ID,
			Name:    it.Name,
			Kind:    it.Kind,
			Enabled: it.Enabled,
		}
		if it.Kind == "email" {
			em := EmailView{Port: 587, TLSMode: "starttls", To: []string{}}
			if it.Email != nil {
				em = *it.Email
				if em.To == nil {
					em.To = []string{}
				}
			}
			em.HasPassword = sec.EmailPassword != ""
			v.Email = &em
		} else {
			v.HasWebhook = sec.Webhook != ""
			v.HasSecret = sec.Secret != ""
		}
		out = append(out, v)
	}
	return out
}

func toNotifyChannelConfig(it ChannelItem, sec ChannelSecret) notify.ChannelConfig {
	switch it.Kind {
	case "dingtalk":
		return notify.ChannelConfig{Kind: "dingtalk", DingTalk: notify.DingTalkConfig{Webhook: sec.Webhook, Secret: sec.Secret}}
	case "wecom":
		return notify.ChannelConfig{Kind: "wecom", WeCom: notify.WeComConfig{Webhook: sec.Webhook}}
	case "feishu":
		return notify.ChannelConfig{Kind: "feishu", Feishu: notify.FeishuConfig{Webhook: sec.Webhook, Secret: sec.Secret}}
	case "webhook":
		return notify.ChannelConfig{Kind: "webhook", Webhook: notify.WebhookConfig{URL: sec.Webhook, Secret: sec.Secret}}
	case "email":
		em := EmailView{Port: 587, TLSMode: "starttls", To: []string{}}
		if it.Email != nil {
			em = *it.Email
		}
		return notify.ChannelConfig{Kind: "email", Email: emailConfig(em, sec.EmailPassword)}
	default:
		return notify.ChannelConfig{Kind: it.Kind}
	}
}

func (s *Service) resolveChannelConfig(ctx context.Context, ref string) (notify.ChannelConfig, string, error) {
	_, data, secrets, err := s.load(ctx)
	if err != nil {
		return notify.ChannelConfig{}, "", err
	}
	ensureChannelsMigrated(&data, &secrets)
	for _, it := range data.ChannelItems {
		if it.ID == ref {
			label := it.Name
			// 兼容旧版单实例迁移条目：保留固定类型键（email/dingtalk/...）用于投递记录与前端映射。
			if isValidChannelKind(it.ID) || label == "" {
				label = it.ID
			}
			return toNotifyChannelConfig(it, secrets.ChannelSecrets[it.ID]), label, nil
		}
	}
	// 兜底兼容旧版直接按类型名查询
	switch ref {
	case "dingtalk":
		return notify.ChannelConfig{Kind: ref, DingTalk: secrets.DingTalk}, ref, nil
	case "email":
		return notify.ChannelConfig{Kind: ref, Email: emailConfig(data.Email, secrets.EmailPassword)}, ref, nil
	case "wecom":
		return notify.ChannelConfig{Kind: ref, WeCom: secrets.WeCom}, ref, nil
	case "feishu":
		return notify.ChannelConfig{Kind: ref, Feishu: secrets.Feishu}, ref, nil
	case "webhook":
		return notify.ChannelConfig{Kind: ref, Webhook: secrets.Webhook}, ref, nil
	}
	return notify.ChannelConfig{}, "", gerror.New("通知通道不存在或不受支持")
}

func (s *Service) saveChannelState(ctx context.Context, version int64, data storedConfig, secrets credentials) (ConfigView, error) {
	data.ChannelsMigrated = true
	raw, err := json.Marshal(data)
	if err != nil {
		return ConfigView{}, err
	}
	encrypted, err := s.seal(secrets)
	if err != nil {
		return ConfigView{}, err
	}
	if err := s.db.UpdateMonitorConfig(ctx, store.MonitorConfig{ConfigJSON: string(raw), SecretsCiphertext: encrypted}, version); err != nil {
		return ConfigView{}, err
	}
	return configView(version+1, data, secrets), nil
}

func mergeChannelItem(cur *ChannelItem, curSec ChannelSecret, in ChannelItemInput) (ChannelItem, ChannelSecret, error) {
	name := strings.TrimSpace(in.Name)
	if name == "" || len([]rune(name)) > 64 {
		return ChannelItem{}, ChannelSecret{}, gerror.New("通道名称不能为空且不超过 64 个字符")
	}
	kind := strings.TrimSpace(in.Kind)
	if cur != nil {
		// 编辑态固定原类型，避免跨类型残留不匹配的密钥
		kind = cur.Kind
	}
	if !isValidChannelKind(kind) {
		return ChannelItem{}, ChannelSecret{}, gerror.New("请选择有效的通知通道类型")
	}
	item := ChannelItem{
		ID:      newChannelID(),
		Name:    name,
		Kind:    kind,
		Enabled: in.Enabled,
	}
	if cur != nil {
		item.ID = cur.ID
	}
	sec := curSec

	if kind == "email" {
		prevEmail := EmailView{}
		if cur != nil && cur.Email != nil {
			prevEmail = *cur.Email
		}
		if sec.EmailPassword != "" && !in.ClearPassword && in.Password == "" &&
			(in.Host != prevEmail.Host || in.Port != prevEmail.Port || in.TLSMode != prevEmail.TLSMode || in.Username != prevEmail.Username) {
			return ChannelItem{}, ChannelSecret{}, gerror.New("更换 SMTP 主机、端口、加密方式或账号时必须重新填写密码或明确清除")
		}
		if in.ClearPassword {
			sec.EmailPassword = ""
		}
		if in.Password != "" {
			sec.EmailPassword = in.Password
		}
		to := in.To
		if to == nil {
			to = []string{}
		}
		port := in.Port
		if port == 0 {
			port = 587
		}
		tlsMode := in.TLSMode
		if tlsMode == "" {
			tlsMode = "starttls"
		}
		item.Email = &EmailView{
			Host:     strings.TrimSpace(in.Host),
			Port:     port,
			TLSMode:  tlsMode,
			Username: strings.TrimSpace(in.Username),
			From:     strings.TrimSpace(in.From),
			To:       to,
		}
	} else {
		hasSecret := kind != "wecom"
		sec.Webhook, sec.Secret = applyWebhookSecretUpdate(sec.Webhook, sec.Secret, DingTalkUpdate{
			Webhook:      strings.TrimSpace(in.Webhook),
			Secret:       strings.TrimSpace(in.Secret),
			ClearWebhook: in.ClearWebhook,
			ClearSecret:  in.ClearSecret,
		}, hasSecret)
	}

	// 所有新增/编辑通道均需通过安全校验（校验 URL 白名单、禁止内网/回环地址、SMTP 字段完整等）。
	if err := notify.ValidateChannel(toNotifyChannelConfig(item, sec)); err != nil {
		return ChannelItem{}, ChannelSecret{}, err
	}
	return item, sec, nil
}

// CreateChannel 新增一条通知通道实例（同类型允许添加多个）。
func (s *Service) CreateChannel(ctx context.Context, input ChannelItemInput) (ConfigView, ChannelItemView, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	row, data, secrets, err := s.load(ctx)
	if err != nil {
		return ConfigView{}, ChannelItemView{}, err
	}
	ensureChannelsMigrated(&data, &secrets)
	if len(data.ChannelItems) >= maxMonitorChannels {
		return ConfigView{}, ChannelItemView{}, gerror.New(fmt.Sprintf("通知通道数量不能超过 %d 个", maxMonitorChannels))
	}
	item, sec, err := mergeChannelItem(nil, ChannelSecret{}, input)
	if err != nil {
		return ConfigView{}, ChannelItemView{}, err
	}
	data.ChannelItems = append(data.ChannelItems, item)
	secrets.ChannelSecrets[item.ID] = sec
	view, err := s.saveChannelState(ctx, row.Version, data, secrets)
	if err != nil {
		return ConfigView{}, ChannelItemView{}, err
	}
	return view, buildChannelItemViews([]ChannelItem{item}, secrets)[0], nil
}

// UpdateChannel 编辑指定 ID 的通知通道。
func (s *Service) UpdateChannel(ctx context.Context, channelID string, input ChannelItemInput) (ConfigView, ChannelItemView, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	row, data, secrets, err := s.load(ctx)
	if err != nil {
		return ConfigView{}, ChannelItemView{}, err
	}
	ensureChannelsMigrated(&data, &secrets)
	idx := -1
	for i, it := range data.ChannelItems {
		if it.ID == channelID {
			idx = i
			break
		}
	}
	if idx < 0 {
		return ConfigView{}, ChannelItemView{}, store.ErrNotFound
	}
	cur := data.ChannelItems[idx]
	item, sec, err := mergeChannelItem(&cur, secrets.ChannelSecrets[cur.ID], input)
	if err != nil {
		return ConfigView{}, ChannelItemView{}, err
	}
	data.ChannelItems[idx] = item
	secrets.ChannelSecrets[item.ID] = sec
	view, err := s.saveChannelState(ctx, row.Version, data, secrets)
	if err != nil {
		return ConfigView{}, ChannelItemView{}, err
	}
	return view, buildChannelItemViews([]ChannelItem{item}, secrets)[0], nil
}

// ToggleChannel 快速开启或关闭指定通知通道，不改动已保存凭据。
func (s *Service) ToggleChannel(ctx context.Context, channelID string, enabled bool) (ConfigView, ChannelItemView, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	row, data, secrets, err := s.load(ctx)
	if err != nil {
		return ConfigView{}, ChannelItemView{}, err
	}
	ensureChannelsMigrated(&data, &secrets)
	idx := -1
	for i, it := range data.ChannelItems {
		if it.ID == channelID {
			idx = i
			break
		}
	}
	if idx < 0 {
		return ConfigView{}, ChannelItemView{}, store.ErrNotFound
	}
	item := data.ChannelItems[idx]
	if enabled {
		if err := notify.ValidateChannel(toNotifyChannelConfig(item, secrets.ChannelSecrets[item.ID])); err != nil {
			return ConfigView{}, ChannelItemView{}, err
		}
	}
	data.ChannelItems[idx].Enabled = enabled
	view, err := s.saveChannelState(ctx, row.Version, data, secrets)
	if err != nil {
		return ConfigView{}, ChannelItemView{}, err
	}
	return view, buildChannelItemViews([]ChannelItem{data.ChannelItems[idx]}, secrets)[0], nil
}

// DeleteChannel 删除指定 ID 的通知通道，并立即抹除其加密凭据。
func (s *Service) DeleteChannel(ctx context.Context, channelID string) (ConfigView, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	row, data, secrets, err := s.load(ctx)
	if err != nil {
		return ConfigView{}, err
	}
	ensureChannelsMigrated(&data, &secrets)
	idx := -1
	for i, it := range data.ChannelItems {
		if it.ID == channelID {
			idx = i
			break
		}
	}
	if idx < 0 {
		return ConfigView{}, store.ErrNotFound
	}
	data.ChannelItems = append(data.ChannelItems[:idx], data.ChannelItems[idx+1:]...)
	delete(secrets.ChannelSecrets, channelID)
	return s.saveChannelState(ctx, row.Version, data, secrets)
}
