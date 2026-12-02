package agentlink

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"arkade/protocol/envelope"
	"github.com/gorilla/websocket"
)

func TestTerminalBrokerRendezvousAndTokenValidation(t *testing.T) {
	broker := NewTerminalBroker()
	srv := httptest.NewServer(broker)
	defer srv.Close()

	ticket, err := broker.Reserve("agent-1")
	if err != nil {
		t.Fatal(err)
	}

	wsBase := "ws" + strings.TrimPrefix(srv.URL, "http")

	// 错误 token 必须被拒绝
	badHdr := http.Header{}
	badHdr.Set(envelope.HeaderTerminalToken, "wrong-token")
	if _, resp, err := websocket.DefaultDialer.Dial(wsBase+"?session_id="+ticket.SessionID, badHdr); err == nil {
		t.Fatal("expected bad token to fail")
	} else if resp == nil || resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("expected 401 for bad token, got %v", resp)
	}

	// 正确 token 配对成功
	goodHdr := http.Header{}
	goodHdr.Set(envelope.HeaderTerminalToken, ticket.Token)
	agentWS, _, err := websocket.DefaultDialer.Dial(wsBase+"?session_id="+ticket.SessionID, goodHdr)
	if err != nil {
		t.Fatalf("agent dial failed: %v", err)
	}
	defer func() { _ = agentWS.Close() }()

	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	hubWS, err := broker.Wait(ctx, ticket)
	if err != nil {
		t.Fatalf("broker.Wait failed: %v", err)
	}
	defer func() { _ = hubWS.Close() }()

	if err := agentWS.WriteMessage(websocket.BinaryMessage, []byte("hello-pty")); err != nil {
		t.Fatal(err)
	}
	mt, msg, err := hubWS.ReadMessage()
	if err != nil || mt != websocket.BinaryMessage || string(msg) != "hello-pty" {
		t.Fatalf("unexpected message: type=%d body=%q err=%v", mt, string(msg), err)
	}

	// 同一票据不能重放
	if _, resp, err := websocket.DefaultDialer.Dial(wsBase+"?session_id="+ticket.SessionID, goodHdr); err == nil {
		t.Fatal("expected replay to fail")
	} else if resp == nil || resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("expected 401 on replay, got %v", resp)
	}
}
