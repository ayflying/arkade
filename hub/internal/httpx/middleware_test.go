package httpx

// middleware_test.go 验证全局请求日志中间件的过滤与记录行为。

import (
	"bytes"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// TestRequestLoggerSkipsHealthz 验证探活请求不产生访问日志，
// 且业务请求仍照常记录状态码；不依赖数据库，便于本地快速回归。
func TestRequestLoggerSkipsHealthz(t *testing.T) {
	var buf bytes.Buffer
	log := slog.New(slog.NewTextHandler(&buf, &slog.HandlerOptions{Level: slog.LevelInfo}))

	called := 0
	handler := requestLogger(log)(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		called++
		w.WriteHeader(http.StatusOK)
	}))

	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/healthz", nil))
	if rec.Code != http.StatusOK || called != 1 {
		t.Fatalf("探活请求应正常执行：status=%d called=%d", rec.Code, called)
	}
	if line := buf.String(); strings.Contains(line, "msg=\"请求\"") || strings.Contains(line, "/healthz") {
		t.Fatalf("/healthz 不应记录访问日志：%s", line)
	}

	rec = httptest.NewRecorder()
	handler.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/agents", nil))
	if rec.Code != http.StatusOK || called != 2 {
		t.Fatalf("业务请求应正常执行：status=%d called=%d", rec.Code, called)
	}
	if !strings.Contains(buf.String(), "/api/agents") || !strings.Contains(buf.String(), "status=200") {
		t.Fatalf("业务请求访问日志缺失：%s", buf.String())
	}
}

// TestRequestLoggerSkipsRoutinePolling 验证定时轮询标记与非前端固定探活/建连的
// 成功响应不产生访问日志，非 2xx 仍记录，避免 OTLP 遥测流被固定心跳刷屏。
func TestRequestLoggerSkipsRoutinePolling(t *testing.T) {
	var buf bytes.Buffer
	log := slog.New(slog.NewTextHandler(&buf, &slog.HandlerOptions{Level: slog.LevelInfo}))

	handler := requestLogger(log)(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))

	cases := []struct{ path, pollInterval string }{
		{"/api/agents", "5000"},
		{"/api/auth/me", "5000"},
		{"/api/agents/a/container-metrics", "5000"},
		{"/api/agents/a/stacks/web/logs", "2000"},
		{"/agent/connect", ""},
		{"/api/healthz", ""},
	}
	for _, tc := range cases {
		req := httptest.NewRequest(http.MethodGet, tc.path, nil)
		if tc.pollInterval != "" {
			req.Header.Set("X-Poll-Interval", tc.pollInterval)
		}
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, req)
		if rec.Code != http.StatusOK {
			t.Fatalf("请求 %s 应返回 200，实际 %d", tc.path, rec.Code)
		}
		if line := buf.String(); strings.Contains(line, tc.path) {
			t.Fatalf("常规轮询/探活成功响应不应记录访问日志 %s: %s", tc.path, line)
		}
	}

	// 无轮询标记的同路径人工操作仍正常记录，避免掩盖真实访问。
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/agents", nil))
	if !strings.Contains(buf.String(), "/api/agents") {
		t.Fatalf("人工请求仍应记录访问日志: %s", buf.String())
	}
	buf.Reset()

	badHandler := requestLogger(log)(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
	}))
	req := httptest.NewRequest(http.MethodGet, "/api/auth/me", nil)
	req.Header.Set("X-Poll-Interval", "5000")
	rec = httptest.NewRecorder()
	badHandler.ServeHTTP(rec, req)
	if !strings.Contains(buf.String(), "/api/auth/me") || !strings.Contains(buf.String(), "status=401") {
		t.Fatalf("失败响应仍应记录访问日志: %s", buf.String())
	}
}
