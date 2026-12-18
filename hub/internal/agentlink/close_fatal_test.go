package agentlink

import (
	"encoding/json"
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

func TestRegistryCloseFatalSendsFatalCloseEvent(t *testing.T) {
	reg := NewRegistry()
	upgrader := websocket.Upgrader{CheckOrigin: func(*http.Request) bool { return true }}
	registered := make(chan struct{})
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		ws, err := upgrader.Upgrade(w, r, nil)
		if err != nil {
			return
		}
		c := newConnection("agent-del-1", ws, slog.New(slog.NewTextHandler(io.Discard, nil)))
		reg.Add(c)
		go c.writeLoop()
		close(registered)
		<-c.closeCh
	}))
	defer srv.Close()

	wsURL := "ws" + strings.TrimPrefix(srv.URL, "http")
	client, _, err := websocket.DefaultDialer.Dial(wsURL, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer client.Close()

	<-registered
	reg.CloseFatal("agent-del-1", "已删除")

	_ = client.SetReadDeadline(time.Now().Add(2 * time.Second))
	var env envelope.Envelope
	if err := client.ReadJSON(&env); err != nil {
		t.Fatalf("读取 session.close 失败: %v", err)
	}
	if env.Method != methodSessionClose {
		t.Fatalf("method=%q want %q", env.Method, methodSessionClose)
	}
	var payload struct {
		Reason string `json:"reason"`
		Fatal  bool   `json:"fatal"`
	}
	if err := json.Unmarshal(env.Payload, &payload); err != nil {
		t.Fatal(err)
	}
	if payload.Reason != "已删除" || !payload.Fatal {
		t.Fatalf("payload=%+v want reason=已删除 fatal=true", payload)
	}
}
