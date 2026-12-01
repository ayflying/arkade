package httpx

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// TestBrowserMutationCSRFDefense 验证反向代理无关的双重 CSRF 防线。
func TestBrowserMutationCSRFDefense(t *testing.T) {
	cases := []struct {
		name        string
		method      string
		path        string
		origin      string
		referer     string
		fetchSite   string
		contentType string
		customHdr   string
		authz       string
		mcpInternal bool
		wantAllowed bool
	}{
		{
			name:        "反代后正常同源前端登录（含自定义头与JSON）",
			method:      http.MethodPost,
			path:        "/api/auth/login",
			origin:      "https://arkade.example",
			fetchSite:   "same-origin",
			contentType: "application/json",
			customHdr:   "1",
			wantAllowed: true,
		},
		{
			name:        "反代后同源空体POST带自定义头（如启停容器/登出）",
			method:      http.MethodPost,
			path:        "/api/auth/logout",
			origin:      "https://arkade.example",
			fetchSite:   "same-origin",
			customHdr:   "1",
			wantAllowed: true,
		},
		{
			name:        "同源镜像tar流上传带自定义头",
			method:      http.MethodPost,
			path:        "/api/agents/a1/images/import",
			origin:      "https://arkade.example",
			fetchSite:   "same-origin",
			contentType: "application/x-tar",
			customHdr:   "1",
			wantAllowed: true,
		},
		{
			name:        "跨站Sec-Fetch-Site直接拒绝（即使带JSON和自定义头）",
			method:      http.MethodPost,
			path:        "/api/agents/a1/disable",
			origin:      "https://evil.example",
			fetchSite:   "cross-site",
			contentType: "application/json",
			customHdr:   "1",
			wantAllowed: false,
		},
		{
			name:        "同根域兄弟子域same-site写请求拒绝",
			method:      http.MethodPost,
			path:        "/api/agents/a1/disable",
			origin:      "https://sub.example.com",
			fetchSite:   "same-site",
			contentType: "application/json",
			customHdr:   "1",
			wantAllowed: false,
		},
		{
			name:        "旧浏览器跨站text/plain简单请求无自定义头拒绝",
			method:      http.MethodPost,
			path:        "/api/agents/a1/disable",
			origin:      "https://evil.example",
			contentType: "text/plain",
			wantAllowed: false,
		},
		{
			name:        "旧浏览器跨站表单POST无自定义头拒绝",
			method:      http.MethodPost,
			path:        "/api/auth/register",
			origin:      "null",
			contentType: "application/x-www-form-urlencoded",
			wantAllowed: false,
		},
		{
			name:        "携带Referer的空体简单POST无自定义头拒绝",
			method:      http.MethodPost,
			path:        "/api/agents/a1/token/reset",
			referer:     "https://evil.example/poc.html",
			wantAllowed: false,
		},
		{
			name:        "GET跨站跳转（如OIDC回调）放行",
			method:      http.MethodGet,
			path:        "/api/auth/oidc/callback",
			fetchSite:   "cross-site",
			wantAllowed: true,
		},
		{
			name:        "MCP协议入口不受浏览器CSRF限制",
			method:      http.MethodPost,
			path:        "/mcp",
			origin:      "https://client.example",
			fetchSite:   "cross-site",
			contentType: "application/json",
			wantAllowed: true,
		},
		{
			name:        "MCP内部转发子请求放行",
			method:      http.MethodPost,
			path:        "/api/agents/a1/containers/c1/stop",
			fetchSite:   "cross-site",
			mcpInternal: true,
			wantAllowed: true,
		},
		{
			name:        "纯Bearer客户端写请求放行",
			method:      http.MethodPost,
			path:        "/api/agents/a1/disable",
			fetchSite:   "cross-site",
			authz:       "Bearer ark_secret_token",
			wantAllowed: true,
		},
		{
			name:        "非浏览器Go/curl客户端无Origin和Sec-Fetch-Site放行",
			method:      http.MethodPost,
			path:        "/api/auth/logout",
			wantAllowed: true,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			r := httptest.NewRequest(tc.method, "http://arkade.example"+tc.path, strings.NewReader("{}"))
			if tc.origin != "" {
				r.Header.Set("Origin", tc.origin)
			}
			if tc.referer != "" {
				r.Header.Set("Referer", tc.referer)
			}
			if tc.fetchSite != "" {
				r.Header.Set("Sec-Fetch-Site", tc.fetchSite)
			}
			if tc.contentType != "" {
				r.Header.Set("Content-Type", tc.contentType)
			}
			if tc.customHdr != "" {
				r.Header.Set(csrfHeaderName, tc.customHdr)
			}
			if tc.authz != "" {
				r.Header.Set("Authorization", tc.authz)
			}
			if tc.mcpInternal {
				r = r.WithContext(context.WithValue(r.Context(), mcpInternalKey{}, mcpActor{}))
			}
			if got := browserMutationAllowed(r); got != tc.wantAllowed {
				t.Fatalf("browserMutationAllowed=%v, want %v", got, tc.wantAllowed)
			}
		})
	}
}

// TestSecurityHeadersKeepHardening 确认安全响应头完整，同时跨站写请求返回 403 且仍带安全头。
func TestSecurityHeadersKeepHardening(t *testing.T) {
	h := securityHeaders(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusNoContent)
	}))

	// 合法同源请求正常放行并携带安全头
	rec := httptest.NewRecorder()
	r := httptest.NewRequest(http.MethodPost, "http://arkade.example/api/auth/login", strings.NewReader("{}"))
	r.Header.Set("Origin", "https://arkade.example")
	r.Header.Set("Sec-Fetch-Site", "same-origin")
	r.Header.Set("Content-Type", "application/json")
	r.Header.Set(csrfHeaderName, "1")
	h.ServeHTTP(rec, r)
	if rec.Code != http.StatusNoContent {
		t.Fatalf("合法同源请求不应被拦截：%d %s", rec.Code, rec.Body.String())
	}
	for header, want := range map[string]string{
		"X-Content-Type-Options": "nosniff",
		"X-Frame-Options":        "DENY",
		"Referrer-Policy":        "same-origin",
	} {
		if got := rec.Header().Get(header); got != want {
			t.Fatalf("%s=%q want %q", header, got, want)
		}
	}

	// 跨站写请求返回 403 且同样携带安全响应头
	recBad := httptest.NewRecorder()
	rBad := httptest.NewRequest(http.MethodPost, "http://arkade.example/api/agents/a1/disable", strings.NewReader(""))
	rBad.Header.Set("Origin", "https://evil.example")
	rBad.Header.Set("Sec-Fetch-Site", "cross-site")
	h.ServeHTTP(recBad, rBad)
	if recBad.Code != http.StatusForbidden {
		t.Fatalf("跨站写请求应返回 403，实际 %d %s", recBad.Code, recBad.Body.String())
	}
	if got := recBad.Header().Get("X-Frame-Options"); got != "DENY" {
		t.Fatalf("被拦截响应也应携带 X-Frame-Options=DENY，实际 %q", got)
	}
}

func TestPasswordChangeGateAllowlist(t *testing.T) {
	for _, path := range []string{"/api/auth/me", "/api/auth/logout", "/api/account", "/api/account/password"} {
		if !passwordChangeAllowed(path) {
			t.Fatalf("blocked recovery: %s", path)
		}
	}
	for _, path := range []string{"/api/settings", "/api/agents", "/api/account/identities", "/api/account/password/../identities", "/api/account/password/"} {
		if passwordChangeAllowed(path) {
			t.Fatalf("allowed resource before password change: %s", path)
		}
	}
}
