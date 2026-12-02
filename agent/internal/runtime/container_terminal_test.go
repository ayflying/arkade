package runtime

import (
	"bufio"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"arkade/protocol/envelope"
)

func TestOpenContainerTerminalHijackAndResize(t *testing.T) {
	var mu sync.Mutex
	var resizeW, resizeH string

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodPost && r.URL.Path == "/containers/ctr-1/exec":
			var req execCreateReq
			if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
				t.Errorf("decode exec create: %v", err)
			}
			if !req.Tty || !req.AttachStdin || !req.AttachStdout {
				t.Errorf("expected tty+stdin+stdout, got %+v", req)
			}
			w.WriteHeader(http.StatusCreated)
			_, _ = w.Write([]byte(`{"Id":"exec-pty-1"}`))

		case r.Method == http.MethodPost && r.URL.Path == "/exec/exec-pty-1/start":
			var startReq execStartReq
			if err := json.NewDecoder(r.Body).Decode(&startReq); err != nil {
				t.Errorf("decode exec start: %v", err)
			}
			if !startReq.Tty || startReq.Detach {
				t.Errorf("expected tty=true detach=false, got %+v", startReq)
			}
			hj, ok := w.(http.Hijacker)
			if !ok {
				t.Error("hijack unsupported")
				return
			}
			conn, bufrw, err := hj.Hijack()
			if err != nil {
				t.Errorf("hijack failed: %v", err)
				return
			}
			defer func() { _ = conn.Close() }()
			// 返回 101 并紧跟首包提示符字节，验证 bufio.Reader 缓冲不丢失
			_, _ = bufrw.WriteString("HTTP/1.1 101 Switching Protocols\r\nConnection: Upgrade\r\nUpgrade: tcp\r\n\r\n# ")
			_ = bufrw.Flush()
			// 回显一行输入后退出
			line, err := bufrw.ReadString('\n')
			if err == nil {
				_, _ = bufrw.WriteString("ECHO:" + line)
				_ = bufrw.Flush()
			}

		case r.Method == http.MethodPost && r.URL.Path == "/exec/exec-pty-1/resize":
			mu.Lock()
			resizeW = r.URL.Query().Get("w")
			resizeH = r.URL.Query().Get("h")
			mu.Unlock()
			w.WriteHeader(http.StatusOK)

		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()

	c, err := newClient(srv.URL)
	if err != nil {
		t.Fatal(err)
	}
	eng := &engine{kind: KindDocker, endpoint: srv.URL, client: c}

	sess, err := eng.OpenContainerTerminal(context.Background(), "ctr-1", envelope.TerminalOpenOptions{
		Command: []string{"/bin/sh"},
		Cols:    120,
		Rows:    36,
	})
	if err != nil {
		t.Fatalf("OpenContainerTerminal failed: %v", err)
	}
	defer func() { _ = sess.Close() }()

	mu.Lock()
	if resizeW != "120" || resizeH != "36" {
		t.Fatalf("initial resize = %sx%s, want 120x36", resizeW, resizeH)
	}
	mu.Unlock()

	if _, err := io.WriteString(sess, "hello-pty\n"); err != nil {
		t.Fatalf("write stdin: %v", err)
	}
	got, err := io.ReadAll(bufio.NewReader(sess))
	if err != nil {
		t.Fatalf("read stdout: %v", err)
	}
	if !strings.Contains(string(got), "# ") || !strings.Contains(string(got), "ECHO:hello-pty\n") {
		t.Fatalf("unexpected PTY output: %q", string(got))
	}

	if err := sess.Resize(context.Background(), 100, 30); err != nil {
		t.Fatalf("Resize failed: %v", err)
	}
	mu.Lock()
	if resizeW != "100" || resizeH != "30" {
		t.Fatalf("resize = %sx%s, want 100x30", resizeW, resizeH)
	}
	mu.Unlock()
}
