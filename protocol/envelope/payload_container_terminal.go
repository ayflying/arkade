package envelope

import (
	"context"
	"io"
)

// payload_container_terminal.go 定义容器交互式 PTY 终端的信令载荷与流式控制帧。
//
// 架构边界：
//   - 控制通道仅用于一次轻量的 container.terminal.open 握手（下发一次性 session_id 与 token）；
//   - 终端输入输出字节流通过独立的 WebSocket 隧道（/agent/terminal ↔ /api/.../terminal）以二进制帧透传；
//   - 终端窗口大小变更（resize）与结束/错误通知通过 JSON 文本帧传递，不混入原始字节流。

// ContainerTerminalOpenPayload 是 container.terminal.open 的请求载荷。
type ContainerTerminalOpenPayload struct {
	SessionID   string   `json:"session_id"`
	Token       string   `json:"token"`
	ContainerID string   `json:"container_id"`
	Command     []string `json:"command"`
	User        string   `json:"user,omitempty"`
	WorkDir     string   `json:"workdir,omitempty"`
	Cols        int      `json:"cols,omitempty"`
	Rows        int      `json:"rows,omitempty"`
}

// ContainerTerminalOpenResult 是 container.terminal.open 的应答载荷。
type ContainerTerminalOpenResult struct {
	SessionID string `json:"session_id"`
	Accepted  bool   `json:"accepted"`
}

// TerminalControlFrame 是终端 WebSocket 文本控制帧（resize / error / exit）。
type TerminalControlFrame struct {
	Type    string `json:"type"`
	Cols    int    `json:"cols,omitempty"`
	Rows    int    `json:"rows,omitempty"`
	Message string `json:"message,omitempty"`
}

// TerminalOpenOptions 描述打开交互式 PTY 的参数，供本机内嵌执行器与远程 Agent 共用。
type TerminalOpenOptions struct {
	Command []string
	User    string
	WorkDir string
	Cols    int
	Rows    int
}

// TerminalSession 表示已连接的容器 PTY 双向流，支持窗口尺寸调整与资源关闭。
type TerminalSession interface {
	io.ReadWriteCloser
	Resize(ctx context.Context, cols, rows int) error
}
