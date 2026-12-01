package httpx

// csrf.go 实现与反向代理协议无关的跨站写请求（CSRF）双重防线。
//
// ============================ 为什么不用服务端 Origin/Host 比对 ============================
//
// Arkade 通常运行在反向代理后面（Nginx/Caddy/frp 等），代理到 Hub 的一跳是明文 http。
// 浏览器发来的是 https 的 Origin，Hub 看到的却是 http，直接比对协议+Host 会把正常登录
// 一起 403 拦死；而盲信 X-Forwarded-Proto 等于把安全判断交给不可信请求头。
//
// ============================ 现在的两道防线（不依赖代理协议头） ============================
//
// 1. Fetch Metadata（Sec-Fetch-Site）：由现代浏览器在发请求前自行计算并锁定（JS 不可伪造），
//    与反向代理是否做 TLS 终止完全无关。写请求只允许 same-origin 或 none，
//    直接拒绝 cross-site 与 same-site（同时挡住同根域下的兄弟子域攻击）。
// 2. 非简单请求头 / 非简单 Content-Type：当请求携带浏览器上下文头（Sec-Fetch-Site / Origin /
//    Referer）时，必须携带自定义请求头 X-Arkade-Request 或非简单 Content-Type（application/json、
//    application/x-tar、application/octet-stream），阻止 HTML <form>、text/plain 与空体
//    跨站 POST 绕过 CORS 预检。
//
// 非 /api/ 入口（/mcp、/agent/connect）、MCP 内部转发以及纯 Bearer Token 请求不受影响。

import (
	"mime"
	"net/http"
	"strings"

	"arkade/hub/internal/auth"
)

// csrfHeaderName 是前端统一附带的自定义请求头，触发浏览器 CORS 预检。
const csrfHeaderName = "X-Arkade-Request"

// browserMutationAllowed 判断一次请求是否允许继续执行。
// 返回 false 表示疑似跨站或简单表单写请求，应直接返回 403。
func browserMutationAllowed(r *http.Request) bool {
	if !isMutatingMethod(r.Method) {
		return true
	}
	if !strings.HasPrefix(r.URL.Path, "/api/") {
		return true
	}
	// MCP 内部子请求已由 MCP API Key 鉴权，不经浏览器 Cookie。
	if r.Context().Value(mcpInternalKey{}) != nil {
		return true
	}
	// 纯 Bearer 认证且不带会话 Cookie 的非浏览器客户端不受浏览器 CSRF 规则约束。
	if isBearerOnlyRequest(r) {
		return true
	}

	fetchSite := strings.ToLower(strings.TrimSpace(r.Header.Get("Sec-Fetch-Site")))
	if fetchSite != "" && fetchSite != "same-origin" && fetchSite != "none" {
		return false
	}

	// 携带任意浏览器来源上下文头时，要求非简单请求头或非简单 Content-Type。
	hasBrowserContext := fetchSite != "" ||
		strings.TrimSpace(r.Header.Get("Origin")) != "" ||
		strings.TrimSpace(r.Header.Get("Referer")) != ""
	if !hasBrowserContext {
		return true
	}
	if strings.TrimSpace(r.Header.Get(csrfHeaderName)) != "" {
		return true
	}
	return isNonSimpleContentType(r.Header.Get("Content-Type"))
}

func isBearerOnlyRequest(r *http.Request) bool {
	authz := strings.TrimSpace(r.Header.Get("Authorization"))
	if len(authz) < 7 || !strings.EqualFold(authz[:7], "Bearer ") {
		return false
	}
	_, err := r.Cookie(auth.CookieName)
	return err != nil
}

func isNonSimpleContentType(raw string) bool {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return false
	}
	mediaType, _, err := mime.ParseMediaType(raw)
	if err != nil {
		return false
	}
	switch strings.ToLower(mediaType) {
	case "application/json", "application/x-tar", "application/octet-stream":
		return true
	default:
		return false
	}
}
