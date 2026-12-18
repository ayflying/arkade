package monitor

import (
	"testing"

	"arkade/hub/internal/notify"
)

func TestEnsureChannelsMigratedAndMultiInstanceMerge(t *testing.T) {
	// 1. 旧版单实例自动迁移为多实例列表，保留原 ID 与加密凭据。
	data := storedConfig{
		Config: Config{
			DingTalkEnabled: true,
			EmailEnabled:    false,
		},
		Email: EmailView{Host: "smtp.example.com", Port: 587, TLSMode: "starttls", From: "ops@example.com", To: []string{"a@example.com"}},
	}
	secrets := credentials{
		DingTalk:      notify.DingTalkConfig{Webhook: "https://oapi.dingtalk.com/robot/send?access_token=abc", Secret: "SEC123"},
		EmailPassword: "mail-secret-fixture",
	}
	ensureChannelsMigrated(&data, &secrets)
	if !data.ChannelsMigrated || len(data.ChannelItems) != 2 {
		t.Fatalf("应迁移出 2 条旧通道，实际=%+v", data.ChannelItems)
	}
	if data.ChannelItems[0].ID != "dingtalk" || !data.ChannelItems[0].Enabled || secrets.ChannelSecrets["dingtalk"].Secret != "SEC123" {
		t.Fatalf("钉钉迁移数据不符: item=%+v sec=%+v", data.ChannelItems[0], secrets.ChannelSecrets["dingtalk"])
	}
	if data.ChannelItems[1].ID != "email" || data.ChannelItems[1].Enabled || secrets.ChannelSecrets["email"].EmailPassword != "mail-secret-fixture" {
		t.Fatalf("邮件迁移数据不符: item=%+v sec=%+v", data.ChannelItems[1], secrets.ChannelSecrets["email"])
	}

	// 2. 允许同类型添加多个通道（例如两个不同钉钉群）。
	item1, sec1, err := mergeChannelItem(nil, ChannelSecret{}, ChannelItemInput{
		Name:    "运维钉钉群",
		Kind:    "dingtalk",
		Enabled: true,
		Webhook: "https://oapi.dingtalk.com/robot/send?access_token=group1",
		Secret:  "SEC_GROUP_1",
	})
	if err != nil {
		t.Fatalf("创建第 1 个钉钉通道失败: %v", err)
	}
	item2, sec2, err := mergeChannelItem(nil, ChannelSecret{}, ChannelItemInput{
		Name:    "研发钉钉群",
		Kind:    "dingtalk",
		Enabled: false,
		Webhook: "https://oapi.dingtalk.com/robot/send?access_token=group2",
		Secret:  "SEC_GROUP_2",
	})
	if err != nil {
		t.Fatalf("创建第 2 个钉钉通道失败: %v", err)
	}
	if item1.ID == item2.ID || item1.ID == "" || item2.ID == "" {
		t.Fatalf("同类型多个通道必须拥有不同 ID: %q vs %q", item1.ID, item2.ID)
	}
	if sec1.Webhook == sec2.Webhook || sec1.Secret != "SEC_GROUP_1" || sec2.Secret != "SEC_GROUP_2" {
		t.Fatalf("多实例密钥隔离异常")
	}

	// 3. 编辑通道留空保持原密钥；更换 Webhook 地址不重填密钥时自动清除旧密钥。
	updated, updatedSec, err := mergeChannelItem(&item1, sec1, ChannelItemInput{
		Name:    "运维钉钉群-改名",
		Kind:    "wecom", // 编辑时应忽略跨类型改写，固定为原类型 dingtalk
		Enabled: true,
	})
	if err != nil || updated.Kind != "dingtalk" || updatedSec.Webhook != sec1.Webhook || updatedSec.Secret != sec1.Secret {
		t.Fatalf("编辑留空应保持原密钥并锁定类型: item=%+v sec=%+v err=%v", updated, updatedSec, err)
	}

	_, replacedSec, err := mergeChannelItem(&item1, sec1, ChannelItemInput{
		Name:    "运维钉钉群-换群",
		Enabled: true,
		Webhook: "https://oapi.dingtalk.com/robot/send?access_token=newgroup",
	})
	if err != nil || replacedSec.Secret != "" {
		t.Fatalf("更换 Webhook 地址未提供新密钥时必须清除旧密钥: sec=%+v err=%v", replacedSec, err)
	}

	// 4. enabledChannels 优先使用多实例 ChannelIDs。
	got := enabledChannels(Config{DingTalkEnabled: true, ChannelIDs: []string{item1.ID, item2.ID}})
	if len(got) != 2 || got[0] != item1.ID || got[1] != item2.ID {
		t.Fatalf("enabledChannels 应优先返回 ChannelIDs，实际=%v", got)
	}
}
