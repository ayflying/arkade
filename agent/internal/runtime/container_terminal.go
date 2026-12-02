package runtime

// container_terminal.go 实现容器交互式 PTY 终端（Docker/Podman exec TTY + HTTP Upgrade: tcp 劫持）。
//
// 与一次性 exec（container_exec.go）的本质区别：
//   - AttachStdin=true、Tty=true，使用原始双向字节流而非 8 字节多路复用帧；
//   - 通过 HTTP/1.1 Connection: Upgrade / Upgrade: tcp 劫持底层连接，支持任意交互程序（sh/bash/vim/top）；
//   - 支持调用 POST /exec/{id}/resize 动态调整终端行列数；
//   - 劫持响应头的 bufio.Reader 可能已经预读了首包提示符字节，Read 必须优先消耗该缓冲，避免丢字。

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"

	"arkade/protocol/envelope"
)

// ContainerTerminalRuntime 是交互式 PTY 终端的可选能力接口。
type ContainerTerminalRuntime interface {
	OpenContainerTerminal(ctx context.Context, idOrName string, opts envelope.TerminalOpenOptions) (envelope.TerminalSession, error)
}

var _ ContainerTerminalRuntime = (*engine)(nil)

// dialRaw 按客户端端点直接建立底层 unix/tcp 连接，用于 HTTP Upgrade: tcp 劫持。
func (c *client) dialRaw(ctx context.Context) (net.Conn, error) {
	d := &net.Dialer{Timeout: 10 * time.Second}
	return d.DialContext(ctx, c.network, c.address)
}

type dockerTerminalSession struct {
	client *client
	execID string
	conn   net.Conn
	br     *bufio.Reader

	closeOnce sync.Once
}

func (s *dockerTerminalSession) Read(p []byte) (int, error) {
	return s.br.Read(p)
}

func (s *dockerTerminalSession) Write(p []byte) (int, error) {
	return s.conn.Write(p)
}

func (s *dockerTerminalSession) Close() error {
	var err error
	s.closeOnce.Do(func() {
		err = s.conn.Close()
	})
	return err
}

func (s *dockerTerminalSession) Resize(ctx context.Context, cols, rows int) error {
	cols, rows = clampTerminalSize(cols, rows)
	q := url.Values{}
	q.Set("w", strconv.Itoa(cols))
	q.Set("h", strconv.Itoa(rows))
	endpoint := "/exec/" + url.PathEscape(s.execID) + "/resize?" + q.Encode()
	_, err := s.client.do(ctx, http.MethodPost, endpoint, nil)
	return err
}

func clampTerminalSize(cols, rows int) (int, int) {
	if cols <= 0 {
		cols = 80
	}
	if cols < 10 {
		cols = 10
	}
	if cols > 500 {
		cols = 500
	}
	if rows <= 0 {
		rows = 24
	}
	if rows < 4 {
		rows = 4
	}
	if rows > 200 {
		rows = 200
	}
	return cols, rows
}

// OpenContainerTerminal 在运行中的容器内创建并附加一个交互式 TTY 会话。
func (e *engine) OpenContainerTerminal(ctx context.Context, idOrName string, opts envelope.TerminalOpenOptions) (envelope.TerminalSession, error) {
	if err := validateRef(idOrName); err != nil {
		return nil, err
	}
	cmd := opts.Command
	if len(cmd) == 0 {
		cmd = []string{"/bin/sh"}
	}
	cols, rows := clampTerminalSize(opts.Cols, opts.Rows)

	// 1. 创建 TTY exec 实例
	created, err := e.client.do(ctx, http.MethodPost, containerPath(idOrName)+actionExec,
		mustJSONReader(execCreateReq{
			AttachStdin:  true,
			AttachStdout: true,
			AttachStderr: true,
			Tty:          true,
			Cmd:          cmd,
			User:         strings.TrimSpace(opts.User),
			WorkingDir:   strings.TrimSpace(opts.WorkDir),
		}))
	if err != nil {
		return nil, e.translateContainerOp(err, "打开终端")
	}
	var createResp execCreateResp
	if err := json.Unmarshal(created, &createResp); err != nil || strings.TrimSpace(createResp.ID) == "" {
		return nil, errors.New("创建容器终端会话失败：引擎未返回有效的 exec ID")
	}

	// 2. 建立原始套接字连接并发起 HTTP/1.1 Upgrade: tcp 劫持
	conn, err := e.client.dialRaw(ctx)
	if err != nil {
		return nil, fmt.Errorf("连接运行时建立终端通道失败: %w", err)
	}

	startPayload, err := json.Marshal(execStartReq{Detach: false, Tty: true})
	if err != nil {
		_ = conn.Close()
		return nil, err
	}
	startPath := "/exec/" + url.PathEscape(createResp.ID) + "/start"
	rawReq := fmt.Sprintf(
		"POST %s HTTP/1.1\r\nHost: %s\r\nContent-Type: application/json\r\nConnection: Upgrade\r\nUpgrade: tcp\r\nContent-Length: %d\r\n\r\n%s",
		startPath, e.client.host, len(startPayload), string(startPayload),
	)
	if deadline, ok := ctx.Deadline(); ok {
		_ = conn.SetDeadline(deadline)
	} else {
		_ = conn.SetDeadline(time.Now().Add(15 * time.Second))
	}
	if _, err := io.WriteString(conn, rawReq); err != nil {
		_ = conn.Close()
		return nil, fmt.Errorf("发送终端劫持请求失败: %w", err)
	}

	br := bufio.NewReader(conn)
	dummyReq, _ := http.NewRequest(http.MethodPost, e.client.url(startPath), nil)
	resp, err := http.ReadResponse(br, dummyReq)
	if err != nil {
		_ = conn.Close()
		return nil, fmt.Errorf("读取终端劫持响应失败: %w", err)
	}
	// 清除握手期超时，后续生命周期由 WebSocket 层超时与断开控制
	_ = conn.SetDeadline(time.Time{})

	if resp.StatusCode != http.StatusSwitchingProtocols && resp.StatusCode != http.StatusOK {
		body, _ := io.ReadAll(io.LimitReader(resp.Body, 8<<10))
		_ = resp.Body.Close()
		_ = conn.Close()
		return nil, e.translateContainerOp(&statusError{
			Status: resp.StatusCode,
			Body:   strings.TrimSpace(string(body)),
			Path:   startPath,
		}, "打开终端")
	}

	sess := &dockerTerminalSession{
		client: e.client,
		execID: createResp.ID,
		conn:   conn,
		br:     br,
	}

	// 3. 尽力同步初始窗口尺寸（部分精简运行时或早期状态可能略过，不阻断连接）
	resizeCtx, cancel := context.WithTimeout(ctx, 3*time.Second)
	_ = sess.Resize(resizeCtx, cols, rows)
	cancel()

	return sess, nil
}
