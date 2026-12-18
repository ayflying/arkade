package envelope

// SelfUninstallPayload 是 self.uninstall（自动卸载 Agent 自身）的请求载荷。
type SelfUninstallPayload struct {
	// Reason 说明触发卸载的管理原因，用于 Agent 日志记录。
	Reason string `json:"reason,omitempty"`
}

// SelfUninstallResult 是 self.uninstall 的异步受理回执。
// 真正的自删除在回执发出后短暂延迟执行，避免响应帧尚未送达 Hub 就被自身进程退出打断。
type SelfUninstallResult struct {
	Accepted bool   `json:"accepted"`
	Target   string `json:"target,omitempty"`
	Message  string `json:"message,omitempty"`
}
