package agentlink

// terminal_broker.go 管理远程 Agent 交互式 PTY 终端的独立反向隧道撮合（Rendezvous）
// 以及本机内嵌执行器直连能力。
//
// 安全与隔离边界：
//   - 每条终端会话使用一次性 32 字节随机令牌（constant-time 比对，使用即销毁），默认 20 秒内未完成配对自动失效；
//   - 远程 Agent 反向拨号到独立的 /agent/terminal，完全绕开控制信令通道与 32 槽位队列；
//   - 本机内嵌执行器（agent-local）直接在进程内调用 LocalTerminalProvider.OpenTerminal，零额外回环跳数。

import (
	"context"
	"crypto/rand"
	"crypto/subtle"
	"encoding/hex"
	"errors"
	"net/http"
	"strings"
	"sync"
	"time"

	"arkade/protocol/envelope"
	"github.com/gorilla/websocket"
)

const (
	terminalTicketTTL    = 20 * time.Second
	terminalMaxFrameSize = 64 << 10
)

// LocalTerminalProvider 是 LocalExecutor 的可选交互式 PTY 能力接口。
// embedded.Executor 直接实现本接口，无需额外适配器。
type LocalTerminalProvider interface {
	OpenTerminal(ctx context.Context, containerID string, opts envelope.TerminalOpenOptions) (envelope.TerminalSession, error)
}

// OpenLocalTerminal 在已注册的本机内嵌执行器上直接打开容器 PTY 会话。
// 若该 agentID 不是本机执行器，返回 (nil, false, nil) 供调用方回退到远程反向隧道。
func (r *Registry) OpenLocalTerminal(ctx context.Context, agentID, containerID string, opts envelope.TerminalOpenOptions) (envelope.TerminalSession, bool, error) {
	if r == nil {
		return nil, false, nil
	}
	r.mu.RLock()
	local := r.locals[agentID]
	r.mu.RUnlock()
	if local == nil {
		return nil, false, nil
	}
	provider, ok := local.executor.(LocalTerminalProvider)
	if !ok {
		return nil, true, errors.New("当前本机执行器不支持交互式终端")
	}
	sess, err := provider.OpenTerminal(ctx, containerID, opts)
	return sess, true, err
}

// OpenContainerTerminal 通过控制通道向远程 Agent 下发一次轻量的终端开启信令。
func (o *Ops) OpenContainerTerminal(ctx context.Context, agentID string, req envelope.ContainerTerminalOpenPayload) (envelope.ContainerTerminalOpenResult, *ConnError) {
	var out envelope.ContainerTerminalOpenResult
	if cerr := o.callInto(ctx, agentID, envelope.MethodContainerTerminalOpen, req, &out); cerr != nil {
		return out, cerr
	}
	return out, nil
}

// TerminalTicket 代表一次等待 Agent 反连配对的一次性终端票据。
type TerminalTicket struct {
	SessionID string
	Token     string
	AgentID   string
	ch        chan *websocket.Conn
	expiresAt time.Time
}

// TerminalBroker 负责在 Hub 侧安全配对浏览器终端请求与 Agent 反向终端 WebSocket。
type TerminalBroker struct {
	mu       sync.Mutex
	tickets  map[string]*TerminalTicket
	upgrader websocket.Upgrader
}

// NewTerminalBroker 构造空的终端隧道撮合器。
func NewTerminalBroker() *TerminalBroker {
	return &TerminalBroker{
		tickets: make(map[string]*TerminalTicket),
		upgrader: websocket.Upgrader{
			ReadBufferSize:  16 << 10,
			WriteBufferSize: 16 << 10,
			// Agent 是非浏览器客户端，认证依靠一次性 X-Arkade-Terminal-Token，不依赖 Origin。
			CheckOrigin: func(*http.Request) bool { return true },
		},
	}
}

func randomHexBytes(n int) (string, error) {
	buf := make([]byte, n)
	if _, err := rand.Read(buf); err != nil {
		return "", err
	}
	return hex.EncodeToString(buf), nil
}

// Reserve 创建一条有效期 20 秒的一次性终端配对票据。
func (b *TerminalBroker) Reserve(agentID string) (*TerminalTicket, error) {
	sid, err := randomHexBytes(16)
	if err != nil {
		return nil, err
	}
	tok, err := randomHexBytes(32)
	if err != nil {
		return nil, err
	}
	t := &TerminalTicket{
		SessionID: sid,
		Token:     tok,
		AgentID:   agentID,
		ch:        make(chan *websocket.Conn, 1),
		expiresAt: time.Now().Add(terminalTicketTTL),
	}
	b.mu.Lock()
	b.purgeExpiredLocked(time.Now())
	b.tickets[sid] = t
	b.mu.Unlock()
	return t, nil
}

// Cancel 取消尚未被配对的票据；若 Agent 刚巧已连入，关闭该孤儿连接。
func (b *TerminalBroker) Cancel(sessionID string) {
	b.mu.Lock()
	t, ok := b.tickets[sessionID]
	if ok {
		delete(b.tickets, sessionID)
	}
	b.mu.Unlock()
	if ok {
		select {
		case ws := <-t.ch:
			if ws != nil {
				_ = ws.Close()
			}
		default:
		}
	}
}

// Wait 等待远程 Agent 反连并交付专用 WebSocket，超时或 ctx 取消时自动清理票据。
func (b *TerminalBroker) Wait(ctx context.Context, ticket *TerminalTicket) (*websocket.Conn, error) {
	if ticket == nil {
		return nil, errors.New("终端票据为空")
	}
	timer := time.NewTimer(time.Until(ticket.expiresAt))
	defer timer.Stop()

	select {
	case ws := <-ticket.ch:
		if ws == nil {
			return nil, errors.New("Agent 终端通道已关闭")
		}
		return ws, nil
	case <-ctx.Done():
		b.Cancel(ticket.SessionID)
		return nil, ctx.Err()
	case <-timer.C:
		b.Cancel(ticket.SessionID)
		return nil, errors.New("等待 Agent 建立终端通道超时")
	}
}

func (b *TerminalBroker) purgeExpiredLocked(now time.Time) {
	for id, t := range b.tickets {
		if now.After(t.expiresAt) {
			delete(b.tickets, id)
		}
	}
}

// ServeHTTP 处理 Agent 向 /agent/terminal?session_id=... 发起的专用终端 WebSocket 反连。
func (b *TerminalBroker) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	sid := strings.TrimSpace(r.URL.Query().Get("session_id"))
	tok := strings.TrimSpace(r.Header.Get(envelope.HeaderTerminalToken))
	if sid == "" || tok == "" {
		http.Error(w, "missing terminal credentials", http.StatusUnauthorized)
		return
	}

	b.mu.Lock()
	now := time.Now()
	b.purgeExpiredLocked(now)
	ticket, ok := b.tickets[sid]
	if !ok || now.After(ticket.expiresAt) {
		b.mu.Unlock()
		http.Error(w, "terminal session not found or expired", http.StatusUnauthorized)
		return
	}
	if subtle.ConstantTimeCompare([]byte(ticket.Token), []byte(tok)) != 1 {
		b.mu.Unlock()
		http.Error(w, "invalid terminal token", http.StatusUnauthorized)
		return
	}
	// 一次性凭据：校验通过立刻摘除，防止重放或重复认领
	delete(b.tickets, sid)
	b.mu.Unlock()

	ws, err := b.upgrader.Upgrade(w, r, nil)
	if err != nil {
		return
	}
	ws.SetReadLimit(terminalMaxFrameSize)

	select {
	case ticket.ch <- ws:
	default:
		_ = ws.Close()
	}
}
