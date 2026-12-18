package k8s

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"

	"arkade/protocol/envelope"
	"github.com/gorilla/websocket"
)

const (
	// k8sExecSubprotocol 是 Kubernetes kube-apiserver 原生支持的 WebSocket exec 子协议。
	// 通道编号约定：0=stdin、1=stdout、2=stderr、3=error(Status JSON)、4=resize(JSON)。
	k8sExecSubprotocol = "v4.channel.k8s.io"

	k8sChannelStdin  = 0
	k8sChannelStdout = 1
	k8sChannelStderr = 2
	k8sChannelError  = 3
	k8sChannelResize = 4

	maxExecOutputBytes = 1 << 20 // 1 MiB
	defaultExecTimeout = 30 * time.Second
	maxExecTimeout     = 120 * time.Second
)

// ExecPod 在 Pod 容器内执行一次性非交互命令（通过 K8s WebSocket exec），返回退出码与输出。
func (c *Client) ExecPod(ctx context.Context, req envelope.K8sPodExecPayload) (envelope.K8sPodExecResult, error) {
	if len(req.Command) == 0 {
		return envelope.K8sPodExecResult{}, fmt.Errorf("%w: 执行命令不能为空", ErrBadRequest)
	}
	timeout := defaultExecTimeout
	if req.TimeoutSec > 0 {
		timeout = time.Duration(req.TimeoutSec) * time.Second
		if timeout > maxExecTimeout {
			timeout = maxExecTimeout
		}
	}
	execCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	q := url.Values{}
	for _, arg := range req.Command {
		q.Add("command", arg)
	}
	if req.Container != "" {
		q.Set("container", req.Container)
	}
	q.Set("stdout", "true")
	q.Set("stderr", "true")
	q.Set("stdin", "false")
	q.Set("tty", "false")

	path := fmt.Sprintf("/api/v1/namespaces/%s/pods/%s/exec", url.PathEscape(req.Namespace), url.PathEscape(req.Name))
	wsEndpoint, err := c.wsURL(path, q)
	if err != nil {
		return envelope.K8sPodExecResult{}, err
	}

	h := http.Header{}
	c.applyAuthHeaders(h)
	dialer := *c.wsDialer
	dialer.Subprotocols = []string{k8sExecSubprotocol}

	started := time.Now()
	conn, resp, err := dialer.DialContext(execCtx, wsEndpoint, h)
	if err != nil {
		if resp != nil {
			body, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
			_ = resp.Body.Close()
			return envelope.K8sPodExecResult{}, parseAPIError(resp.StatusCode, body)
		}
		return envelope.K8sPodExecResult{}, err
	}
	defer func() { _ = conn.Close() }()

	// 超时或取消时立刻关闭连接以打断阻塞 ReadMessage。
	go func() {
		<-execCtx.Done()
		_ = conn.Close()
	}()

	var stdoutBuf, stderrBuf bytes.Buffer
	var truncated bool
	exitCode := 0
	var statusErrMsg string

	for {
		_, data, rerr := conn.ReadMessage()
		if rerr != nil {
			break
		}
		if len(data) == 0 {
			continue
		}
		ch := data[0]
		payload := data[1:]
		switch ch {
		case k8sChannelStdout:
			appendBounded(&stdoutBuf, payload, maxExecOutputBytes, &truncated)
		case k8sChannelStderr:
			appendBounded(&stderrBuf, payload, maxExecOutputBytes, &truncated)
		case k8sChannelError:
			code, msg := parseExecErrorStatus(payload)
			exitCode = code
			statusErrMsg = msg
		}
	}

	timedOut := errors.Is(execCtx.Err(), context.DeadlineExceeded)
	if timedOut && exitCode == 0 {
		exitCode = -1
	}
	stderrStr := stderrBuf.String()
	if statusErrMsg != "" && stderrStr == "" && exitCode != 0 {
		stderrStr = statusErrMsg
	}

	return envelope.K8sPodExecResult{
		ExitCode:   exitCode,
		Stdout:     stdoutBuf.String(),
		Stderr:     stderrStr,
		Truncated:  truncated,
		TimedOut:   timedOut,
		DurationMS: time.Since(started).Milliseconds(),
	}, nil
}

func appendBounded(buf *bytes.Buffer, chunk []byte, limit int, truncated *bool) {
	remain := limit - buf.Len()
	if remain <= 0 {
		*truncated = true
		return
	}
	if len(chunk) > remain {
		buf.Write(chunk[:remain])
		*truncated = true
		return
	}
	buf.Write(chunk)
}

