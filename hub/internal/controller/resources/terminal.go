package resources

// terminal.go 实现容器交互式 PTY 终端 WebSocket 端点（GET /api/agents/{agentID}/containers/{containerID}/terminal）。
//
// 安全与资源边界：
//   - 升级 WebSocket 前校验登录态、目标服务器 manage 权限与同源 Origin（防御 CSWSH 跨站劫持）；
//   - 在打开会话时显式写入审计日志（container.terminal），绝不记录任何按键或输出正文；
//   - 本机内嵌执行器（agent-local）直接在进程内劫持 Docker PTY，零额外网络回环；
//   - 远程 Agent 通过一次性随机令牌 + 独立 /agent/terminal 反向隧道中继，完全隔离控制信令通道；
//   - 单条会话硬上限 30 分钟且带保活心跳，任一端断开立即释放双方连接与 Docker 套接字。

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"

	api "arkade/hub/api/resources/v1"
	"arkade/hub/internal/audit"
	"arkade/hub/internal/controller"
	"arkade/hub/internal/user"
	"arkade/protocol/envelope"
	"github.com/gogf/gf/v2/net/ghttp"
	"github.com/gorilla/websocket"
)

const (
	terminalMaxSessionDuration = 30 * time.Minute
	terminalBrowserReadLimit   = 64 << 10
	terminalWriteWait          = 10 * time.Second
	terminalPingPeriod         = 30 * time.Second
	terminalPongDeadline       = 75 * time.Second
)

var browserTerminalUpgrader = websocket.Upgrader{
	ReadBufferSize:  16 << 10,
	WriteBufferSize: 16 << 10,
	CheckOrigin:     checkTerminalSameOrigin,
}

