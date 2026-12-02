package resources

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"arkade/protocol/envelope"
	"github.com/gorilla/websocket"
)

func TestCheckTerminalSameOrigin(t *testing.T) {
	cases := []struct {
		host   string
		origin string
		want   bool
	}{
		{"example.com:8080", "", true},
		{"example.com:8080", "https://example.com:8080", true},
		{"example.com:8080", "http://EXAMPLE.COM:8080", true},
		{"example.com:8080", "https://evil.example.com", false},
		{"example.com:8080", "://bad-origin", false},
	}
	for _, tc := range cases {
		r := httptest.NewRequest(http.MethodGet, "http://"+tc.host+"/api/agents/a/containers/c/terminal", nil)
		r.Host = tc.host
		if tc.origin != "" {
			r.Header.Set("Origin", tc.origin)
		}
		if got := checkTerminalSameOrigin(r); got != tc.want {
			t.Errorf("host=%q origin=%q got %v want %v", tc.host, tc.origin, got, tc.want)
		}
	}
}

type fakePTYSession struct {
	inR, inW   *io.PipeReader
	outR, outW *io.PipeWriter
	pipeInW    *io.PipeWriter
	pipeOutR   *io.PipeReader

	mu             sync.Mutex
	lastCols, rows int
}

func newFakePTYSession() *fakePTYSession {
	inR, inW := io.Pipe()
	outR, outW := io.Pipe()
	return &fakePTYSession{
		inR:      inR,
		pipeInW:  inW,
		pipeOutR: outR,
		outW:     outW,
	}
}

func (f *fakePTYSession) Read(p []byte) (int, error)  { return f.pipeOutR.Read(p) }
func (f *fakePTYSession) Write(p []byte) (int, error) { return f.pipeInW.Write(p) }
func (f *fakePTYSession) Close() error {
	_ = f.pipeInW.Close()
	_ = f.outW.Close()
	_ = f.inR.Close()
	_ = f.pipeOutR.Close()
	return nil
}
func (f *fakePTYSession) Resize(_ context.Context, cols, rows int) error {
	f.mu.Lock()
	f.lastCols = cols
	f.rows = rows
	f.mu.Unlock()
	return nil
}

func TestBridgeBrowserToLocalPTY(t *testing.T) {
	sess := newFakePTYSession()
	defer func() { _ = sess.Close() }()

	// 模拟容器内 shell：收到输入后回显并退出
	go func() {
		buf := make([]byte, 64)
		n, err := sess.inR.Read(buf)
		if err == nil && n > 0 {
			_, _ = sess.outW.Write(append([]byte("OUT:"), buf[:n]...))
		}
		_ = sess.outW.Close()
	}()

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		ws, err := browserTerminalUpgrader.Upgrade(w, r, nil)
		if err != nil {
			t.Errorf("upgrade failed: %v", err)
			return
		}
		bridgeBrowserToLocalPTY(r.Context(), ws, sess)
	}))
	defer srv.Close()

	wsURL := "ws" + strings.TrimPrefix(srv.URL, "http")
	client, _, err := websocket.DefaultDialer.Dial(wsURL, nil)
	if err != nil {
		t.Fatalf("dial failed: %v", err)
	}
	defer func() { _ = client.Close() }()

	// 先发 resize 控制帧
	resizeMsg, _ := json.Marshal(envelope.TerminalControlFrame{Type: "resize", Cols: 132, Rows: 40})
	if err := client.WriteMessage(websocket.TextMessage, resizeMsg); err != nil {
		t.Fatal(err)
	}
	// 再发二进制键盘输入
	if err := client.WriteMessage(websocket.BinaryMessage, []byte("uname -a\n")); err != nil {
		t.Fatal(err)
	}

	var got bytes.Buffer
	gotExit := false
	for i := 0; i < 4; i++ {
		mt, data, rerr := client.ReadMessage()
		if rerr != nil {
			break
		}
		if mt == websocket.BinaryMessage {
			got.Write(data)
		} else if mt == websocket.TextMessage {
			var f envelope.TerminalControlFrame
			if json.Unmarshal(data, &f) == nil && f.Type == "exit" {
				gotExit = true
				break
			}
		}
	}
	if !strings.Contains(got.String(), "OUT:uname -a\n") {
		t.Fatalf("unexpected PTY output: %q", got.String())
	}
	if !gotExit {
		t.Fatalf("expected exit frame on EOF")
	}
	sess.mu.Lock()
	if sess.lastCols != 132 || sess.rows != 40 {
		t.Fatalf("resize = %dx%d, want 132x40", sess.lastCols, sess.rows)
	}
	sess.mu.Unlock()
}
