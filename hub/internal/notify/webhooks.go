package notify

// webhooks.go 实现企业微信、飞书与通用 Webhook 三个通知通道的校验与发送。
//
// 安全边界与钉钉通道一致：
//   - 禁止跟随 HTTP 重定向（避免绕过目标校验）；
//   - 响应体严格限制在 64 KiB 以内；
//   - 错误消息绝不回显 Webhook URL、密钥、签名或远端响应原文。

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"io"
	"net"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/gogf/gf/v2/errors/gerror"
)

// WeComConfig 是企业微信群机器人配置。
type WeComConfig struct {
	Webhook string `json:"webhook"`
}

// FeishuConfig 是飞书 / Lark 自定义机器人配置。
type FeishuConfig struct {
	Webhook string `json:"webhook"`
	Secret  string `json:"secret"`
}

// WebhookConfig 是通用 HTTP Webhook 通知配置。
type WebhookConfig struct {
	URL    string `json:"url"`
	Secret string `json:"secret"`
}

func isSafeToken(token string) bool {
	if token == "" || len(token) > 1024 {
		return false
	}
	return strings.IndexFunc(token, func(r rune) bool {
		return !(r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || r == '_' || r == '-')
	}) < 0
}

func wecomWebhookURL(raw string) (*url.URL, error) {
	u, err := url.Parse(raw)
	if err != nil || u.Scheme != "https" || u.Host != "qyapi.weixin.qq.com" || u.User != nil || u.Opaque != "" || u.Path != "/cgi-bin/webhook/send" || u.RawPath != "" || u.Fragment != "" || strings.Contains(raw, "#") || u.ForceQuery {
		return nil, gerror.New("企业微信 Webhook 必须为官方 HTTPS 机器人地址")
	}
	q, err := url.ParseQuery(u.RawQuery)
	if err != nil || len(q) != 1 || len(q["key"]) != 1 || !isSafeToken(q.Get("key")) {
		return nil, gerror.New("企业微信 Webhook key 参数无效")
	}
	return u, nil
}

func feishuWebhookURL(raw string) (*url.URL, error) {
	u, err := url.Parse(raw)
	if err != nil || u.Scheme != "https" || (u.Host != "open.feishu.cn" && u.Host != "open.larksuite.com") || u.User != nil || u.Opaque != "" || u.RawPath != "" || u.RawQuery != "" || u.Fragment != "" || strings.Contains(raw, "#") || u.ForceQuery {
		return nil, gerror.New("飞书 Webhook 必须为官方 HTTPS 机器人地址")
	}
	const prefix = "/open-apis/bot/v2/hook/"
	if !strings.HasPrefix(u.Path, prefix) {
		return nil, gerror.New("飞书 Webhook 路径无效")
	}
	token := strings.TrimPrefix(u.Path, prefix)
	if strings.Contains(token, "/") || !isSafeToken(token) {
		return nil, gerror.New("飞书 Webhook token 无效")
	}
	return u, nil
}

func genericWebhookURL(raw string) (*url.URL, error) {
	if raw == "" || len(raw) > 2048 || hasControl(raw) || strings.TrimSpace(raw) != raw {
		return nil, gerror.New("通用 Webhook 地址无效")
	}
	u, err := url.Parse(raw)
	if err != nil || (u.Scheme != "https" && u.Scheme != "http") || u.Host == "" || u.User != nil || u.Opaque != "" || u.Fragment != "" || strings.Contains(raw, "#") {
		return nil, gerror.New("通用 Webhook 必须为合法的 HTTP/HTTPS 地址且不含凭据或片段")
	}
	host := strings.ToLower(u.Hostname())
	if host == "" || host == "localhost" || strings.HasSuffix(host, ".localhost") {
		return nil, gerror.New("通用 Webhook 不允许指向本机回环地址")
	}
	if ip := net.ParseIP(host); ip != nil {
		if ip.IsLoopback() || ip.IsLinkLocalUnicast() || ip.IsLinkLocalMulticast() || ip.IsUnspecified() {
			return nil, gerror.New("通用 Webhook 不允许指向回环或链路本地地址")
		}
	}
	return u, nil
}

func (s *DefaultSender) postJSON(ctx context.Context, targetURL string, payload []byte, extraHeaders map[string]string, label string) (int, []byte, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, targetURL, bytes.NewReader(payload))
	if err != nil {
		return 0, nil, sendError(ctx, "构造"+label+"请求")
	}
	req.Header.Set("Content-Type", "application/json; charset=utf-8")
	for k, v := range extraHeaders {
		req.Header.Set(k, v)
	}
	client := http.Client{Timeout: sendTimeout}
	if s != nil && s.httpClient != nil {
		client = *s.httpClient
		client.Timeout = sendTimeout
	}
	client.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	resp, err := client.Do(req)
	if err != nil {
		return 0, nil, sendError(ctx, label+"请求")
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, maxResponse+1))
	if err != nil {
		return 0, nil, sendError(ctx, "读取"+label+"响应")
	}
	if len(body) > maxResponse {
		return 0, nil, gerror.New(label + "响应过大")
	}
	return resp.StatusCode, body, nil
}

