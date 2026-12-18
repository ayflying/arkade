package controller

// terminal_relay.go 抽取浏览器 WebSocket 交互终端与 Agent 专用隧道之间的共用中继原语。
// 供 Docker 容器终端（controller/resources）与 Kubernetes Pod 终端（controller/k8s）共同复用，
// 避免安全校验（CSWSH 同源检查）与连接回收逻辑在两处各自维护而漂移。

import (
	"context"
	"encoding/json"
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
	TerminalMaxSessionDuration = 30 * time.Minute
	TerminalBrowserReadLimit   = 64 << 10
	TerminalWriteWait          = 10 * time.Second
)

// BrowserTerminalUpgrader 是浏览器交互终端共用的 WebSocket 升级器（内置 CSWSH 同源防御）。
var BrowserTerminalUpgrader = websocket.Upgrader{
	ReadBufferSize:  16 << 10,
	WriteBufferSize: 16 << 10,
	CheckOrigin:     CheckTerminalSameOrigin,
}

// CheckTerminalSameOrigin 拒绝跨站来源的浏览器 WebSocket 升级（防御 CSWSH）。
func CheckTerminalSameOrigin(r *http.Request) bool {
	origin := strings.TrimSpace(r.Header.Get("Origin"))
	if origin == "" {
		return true
	}
	u, err := url.Parse(origin)
	if err != nil || u.Host == "" {
		return false
	}
	return strings.EqualFold(u.Host, r.Host)
}

// ParseTerminalDim 解析终端行列尺寸并限制在安全范围内。
func ParseTerminalDim(raw string, def, minVal, maxVal int) int {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return def
	}
	n, err := strconv.Atoi(raw)
	if err != nil || n <= 0 {
		return def
	}
	if n < minVal {
		return minVal
	}
	if n > maxVal {
		return maxVal
	}
	return n
}

// ParseTerminalShell 校验并返回交互终端启动 Shell 命令向量。
func ParseTerminalShell(raw string) ([]string, error) {
	shell := strings.TrimSpace(raw)
	if shell == "" {
		return []string{"/bin/sh"}, nil
	}
	if len(shell) > 256 || strings.ContainsAny(shell, "\x00\r\n") {
		return nil, Failure("bad_request", "终端 Shell 路径不合法")
	}
	return []string{shell}, nil
}

// WriteTerminalControlFrame 向浏览器终端连接写出一条 JSON 控制帧。
func WriteTerminalControlFrame(ws *websocket.Conn, frame envelope.TerminalControlFrame) {
	raw, err := json.Marshal(frame)
	if err != nil {
		return
	}
	_ = ws.SetWriteDeadline(time.Now().Add(TerminalWriteWait))
	_ = ws.WriteMessage(websocket.TextMessage, raw)
}

// BridgeBrowserToAgentWS 全双工中继浏览器与 Agent 专用终端 WebSocket，任一端断开立即释放双方。
func BridgeBrowserToAgentWS(ctx context.Context, browserWS, agentWS *websocket.Conn) {
	browserWS.SetReadLimit(TerminalBrowserReadLimit)
	agentWS.SetReadLimit(TerminalBrowserReadLimit)

	bctx, cancel := context.WithCancel(ctx)
	defer cancel()

	go func() {
		<-bctx.Done()
		_ = browserWS.Close()
		_ = agentWS.Close()
	}()

	var browserMu, agentMu sync.Mutex
	relay := func(src, dst *websocket.Conn, dstMu *sync.Mutex) {
		defer cancel()
		for {
			mt, data, err := src.ReadMessage()
			if err != nil {
				return
			}
			if mt != websocket.BinaryMessage && mt != websocket.TextMessage {
				continue
			}
			dstMu.Lock()
			_ = dst.SetWriteDeadline(time.Now().Add(TerminalWriteWait))
			werr := dst.WriteMessage(mt, data)
			dstMu.Unlock()
			if werr != nil {
				return
			}
		}
	}

	var wg sync.WaitGroup
	wg.Add(2)
	go func() {
		defer wg.Done()
		relay(browserWS, agentWS, &agentMu)
	}()
	go func() {
		defer wg.Done()
		relay(agentWS, browserWS, &browserMu)
	}()
	wg.Wait()
}
