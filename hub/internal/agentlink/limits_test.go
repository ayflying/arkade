package agentlink

import (
	"context"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/gorilla/websocket"

	"arkade/protocol/envelope"
)

type noopLifecycleHandler struct{}

func (noopLifecycleHandler) OnAgentHello(context.Context, string, envelope.HelloPayload) error {
	return nil
}
func (noopLifecycleHandler) OnAgentHeartbeat(context.Context, envelope.HeartbeatPayload)       {}
func (noopLifecycleHandler) OnAgentSnapshot(context.Context, string, []envelope.ContainerSummary) {}
func (noopLifecycleHandler) OnAgentDisconnected(context.Context, string)                       {}

func startAgentlinkTestServer(t *testing.T) (*Registry, string) {
	t.Helper()
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	reg := NewRegistry()
	srv := NewServer(reg, "test-token", "0.2.1", noopLifecycleHandler{}, log)
	ts := httptest.NewServer(http.HandlerFunc(srv.HandleConnect))
	t.Cleanup(ts.Close)
	wsURL := "ws" + strings.TrimPrefix(ts.URL, "http")
	return reg, wsURL
}

// TestOversizedFrameRejectedDuringAndAfterHandshake 验证握手阶段与建连后均严格执行 WebSocket 帧大小上限。
func TestOversizedFrameRejectedDuringAndAfterHandshake(t *testing.T) {
	prevLimit := maxFrameReadBytes
	maxFrameReadBytes = 1024
	defer func() { maxFrameReadBytes = prevLimit }()

	reg, wsURL := startAgentlinkTestServer(t)

	t.Run("握手阶段超大帧被立刻断开", func(t *testing.T) {
		hdr := http.Header{"Authorization": []string{"Bearer test-token"}}
		ws, _, err := websocket.DefaultDialer.Dial(wsURL, hdr)
		if err != nil {
			t.Fatalf("拨号失败: %v", err)
		}
		defer func() { _ = ws.Close() }()

		oversized := strings.Repeat("A", 2048)
		_ = ws.WriteMessage(websocket.TextMessage, []byte(oversized))

		_ = ws.SetReadDeadline(time.Now().Add(2 * time.Second))
		if _, _, err := ws.ReadMessage(); err == nil {
			t.Fatal("握手发送超大帧后服务端应断开连接")
		}
		if reg.Count() != 0 {
			t.Fatalf("超大握手帧不应登记在线节点，count=%d", reg.Count())
		}
	})

	t.Run("建连后发送超大帧触发断连并移出注册表", func(t *testing.T) {
		hdr := http.Header{
			"Authorization":        []string{"Bearer test-token"},
			envelope.HeaderAgentID: []string{"agent-limit-test"},
		}
		ws, _, err := websocket.DefaultDialer.Dial(wsURL, hdr)
		if err != nil {
			t.Fatalf("拨号失败: %v", err)
		}
		defer func() { _ = ws.Close() }()

		hello, err := envelope.NewRequest("h1", envelope.MethodHello, "agent", envelope.HelloPayload{
			Hostname:     "node-1",
			AgentVersion: "0.2.1",
		})
		if err != nil {
			t.Fatal(err)
		}
		if err := ws.WriteJSON(hello); err != nil {
			t.Fatalf("发送 hello 失败: %v", err)
		}
		var ack envelope.Envelope
		_ = ws.SetReadDeadline(time.Now().Add(2 * time.Second))
		if err := ws.ReadJSON(&ack); err != nil {
			t.Fatalf("读取 ack 失败: %v", err)
		}
		if !reg.IsOnline("agent-limit-test") {
			t.Fatal("握手成功后节点应在线")
		}

		// 发送超过 1024 字节的帧
		_ = ws.WriteMessage(websocket.TextMessage, []byte(strings.Repeat("B", 2048)))

		deadline := time.Now().Add(2 * time.Second)
		for time.Now().Before(deadline) {
			if !reg.IsOnline("agent-limit-test") {
				return
			}
			time.Sleep(15 * time.Millisecond)
		}
		t.Fatal("建连后发送超大帧，服务端未断开并移出注册表")
	})
}

// TestWriteLoopClosesOnWriteDeadlineTimeout 验证半开/不读的对端会在 writeWait 超时后被自动断开。
func TestWriteLoopClosesOnWriteDeadlineTimeout(t *testing.T) {
	prevWait := writeWait
	writeWait = 80 * time.Millisecond
	defer func() { writeWait = prevWait }()

	upgrader := websocket.Upgrader{CheckOrigin: func(*http.Request) bool { return true }}
	serverConnCh := make(chan *websocket.Conn, 1)
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		c, err := upgrader.Upgrade(w, r, nil)
		if err != nil {
			return
		}
		serverConnCh <- c
	}))
	defer ts.Close()

	client, _, err := websocket.DefaultDialer.Dial("ws"+strings.TrimPrefix(ts.URL, "http"), nil)
	if err != nil {
		t.Fatalf("拨号失败: %v", err)
	}
	defer func() { _ = client.Close() }()

	srvWS := <-serverConnCh
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	conn := newConnection("agent-slow", srvWS, log)

	done := make(chan struct{})
	go func() {
		conn.writeLoop()
		close(done)
	}()

	// 客户端故意不读任何数据，持续灌入大包填满内核 TCP 发送缓冲区，触发 writeWait 超时。
	payload := make([]byte, 256<<10)
	for i := range payload {
		payload[i] = 'x'
	}
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		select {
		case <-done:
			// writeLoop 已因写超时退出并关闭连接
			select {
			case <-conn.closeCh:
				return
			default:
				t.Fatal("writeLoop 退出后应已关闭 closeCh")
			}
		case conn.enqueue <- payload:
		default:
			time.Sleep(10 * time.Millisecond)
		}
	}
	t.Fatal("写循环未在 writeWait 超时后退出并关闭连接")
}