// checkTerminalSameOrigin 拒绝跨站来源的浏览器 WebSocket 升级（防御 CSWSH）。
// 非浏览器客户端（无 Origin 头）放行，因为它们不受浏览器自动携带 Cookie 的影响。
func checkTerminalSameOrigin(r *http.Request) bool {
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

func parseTerminalDim(raw string, def, minVal, maxVal int) int {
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

func parseTerminalShell(raw string) ([]string, error) {
	shell := strings.TrimSpace(raw)
	if shell == "" {
		return []string{"/bin/sh"}, nil
	}
	if len(shell) > 256 || strings.ContainsAny(shell, "\x00\r\n") {
		return nil, controller.Failure("bad_request", "终端 Shell 路径不合法")
	}
	return []string{shell}, nil
}

// ContainerTerminal 打开容器交互式 PTY 终端 WebSocket 会话。
func (c *Controller) ContainerTerminal(ctx context.Context, req *api.ContainerTerminalReq) (*api.ContainerTerminalRes, error) {
	if err := c.access.Require(ctx, req.AgentID, user.PermManage); err != nil {
		return nil, err
	}
	agentID := strings.TrimSpace(req.AgentID)
	containerID := strings.TrimSpace(req.ContainerID)
	if containerID == "" {
		return nil, controller.Failure("bad_request", "容器标识不能为空")
	}
	cmd, err := parseTerminalShell(req.Shell)
	if err != nil {
		return nil, err
	}
	cols := parseTerminalDim(req.Cols, 80, 10, 500)
	rows := parseTerminalDim(req.Rows, 24, 4, 200)
	userArg := strings.TrimSpace(req.User)
	workDirArg := strings.TrimSpace(req.WorkDir)

	gr := ghttp.RequestFromCtx(ctx)
	if gr == nil {
		return nil, controller.ErrInternal
	}
	if !checkTerminalSameOrigin(gr.Request) {
		return nil, controller.Failure("forbidden", "拒绝跨站 WebSocket 终端请求")
	}

	// 审计会话开启（绝不记录按键或输出正文）
	c.recordTerminalAudit(ctx, agentID, containerID, cmd[0])

	// 路径 A：本机内嵌执行器（agent-local）——直接进程内打开 Docker PTY，避免多一次网络回环
	if c.deps.Registry != nil && c.deps.Registry.IsLocal(agentID) {
		openCtx, cancel := context.WithTimeout(ctx, 15*time.Second)
		sess, _, lerr := c.deps.Registry.OpenLocalTerminal(openCtx, agentID, containerID, envelope.TerminalOpenOptions{
			Command: cmd,
			User:    userArg,
			WorkDir: workDirArg,
			Cols:    cols,
			Rows:    rows,
		})
		cancel()
		if lerr != nil {
			return nil, mapLocalTerminalError(lerr)
		}

		browserWS, uerr := browserTerminalUpgrader.Upgrade(gr.Response.Writer, gr.Request, nil)
		if uerr != nil {
			_ = sess.Close()
			gr.ExitAll()
			return nil, controller.ErrResponseCommitted
		}

		sessCtx, sessCancel := context.WithTimeout(gr.Context(), terminalMaxSessionDuration)
		defer sessCancel()
		bridgeBrowserToLocalPTY(sessCtx, browserWS, sess)
		gr.ExitAll()
		return nil, controller.ErrResponseCommitted
	}

	// 路径 B：远程 Agent——先通过控制通道下发一次性票据，同步确认容器可打开 PTY，再升级浏览器 WS 等待独立反向隧道
	if c.deps.TerminalBroker == nil {
		return nil, controller.Failure("internal_error", "终端隧道撮合器未启用")
	}
	ticket, err := c.deps.TerminalBroker.Reserve(agentID)
	if err != nil {
		return nil, controller.Failure("internal_error", "创建终端会话票据失败")
	}

	openCtx, openCancel := context.WithTimeout(ctx, 15*time.Second)
	_, cerr := c.deps.Ops.OpenContainerTerminal(openCtx, agentID, envelope.ContainerTerminalOpenPayload{
		SessionID:   ticket.SessionID,
		Token:       ticket.Token,
		ContainerID: containerID,
		Command:     cmd,
		User:        userArg,
		WorkDir:     workDirArg,
		Cols:        cols,
		Rows:        rows,
	})
	openCancel()
	if cerr != nil {
		c.deps.TerminalBroker.Cancel(ticket.SessionID)
		return nil, controller.ConnectionError(cerr)
	}

	browserWS, uerr := browserTerminalUpgrader.Upgrade(gr.Response.Writer, gr.Request, nil)
	if uerr != nil {
		c.deps.TerminalBroker.Cancel(ticket.SessionID)
		gr.ExitAll()
		return nil, controller.ErrResponseCommitted
	}
	defer func() { _ = browserWS.Close() }()

	waitCtx, waitCancel := context.WithTimeout(gr.Context(), 15*time.Second)
	agentWS, werr := c.deps.TerminalBroker.Wait(waitCtx, ticket)
	waitCancel()
	if werr != nil {
		writeTerminalControlFrame(browserWS, envelope.TerminalControlFrame{
			Type:    "error",
			Message: "Agent 终端通道连接超时，请检查网络连通性后重试",
		})
		gr.ExitAll()
		return nil, controller.ErrResponseCommitted
	}
	defer func() { _ = agentWS.Close() }()

	sessCtx, sessCancel := context.WithTimeout(gr.Context(), terminalMaxSessionDuration)
	defer sessCancel()
	bridgeBrowserToAgentWS(sessCtx, browserWS, agentWS)
	gr.ExitAll()
	return nil, controller.ErrResponseCommitted
}

func (c *Controller) recordTerminalAudit(ctx context.Context, agentID, containerID, shell string) {
	if c.deps.DB == nil {
		return
	}
	var uid, uname string
	if c.deps.Session != nil {
		if u, ok := c.deps.Session.CurrentUser(ctx); ok {
			uid = u.ID
			uname = u.Username
		}
	}
	agentName := ""
	if rec, err := c.deps.DB.GetAgent(ctx, agentID); err == nil {
		agentName = rec.EffectiveName()
	}
	_ = c.deps.DB.WriteAudit(audit.Record{
		UserID:    uid,
		Username:  uname,
		AgentID:   agentID,
		AgentName: agentName,
		Action:    audit.ActionContainerTerminal,
		Target:    containerID,
		Detail:    "shell=" + shell,
		Result:    audit.ResultSuccess,
		CreatedAt: time.Now().UTC(),
	})
}

func mapLocalTerminalError(err error) error {
	msg := err.Error()
	low := strings.ToLower(msg)
	switch {
	case strings.Contains(msg, "不存在") || strings.Contains(low, "not found") || strings.Contains(low, "no such container"):
		return controller.Failure("not_found", msg)
	case strings.Contains(msg, "未运行") || strings.Contains(msg, "冲突") || strings.Contains(low, "is not running") || strings.Contains(low, "conflict"):
		return controller.Failure("conflict", msg)
	case strings.Contains(msg, "不支持") || strings.Contains(low, "unsupported"):
		return controller.Failure("unsupported", msg)
	default:
		return controller.Failure("engine_error", msg)
	}
}

func writeTerminalControlFrame(ws *websocket.Conn, frame envelope.TerminalControlFrame) {
	raw, err := json.Marshal(frame)
	if err != nil {
		return
	}
	_ = ws.SetWriteDeadline(time.Now().Add(terminalWriteWait))
	_ = ws.WriteMessage(websocket.TextMessage, raw)
}

func bridgeBrowserToLocalPTY(ctx context.Context, ws *websocket.Conn, sess envelope.TerminalSession) {
	defer func() {
		_ = sess.Close()
		_ = ws.Close()
	}()

	ws.SetReadLimit(terminalBrowserReadLimit)
	_ = ws.SetReadDeadline(time.Now().Add(terminalPongDeadline))
	ws.SetPongHandler(func(string) error {
		return ws.SetReadDeadline(time.Now().Add(terminalPongDeadline))
	})

	var writeMu sync.Mutex
	writeWS := func(msgType int, data []byte) error {
		writeMu.Lock()
		defer writeMu.Unlock()
		_ = ws.SetWriteDeadline(time.Now().Add(terminalWriteWait))
		return ws.WriteMessage(msgType, data)
	}

	bctx, cancel := context.WithCancel(ctx)
	defer cancel()

	go func() {
		<-bctx.Done()
		_ = sess.Close()
		_ = ws.Close()
	}()

	go func() {
		ticker := time.NewTicker(terminalPingPeriod)
		defer ticker.Stop()
		for {
			select {
			case <-bctx.Done():
				return
			case <-ticker.C:
				writeMu.Lock()
				_ = ws.SetWriteDeadline(time.Now().Add(terminalWriteWait))
				err := ws.WriteMessage(websocket.PingMessage, nil)
				writeMu.Unlock()
				if err != nil {
					cancel()
					return
				}
			}
		}
	}()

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

	for {
		msgType, data, err := ws.ReadMessage()
		if err != nil {
			cancel()
			break
		}
		_ = ws.SetReadDeadline(time.Now().Add(terminalPongDeadline))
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
				rctx, rcancel := context.WithTimeout(bctx, 3*time.Second)
				_ = sess.Resize(rctx, ctrl.Cols, ctrl.Rows)
				rcancel()
				continue
			}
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

func bridgeBrowserToAgentWS(ctx context.Context, browserWS, agentWS *websocket.Conn) {
	browserWS.SetReadLimit(terminalBrowserReadLimit)
	agentWS.SetReadLimit(terminalBrowserReadLimit)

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
			_ = dst.SetWriteDeadline(time.Now().Add(terminalWriteWait))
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
