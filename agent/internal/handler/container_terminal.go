package handler

// container_terminal.go 注册容器交互式 PTY 终端握手处理器（container.terminal.open）。
//
// 关键分工：
//   - 独立 Agent（RegisterTerminal）：先同步在 Docker 创建并劫持 PTY，确保容器不存在/未运行等错误
//     能直接通过 RPC 返回；成功后再异步反连 Hub 的独立 /agent/terminal 隧道进行字节流桥接；
//   - Hub 内嵌执行器（RegisterEmbeddedTerminal）：向能力清单声明支持交互终端，实际会话由 Hub 直接在进程内
//     调用 embedded.Executor.OpenTerminal 完成，不绕经 WebSocket 回环。

import (
	"context"
	"encoding/json"
	"log/slog"
	"strings"
	"time"

	"arkade/agent/internal/link"
	"arkade/agent/internal/runtime"
	"arkade/protocol/envelope"
	"github.com/gorilla/websocket"
)

// TerminalDialFunc 是独立 Agent 反向连接 Hub 专用终端通道的拨号函数。
type TerminalDialFunc func(ctx context.Context, sessionID, token string) (*websocket.Conn, error)

// RegisterTerminal 为远程独立 Agent 注册交互终端能力。
// 只有当运行时支持 ContainerTerminalRuntime 且提供了拨号函数时才会登记，保证能力清单诚实可信。
func RegisterTerminal(reg *Registry, rt runtime.Runtime, dial TerminalDialFunc, rootCtx context.Context, log *slog.Logger) {
	if reg == nil || dial == nil {
		return
	}
	if _, isK8s := rt.(runtime.KubernetesRuntime); isK8s {
		registerK8sTerminal(reg, rt, dial, rootCtx, log)
		return
	}
	termRT, ok := rt.(runtime.ContainerTerminalRuntime)
	if !ok {
		return
	}
	if rootCtx == nil {
		rootCtx = context.Background()
	}
	reg.Register(envelope.MethodContainerTerminalOpen, func(ctx context.Context, payload []byte) (any, error) {
		if len(payload) == 0 || string(payload) == "null" {
			return nil, badRequestf("缺少终端会话载荷")
		}
		var p envelope.ContainerTerminalOpenPayload
		if err := json.Unmarshal(payload, &p); err != nil {
			return nil, badRequestf("载荷格式错误: %v", err)
		}
		sid := strings.TrimSpace(p.SessionID)
		tok := strings.TrimSpace(p.Token)
		cid := strings.TrimSpace(p.ContainerID)
		if sid == "" || tok == "" || cid == "" {
			return nil, badRequestf("session_id、token 与 container_id 不能为空")
		}
		cmd := p.Command
		if len(cmd) == 0 {
			cmd = []string{"/bin/sh"}
		}

		// 同步打开并劫持容器 PTY：容器不存在/已停止时立刻通过 RPC 报错，避免浏览器白等隧道。
		sess, err := termRT.OpenContainerTerminal(ctx, cid, envelope.TerminalOpenOptions{
			Command: cmd,
			User:    strings.TrimSpace(p.User),
			WorkDir: strings.TrimSpace(p.WorkDir),
			Cols:    p.Cols,
			Rows:    p.Rows,
		})
		if err != nil {
			return nil, err
		}

		// 异步反连 Hub 独立终端隧道并开始全双工桥接
		go func() {
			dialCtx, cancel := context.WithTimeout(rootCtx, 15*time.Second)
			ws, derr := dial(dialCtx, sid, tok)
			cancel()
			if derr != nil {
				_ = sess.Close()
				if log != nil {
					log.Warn("终端反向隧道建立失败", "session_id", sid, "container_id", cid, "error", derr)
				}
				return
			}
			link.ServeTerminalBridge(rootCtx, ws, sess)
		}()

		return envelope.ContainerTerminalOpenResult{
			SessionID: sid,
			Accepted:  true,
		}, nil
	})
}

// RegisterEmbeddedTerminal 为 Hub 内嵌本机执行器登记交互终端能力标记。
// 本机终端由 Hub 直接在进程内调用 embedded.Executor.OpenTerminal，不走反向隧道。
func RegisterEmbeddedTerminal(reg *Registry, rt runtime.Runtime) {
	if reg == nil {
		return
	}
	if _, ok := rt.(runtime.ContainerTerminalRuntime); !ok {
		return
	}
	reg.Register(envelope.MethodContainerTerminalOpen, func(context.Context, []byte) (any, error) {
		return nil, envelope.NewError(envelope.CodeUnsupported, "本机执行器终端由 Hub 进程内直连，不走控制信令 RPC")
	})
}
