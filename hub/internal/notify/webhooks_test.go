package notify

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"testing"
)

func jsonResponse(status int, body string) *http.Response {
	return &http.Response{
		StatusCode: status,
		Header:     http.Header{"Content-Type": []string{"application/json"}},
		Body:       io.NopCloser(strings.NewReader(body)),
	}
}

func TestValidateWeComFeishuAndWebhookURLs(t *testing.T) {
	// 企业微信合法/非法用例
	if err := ValidateChannel(ChannelConfig{Kind: "wecom", WeCom: WeComConfig{Webhook: "https://qyapi.weixin.qq.com/cgi-bin/webhook/send?key=abc_123-XYZ"}}); err != nil {
		t.Fatalf("合法企业微信地址被拒绝: %v", err)
	}
	for _, bad := range []string{
		"http://qyapi.weixin.qq.com/cgi-bin/webhook/send?key=abc",
		"https://qyapi.weixin.qq.com.evil/cgi-bin/webhook/send?key=abc",
		"https://qyapi.weixin.qq.com/cgi-bin/webhook/send?key=abc&extra=1",
		"https://qyapi.weixin.qq.com/cgi-bin/webhook/send?key=abc#frag",
	} {
		if ValidateChannel(ChannelConfig{Kind: "wecom", WeCom: WeComConfig{Webhook: bad}}) == nil {
			t.Fatalf("非法企业微信地址应被拒绝: %s", bad)
		}
	}

	// 飞书合法/非法用例
	if err := ValidateChannel(ChannelConfig{Kind: "feishu", Feishu: FeishuConfig{Webhook: "https://open.feishu.cn/open-apis/bot/v2/hook/hook_token-1"}}); err != nil {
		t.Fatalf("合法飞书地址被拒绝: %v", err)
	}
	if err := ValidateChannel(ChannelConfig{Kind: "feishu", Feishu: FeishuConfig{Webhook: "https://open.larksuite.com/open-apis/bot/v2/hook/hook_token-2"}}); err != nil {
		t.Fatalf("合法 Lark 地址被拒绝: %v", err)
	}
	for _, bad := range []string{
		"http://open.feishu.cn/open-apis/bot/v2/hook/abc",
		"https://open.feishu.cn/open-apis/bot/v2/hook/abc/extra",
		"https://open.feishu.cn/open-apis/bot/v2/hook/abc?x=1",
	} {
		if ValidateChannel(ChannelConfig{Kind: "feishu", Feishu: FeishuConfig{Webhook: bad}}) == nil {
			t.Fatalf("非法飞书地址应被拒绝: %s", bad)
		}
	}

	// 通用 Webhook 合法/SSRF 拦截用例
	if err := ValidateChannel(ChannelConfig{Kind: "webhook", Webhook: WebhookConfig{URL: "https://hooks.example.com/arkade/alert"}}); err != nil {
		t.Fatalf("合法通用 Webhook 被拒绝: %v", err)
	}
	for _, bad := range []string{
		"ftp://hooks.example.com/a",
		"https://user:pass@hooks.example.com/a",
		"http://127.0.0.1:8080/hook",
		"http://localhost:8080/hook",
		"http://169.254.169.254/latest/meta-data/",
		"http://[::1]:8080/hook",
	} {
		if ValidateChannel(ChannelConfig{Kind: "webhook", Webhook: WebhookConfig{URL: bad}}) == nil {
			t.Fatalf("非法或本机回环 Webhook 应被拒绝: %s", bad)
		}
	}
}

func TestSendWeComFeishuAndWebhookPayloadsAndSignatures(t *testing.T) {
	// 1. 企业微信
	var gotWeCom map[string]any
	sWeCom := &DefaultSender{httpClient: &http.Client{Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
		_ = json.NewDecoder(r.Body).Decode(&gotWeCom)
		return jsonResponse(http.StatusOK, `{"errcode":0,"errmsg":"ok"}`), nil
	})}}
	if err := sWeCom.Send(context.Background(), ChannelConfig{
		Kind:  "wecom",
		WeCom: WeComConfig{Webhook: "https://qyapi.weixin.qq.com/cgi-bin/webhook/send?key=secret-key-1"},
	}, Message{Title: "告警", Body: "CPU 过高"}); err != nil {
		t.Fatalf("企业微信发送失败: %v", err)
	}
	if gotWeCom["msgtype"] != "markdown" {
		t.Fatalf("企业微信载荷异常: %+v", gotWeCom)
	}

	// 2. 飞书带签名校验
	var gotFeishu map[string]any
	sFeishu := &DefaultSender{httpClient: &http.Client{Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
		_ = json.NewDecoder(r.Body).Decode(&gotFeishu)
		return jsonResponse(http.StatusOK, `{"code":0,"msg":"success"}`), nil
	})}}
	if err := sFeishu.Send(context.Background(), ChannelConfig{
		Kind:   "feishu",
		Feishu: FeishuConfig{Webhook: "https://open.feishu.cn/open-apis/bot/v2/hook/tok-123", Secret: "feishu-sec"},
	}, Message{Title: "告警", Body: "容器异常"}); err != nil {
		t.Fatalf("飞书发送失败: %v", err)
	}
	ts, _ := gotFeishu["timestamp"].(string)
	sign, _ := gotFeishu["sign"].(string)
	mac := hmac.New(sha256.New, []byte(ts+"\n"+"feishu-sec"))
	wantSign := base64.StdEncoding.EncodeToString(mac.Sum(nil))
	if sign != wantSign {
		t.Fatalf("飞书签名不匹配: got=%q want=%q", sign, wantSign)
	}

	// 3. 通用 Webhook 带 HMAC-SHA256 签名头校验
	var gotHeaderSig, gotHeaderTS string
	var gotBody []byte
	sHook := &DefaultSender{httpClient: &http.Client{Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
		gotHeaderTS = r.Header.Get("X-Arkade-Timestamp")
		gotHeaderSig = r.Header.Get("X-Arkade-Signature")
		gotBody, _ = io.ReadAll(r.Body)
		return jsonResponse(http.StatusAccepted, `{"accepted":true}`), nil
	})}}
	if err := sHook.Send(context.Background(), ChannelConfig{
		Kind:    "webhook",
		Webhook: WebhookConfig{URL: "https://hooks.example.com/arkade", Secret: "hook-secret"},
	}, Message{Title: "恢复通知", Body: "已恢复"}); err != nil {
		t.Fatalf("通用 Webhook 发送失败: %v", err)
	}
	hmacHook := hmac.New(sha256.New, []byte("hook-secret"))
	_, _ = hmacHook.Write([]byte(gotHeaderTS + "."))
	_, _ = hmacHook.Write(gotBody)
	wantHookSig := "sha256=" + hex.EncodeToString(hmacHook.Sum(nil))
	if gotHeaderSig != wantHookSig {
		t.Fatalf("通用 Webhook 签名头不匹配: got=%q want=%q", gotHeaderSig, wantHookSig)
	}
}
