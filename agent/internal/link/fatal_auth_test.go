package link

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"arkade/agent/internal/runtime"
	"arkade/protocol/envelope"
)

// TestRunStopsImmediatelyOnUnauthorized 验证设备离线被删后，再次启动收到 HTTP 401 会立刻报异常退出且绝不重试。
func TestRunStopsImmediatelyOnUnauthorized(t *testing.T) {
	var hits atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		http.Error(w, "unauthorized", http.StatusUnauthorized)
	}))
	defer srv.Close()

	a, err := New(Options{
		HubURL:      srv.URL,
		Token:       "deleted-token",
		Runtime:     runtime.NewNone(""),
		Dispatch:    func(context.Context, *envelope.Envelope) *envelope.Envelope { return nil },
		SeedBackoff: 5 * time.Millisecond,
	})
	if err != nil {
		t.Fatal(err)
	}

	ctx, cancel := context.WithTimeout(t.Context(), 2*time.Second)
	defer cancel()
	runErr := a.Run(ctx)
	if runErr == nil || !strings.Contains(runErr.Error(), "HTTP 401") {
		t.Fatalf("期望返回 401 致命认证错误，实际: %v", runErr)
	}
	if got := hits.Load(); got != 1 {
		t.Fatalf("401 后不得重试，实际请求次数 %d", got)
	}
}

// TestRunStopsImmediatelyOnFatalSessionClose 验证在线收到 Hub 发来的 fatal=true 关闭事件后停止重试并报错退出。
func TestRunStopsImmediatelyOnFatalSessionClose(t *testing.T) {
	var connectHits atomic.Int32
	mux := http.NewServeMux()
	mux.HandleFunc(envelope.AgentDiscoveryPath, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(envelope.AgentDiscovery{ConnectPath: envelope.AgentConnectPath})
	})
	mux.HandleFunc(envelope.AgentConnectPath, func(w http.ResponseWriter, r *http.Request) {
		connectHits.Add(1)
		conn, err := upgrader.Upgrade(w, r, nil)
		if err != nil {
			return
		}
		defer conn.Close()

		var hello envelope.Envelope
		if err := conn.ReadJSON(&hello); err != nil {
			return
		}
		ack, _ := envelope.NewResponse(&hello, envelope.HelloAckPayload{
			AgentID:      "a1",
			HubVersion:   "test",
			HeartbeatSec: 30,
		})
		_ = conn.WriteJSON(ack)

		// 模拟 Hub 删除服务器下发带 fatal=true 的 session.close。
		closeEvt, _ := envelope.NewEvent("close-a1", methodSessionClose, "a1", map[string]any{
			"reason": "该服务器记录已被管理员移除",
			"fatal":  true,
		})
		_ = conn.WriteJSON(closeEvt)
		time.Sleep(100 * time.Millisecond)
	})
	srv := httptest.NewServer(mux)
	defer srv.Close()

	a, err := New(Options{
		HubURL:      srv.URL,
		Token:       "valid-token",
		Runtime:     runtime.NewNone(""),
		Dispatch: func(_ context.Context, req *envelope.Envelope) *envelope.Envelope {
			return envelope.NewErrorResponse(req, envelope.NewError(envelope.CodeUnsupported, "unsupported"))
		},
		SeedBackoff: 5 * time.Millisecond,
	})
	if err != nil {
		t.Fatal(err)
	}

	ctx, cancel := context.WithTimeout(t.Context(), 3*time.Second)
	defer cancel()
	runErr := a.Run(ctx)
	if runErr == nil || !strings.Contains(runErr.Error(), "已被管理员移除") {
		t.Fatalf("期望收到 fatal session.close 后返回致命错误，实际: %v", runErr)
	}
	if got := connectHits.Load(); got != 1 {
		t.Fatalf("fatal session.close 后不得重连，实际连接次数 %d", got)
	}
}
