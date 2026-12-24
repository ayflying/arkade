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