func parseExecErrorStatus(payload []byte) (exitCode int, message string) {
	var st struct {
		Status  string `json:"status"`
		Reason  string `json:"reason"`
		Message string `json:"message"`
		Details *struct {
			Causes []struct {
				Reason  string `json:"reason"`
				Message string `json:"message"`
			} `json:"causes"`
		} `json:"details"`
	}
	if err := json.Unmarshal(payload, &st); err != nil {
		return 0, ""
	}
	if strings.EqualFold(st.Status, "Success") {
		return 0, ""
	}
	if st.Reason == "NonZeroExitCode" && st.Details != nil {
		for _, cause := range st.Details.Causes {
			if cause.Reason == "ExitCode" {
				if n, err := strconv.Atoi(strings.TrimSpace(cause.Message)); err == nil {
					return n, st.Message
				}
			}
		}
	}
	return 1, st.Message
}

// OpenPodTerminal 在 Pod 容器内打开交互式 PTY 终端，返回 envelope.TerminalSession，
// 可直接复用 link.ServeTerminalBridge 经由 /agent/terminal 专用隧道桥接浏览器 xterm。
func (c *Client) OpenPodTerminal(ctx context.Context, req envelope.K8sPodTerminalOpenPayload) (envelope.TerminalSession, error) {
	cmd := req.Command
	if len(cmd) == 0 {
		cmd = []string{"/bin/sh"}
	}
	q := url.Values{}
	for _, arg := range cmd {
		q.Add("command", arg)
	}
	if req.Container != "" {
		q.Set("container", req.Container)
	}
	q.Set("stdin", "true")
	q.Set("stdout", "true")
	q.Set("stderr", "true")
	q.Set("tty", "true")

	path := fmt.Sprintf("/api/v1/namespaces/%s/pods/%s/exec", url.PathEscape(req.Namespace), url.PathEscape(req.Name))
	wsEndpoint, err := c.wsURL(path, q)
	if err != nil {
		return nil, err
	}

	h := http.Header{}
	c.applyAuthHeaders(h)
	dialer := *c.wsDialer
	dialer.Subprotocols = []string{k8sExecSubprotocol}

	conn, resp, err := dialer.DialContext(ctx, wsEndpoint, h)
	if err != nil {
		if resp != nil {
			body, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
			_ = resp.Body.Close()
			return nil, parseAPIError(resp.StatusCode, body)
		}
		return nil, err
	}

	sess := newPodTerminalSession(conn)
	if req.Cols > 0 && req.Rows > 0 {
		_ = sess.Resize(ctx, req.Cols, req.Rows)
	}
	return sess, nil
}

type podTerminalSession struct {
	conn    *websocket.Conn
	writeMu sync.Mutex
	pr      *io.PipeReader
	pw      *io.PipeWriter
	once    sync.Once
}

func newPodTerminalSession(conn *websocket.Conn) *podTerminalSession {
	pr, pw := io.Pipe()
	s := &podTerminalSession{conn: conn, pr: pr, pw: pw}
	go s.readLoop()
	return s
}

func (s *podTerminalSession) readLoop() {
	defer func() { _ = s.pw.Close() }()
	for {
		_, data, err := s.conn.ReadMessage()
		if err != nil {
			return
		}
		if len(data) <= 1 {
			continue
		}
		ch := data[0]
		payload := data[1:]
		if ch == k8sChannelStdout || ch == k8sChannelStderr {
			if _, werr := s.pw.Write(payload); werr != nil {
				return
			}
		} else if ch == k8sChannelError {
			if code, msg := parseExecErrorStatus(payload); code != 0 && msg != "" {
				_, _ = s.pw.Write([]byte("\r\n" + msg + "\r\n"))
			}
			return
		}
	}
}

func (s *podTerminalSession) Read(p []byte) (int, error) {
	return s.pr.Read(p)
}

func (s *podTerminalSession) Write(p []byte) (int, error) {
	if len(p) == 0 {
		return 0, nil
	}
	frame := make([]byte, 1+len(p))
	frame[0] = k8sChannelStdin
	copy(frame[1:], p)
	s.writeMu.Lock()
	defer s.writeMu.Unlock()
	_ = s.conn.SetWriteDeadline(time.Now().Add(10 * time.Second))
	if err := s.conn.WriteMessage(websocket.BinaryMessage, frame); err != nil {
		return 0, err
	}
	return len(p), nil
}

func (s *podTerminalSession) Resize(_ context.Context, cols, rows int) error {
	if cols <= 0 || rows <= 0 {
		return nil
	}
	payload, err := json.Marshal(struct {
		Width  int `json:"Width"`
		Height int `json:"Height"`
	}{Width: cols, Height: rows})
	if err != nil {
		return err
	}
	frame := make([]byte, 1+len(payload))
	frame[0] = k8sChannelResize
	copy(frame[1:], payload)
	s.writeMu.Lock()
	defer s.writeMu.Unlock()
	_ = s.conn.SetWriteDeadline(time.Now().Add(10 * time.Second))
	return s.conn.WriteMessage(websocket.BinaryMessage, frame)
}

func (s *podTerminalSession) Close() error {
	var err error
	s.once.Do(func() {
		err = s.conn.Close()
		_ = s.pw.Close()
		_ = s.pr.Close()
	})
	return err
}
