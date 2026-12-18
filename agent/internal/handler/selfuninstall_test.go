package handler

import (
	"context"
	"encoding/json"
	"sync/atomic"
	"testing"
	"time"

	"arkade/agent/internal/runtime"
	"arkade/protocol/envelope"
)

type fakeUninstallRuntime struct {
	runtime.Runtime
	target  runtime.SelfUninstallTarget
	execCnt atomic.Int32
	done    chan runtime.SelfUninstallTarget
}

func (f *fakeUninstallRuntime) ResolveSelfUninstall(context.Context) (runtime.SelfUninstallTarget, error) {
	return f.target, nil
}

func (f *fakeUninstallRuntime) ExecuteSelfUninstall(_ context.Context, target runtime.SelfUninstallTarget) error {
	f.execCnt.Add(1)
	if f.done != nil {
		f.done <- target
	}
	return nil
}

func TestSelfUninstallHandlerSchedulesOnce(t *testing.T) {
	origDelay := selfUninstallDelay
	selfUninstallDelay = 0
	t.Cleanup(func() { selfUninstallDelay = origDelay })

	rt := &fakeUninstallRuntime{
		Runtime: runtime.NewNone(""),
		target:  runtime.SelfUninstallTarget{ContainerID: "abc123", Name: "arkade-agent"},
		done:    make(chan runtime.SelfUninstallTarget, 2),
	}
	reg := NewRegistry()
	RegisterSelfUninstall(reg, rt, nil)

	req, err := envelope.NewRequest("u-1", envelope.MethodSelfUninstall, "agent:test", envelope.SelfUninstallPayload{Reason: "deleted"})
	if err != nil {
		t.Fatal(err)
	}
	resp := reg.Dispatch(t.Context(), req)
	if resp.Error != nil {
		t.Fatalf("unexpected error: %v", resp.Error)
	}
	var out envelope.SelfUninstallResult
	if err := json.Unmarshal(resp.Payload, &out); err != nil {
		t.Fatal(err)
	}
	if !out.Accepted || out.Target != "容器 arkade-agent" {
		t.Fatalf("unexpected result: %+v", out)
	}

	select {
	case got := <-rt.done:
		if got.ContainerID != "abc123" {
			t.Fatalf("unexpected executed target: %+v", got)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("等待异步自卸载执行超时")
	}

	// 二次调用幂等返回 Accepted，不重复触发卸载。
	resp2 := reg.Dispatch(t.Context(), req)
	if resp2.Error != nil {
		t.Fatalf("second call unexpected error: %v", resp2.Error)
	}
	time.Sleep(50 * time.Millisecond)
	if got := rt.execCnt.Load(); got != 1 {
		t.Fatalf("自卸载应只执行一次，实际 %d", got)
	}
}