func (s *DefaultSender) sendWeCom(ctx context.Context, cfg WeComConfig, msg Message) error {
	u, err := wecomWebhookURL(cfg.Webhook)
	if err != nil {
		return err
	}
	content := msg.Title
	if msg.Body != "" {
		content = "**" + msg.Title + "**\n" + msg.Body
	}
	payload, err := json.Marshal(map[string]any{
		"msgtype":  "markdown",
		"markdown": map[string]string{"content": content},
	})
	if err != nil {
		return sendError(ctx, "构造企业微信消息")
	}
	status, body, err := s.postJSON(ctx, u.String(), payload, nil, "企业微信")
	if err != nil {
		return err
	}
	if status != http.StatusOK {
		return gerror.Newf("企业微信 HTTP 状态异常（%d）", status)
	}
	var res struct {
		ErrCode *int `json:"errcode"`
	}
	if json.Unmarshal(body, &res) != nil || res.ErrCode == nil {
		return gerror.New("企业微信响应格式无效")
	}
	if *res.ErrCode != 0 {
		return gerror.Newf("企业微信业务错误（%d）", *res.ErrCode)
	}
	return nil
}

func (s *DefaultSender) sendFeishu(ctx context.Context, cfg FeishuConfig, msg Message) error {
	u, err := feishuWebhookURL(cfg.Webhook)
	if err != nil {
		return err
	}
	text := msg.Title
	if msg.Body != "" {
		text = msg.Title + "\n\n" + msg.Body
	}
	bodyMap := map[string]any{
		"msg_type": "text",
		"content":  map[string]string{"text": text},
	}
	if cfg.Secret != "" {
		// 飞书官方签名算法：key = timestamp + "\n" + secret，对空消息做 HMAC-SHA256 后 Base64。
		ts := strconv.FormatInt(time.Now().Unix(), 10)
		mac := hmac.New(sha256.New, []byte(ts+"\n"+cfg.Secret))
		bodyMap["timestamp"] = ts
		bodyMap["sign"] = base64.StdEncoding.EncodeToString(mac.Sum(nil))
	}
	payload, err := json.Marshal(bodyMap)
	if err != nil {
		return sendError(ctx, "构造飞书消息")
	}
	status, body, err := s.postJSON(ctx, u.String(), payload, nil, "飞书")
	if err != nil {
		return err
	}
	if status != http.StatusOK {
		return gerror.Newf("飞书 HTTP 状态异常（%d）", status)
	}
	var res struct {
		Code       *int `json:"code"`
		StatusCode *int `json:"StatusCode"`
	}
	if json.Unmarshal(body, &res) != nil || (res.Code == nil && res.StatusCode == nil) {
		return gerror.New("飞书响应格式无效")
	}
	if (res.Code != nil && *res.Code != 0) || (res.StatusCode != nil && *res.StatusCode != 0) {
		code := 0
		if res.Code != nil && *res.Code != 0 {
			code = *res.Code
		} else if res.StatusCode != nil {
			code = *res.StatusCode
		}
		return gerror.Newf("飞书业务错误（%d）", code)
	}
	return nil
}

func (s *DefaultSender) sendWebhook(ctx context.Context, cfg WebhookConfig, msg Message) error {
	u, err := genericWebhookURL(cfg.URL)
	if err != nil {
		return err
	}
	now := time.Now().Unix()
	payload, err := json.Marshal(map[string]any{
		"source":  "arkade",
		"title":   msg.Title,
		"body":    msg.Body,
		"sent_at": now,
	})
	if err != nil {
		return sendError(ctx, "构造 Webhook 消息")
	}
	headers := map[string]string{
		"X-Arkade-Timestamp": strconv.FormatInt(now, 10),
	}
	if cfg.Secret != "" {
		mac := hmac.New(sha256.New, []byte(cfg.Secret))
		_, _ = mac.Write([]byte(headers["X-Arkade-Timestamp"] + "."))
		_, _ = mac.Write(payload)
		headers["X-Arkade-Signature"] = "sha256=" + hex.EncodeToString(mac.Sum(nil))
	}
	status, _, err := s.postJSON(ctx, u.String(), payload, headers, "Webhook")
	if err != nil {
		return err
	}
	if status < 200 || status >= 300 {
		return gerror.Newf("Webhook HTTP 状态异常（%d）", status)
	}
	return nil
}
