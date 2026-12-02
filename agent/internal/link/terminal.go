package link

// terminal.go 实现 Agent 侧的交互式 PTY 终端独立 WebSocket 隧道。
//
// 架构要点：
//   - 与控制信令通道完全隔离：DialTerminal 沿用相同的 Hub Origin、反代前缀发现与 TLS 策略，
//     但连向 /agent/terminal 独立路径并携带一次性 X-Arkade-Terminal-Token；
//   - ServeTerminalBridge 在独立 goroutine 中做全双工二进制帧转发与 JSON 文本 resize 控制，
//     任一端关闭立即释放另一端与 Docker 劫持套接字，绝不泄漏 goroutine 或连接。

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	"arkade/protocol/envelope"
	"github.com/gorilla/websocket"
)

const (
	terminalWriteTimeout = 10 * time.Second
	terminalPingInterval = 30 * time.Second
	terminalPongWait     = 75 * time.Second
	terminalMaxFrame     = 64 << 10 // 单帧最大 64 KiB
)

// DialTerminal 向 Hub 建立一条仅服务于本次 PTY 会话的专用反向 WebSocket 隧道。
func (a *Agent) DialTerminal(ctx context.Context, sessionID, token string) (*websocket.Conn, error) {
	if a == nil || a.dialer == nil {
		return nil, errors.New("link: 连接器未初始化")
	}
	sessionID = strings.TrimSpace(sessionID)
	token = strings.TrimSpace(token)
	if sessionID == "" || token == "" {
		return nil, errors.New("link: 终端会话凭据不完整")
	}

	connectPath, err := a.dialer.discover(ctx)
	if err != nil {
		return nil, fmt.Errorf("发现终端接入路径失败: %w", err)
	}
	prefix := strings.TrimSuffix(connectPath, envelope.AgentConnectPath)
	termPath := prefix + envelope.AgentTerminalPath

	u := *a.dialer.origin
	u.Path = termPath
	q := url.Values{}
	q.Set("session_id", sessionID)
	u.RawQuery = q.Encode()
	if u.Scheme == "https" {
		u.Scheme = "wss"
	} else {
		u.Scheme = "ws"
	}

	h := http.Header{}
	h.Set(envelope.HeaderTerminalToken, token)
	if a.opts.AgentVersion != "" {
		h.Set(headerUserAgent, "arkade-agent/"+a.opts.AgentVersion)
	}

	conn, resp, err := a.dialer.ws.DialContext(ctx, u.String(), h)
	if err != nil {
		if resp != nil {
			return nil, fmt.Errorf("连接 Hub 终端通道失败(HTTP %d): %w", resp.StatusCode, err)
		}
		return nil, fmt.Errorf("连接 Hub 终端通道失败: %w", err)
	}
	return conn, nil
}

// ServeTerminalBridge 将容器 PTY 会话与专用 WebSocket 连接全双工桥接，直到任一端退出。
func ServeTerminalBridge(ctx context.Context, ws *websocket.Conn, sess envelope.TerminalSession) {
	defer func() {
		_ = sess.Close()
		_ = ws.Close()
	}()

	ws.SetReadLimit(terminalMaxFrame)
	_ = ws.SetReadDeadline(time.Now().Add(terminalPongWait))
	ws.SetPongHandler(func(string) error {
		return ws.SetReadDeadline(time.Now().Add(terminalPongWait))
	})

	var writeMu sync.Mutex
	writeWS := func(msgType int, data []byte) error {
		writeMu.Lock()
		defer writeMu.Unlock()
		_ = ws.SetWriteDeadline(time.Now().Add(terminalWriteTimeout))
		return ws.WriteMessage(msgType, data)
	}

	bridgeCtx, cancel := context.WithCancel(ctx)
	defer cancel()

	// 上下文取消时主动断开双方，唤醒阻塞的 Read
	go func() {
		<-bridgeCtx.Done()
		_ = sess.Close()
		_ = ws.Close()
	}()

	// 保活 ping，防止反代空闲断开长终端连接
	go func() {
		ticker := time.NewTicker(terminalPingInterval)
		defer ticker.Stop()
		for {
			select {
			case <-bridgeCtx.Done():
				return
			case <-ticker.C:
				writeMu.Lock()
				_ = ws.SetWriteDeadline(time.Now().Add(terminalWriteTimeout))
				err := ws.WriteMessage(websocket.PingMessage, nil)
				writeMu.Unlock()
				if err != nil {
					cancel()
					return
				}
			}
		}
	}()

	// PTY stdout → WebSocket binary
	var wg sync.WaitGroup
	wg.Add(1)
	go func() {
		defer wg.Done()
		defer cancel()
		buf := make([]byte, 16<<10)
		for {
			n, err := sess.Read(buf)
			if n > 0 {
				if werr := writeWS(websocket.BinaryMessage, buf[:n]); werr != nil {
					return
				}
			}
			if err != nil {
				if errors.Is(err, io.EOF) {
					if raw, merr := json.Marshal(envelope.TerminalControlFrame{Type: "exit"}); merr == nil {
						_ = writeWS(websocket.TextMessage, raw)
					}
				}
				return
			}
		}
	}()

	// WebSocket → PTY stdin / resize
	for {
		msgType, data, err := ws.ReadMessage()
		if err != nil {
			cancel()
			break
		}
		_ = ws.SetReadDeadline(time.Now().Add(terminalPongWait))
		switch msgType {
		case websocket.BinaryMessage:
			if len(data) > 0 {
				if _, werr := sess.Write(data); werr != nil {
					cancel()
					goto done
				}
			}
		case websocket.TextMessage:
			var ctrl envelope.TerminalControlFrame
			if json.Unmarshal(data, &ctrl) == nil && ctrl.Type == "resize" {
				rctx, rcancel := context.WithTimeout(bridgeCtx, 3*time.Second)
				_ = sess.Resize(rctx, ctrl.Cols, ctrl.Rows)
				rcancel()
				continue
			}
			// 兼容纯文本客户端直接发键盘输入
			if len(data) > 0 {
				if _, werr := sess.Write(data); werr != nil {
					cancel()
					goto done
				}
			}
		}
	}

done:
	_ = sess.Close()
	_ = ws.Close()
	wg.Wait()
}
