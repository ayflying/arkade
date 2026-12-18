package agents

import (
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"strings"
	"testing"

	"arkade/hub/internal/agentlink"
	"arkade/protocol/envelope"
)

type uninstallStubExecutor struct {
	called   bool
	response envelope.SelfUninstallResult
	err      *envelope.Error
}

func (e *uninstallStubExecutor) Call(_ context.Context, method string, _ []byte) ([]byte, *envelope.Error) {
	if method != envelope.MethodSelfUninstall {
		return nil, envelope.NewError(envelope.CodeUnsupported, "unsupported")
	}
	e.called = true
	if e.err != nil {
		return nil, e.err
	}
	raw, _ := json.Marshal(e.response)
	return raw, nil
}

func TestTryUninstallAgentSuccessAndFailure(t *testing.T) {
	reg := agentlink.NewRegistry()
	c := &Controller{d: Deps{
		Registry: reg,
		Log:      slog.New(slog.NewTextHandler(io.Discard, nil)),
	}}

	execOK := &uninstallStubExecutor{
		response: envelope.SelfUninstallResult{
			Accepted: true,
			Target:   "容器 arkade-agent",
			Message:  "已触发自动卸载 容器 arkade-agent",
		},
	}
	if err := reg.RegisterLocal("agent-online-ok", execOK); err != nil {
		t.Fatal(err)
	}
	defer reg.RemoveLocal("agent-online-ok")

	ok, msg := c.tryUninstallAgent(t.Context(), "agent-online-ok")
	if !ok || !execOK.called || !strings.Contains(msg, "已触发自动卸载") {
		t.Fatalf("期望自动卸载成功，实际 ok=%v called=%v msg=%q", ok, execOK.called, msg)
	}

	execFail := &uninstallStubExecutor{
		err: envelope.NewError(envelope.CodeUnsupported, "旧版 Agent 不支持自动卸载"),
	}
	if err := reg.RegisterLocal("agent-online-old", execFail); err != nil {
		t.Fatal(err)
	}
	defer reg.RemoveLocal("agent-online-old")

	ok, msg = c.tryUninstallAgent(t.Context(), "agent-online-old")
	if ok || !strings.Contains(msg, "不支持自动卸载") {
		t.Fatalf("期望返回失败原因且不阻断，实际 ok=%v msg=%q", ok, msg)
	}
}

func TestBuildDeleteMessageScenarios(t *testing.T) {
	if m := buildDeleteMessage(true, true, "ok"); !strings.Contains(m, "已自动卸载") {
		t.Fatalf("在线卸载成功文案不符: %q", m)
	}
	if m := buildDeleteMessage(true, false, "旧版不支持"); !strings.Contains(m, "旧版不支持") {
		t.Fatalf("在线卸载失败文案不符: %q", m)
	}
	if m := buildDeleteMessage(false, false, ""); !strings.Contains(m, "停止重试") {
		t.Fatalf("离线删除文案不符: %q", m)
	}
	raw, _ := json.Marshal(envelope.SelfUninstallResult{Accepted: true, Target: "Deployment/arkade-agent"})
	if !strings.Contains(string(raw), `"accepted":true`) {
		t.Fatalf("序列化不符: %s", string(raw))
	}
}
