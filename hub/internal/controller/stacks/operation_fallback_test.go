package stacks

import (
	"context"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"arkade/hub/internal/agentlink"
	"arkade/hub/internal/store"
	"arkade/protocol/envelope"
)

func TestFinalizedOperationFallback(t *testing.T) {
	// 1. 正常完成但 Agent 内存已过期：返回 succeeded + 明确提示
	okTask, warn := finalizedOperationFallback(store.ComposeOperation{
		TaskID:    "t1",
		Name:      "openobserve",
		Action:    "deploy",
		Finalized: true,
	}, 42)
	if okTask.Status != "succeeded" || okTask.ExitCode == nil || *okTask.ExitCode != 0 || warn != "" {
		t.Fatalf("成功终态回退异常: task=%+v warn=%q", okTask, warn)
	}
	if !okTask.Truncated || okTask.NextCursor != 43 || len(okTask.Output) != 1 {
		t.Fatalf("应附带过期说明且游标单调递增: %+v", okTask)
	}

	// 2. 执行失败的终态回退
	failTask, warn := finalizedOperationFallback(store.ComposeOperation{
		TaskID:     "t2",
		Name:       "openobserve",
		Action:     "deploy",
		Finalized:  true,
		FinalError: "compose operation failed",
	}, 10)
	if failTask.Status != "failed" || failTask.ExitCode == nil || *failTask.ExitCode != -1 || !strings.Contains(failTask.Error, "执行失败") || warn != "" {
		t.Fatalf("失败终态回退异常: task=%+v warn=%q", failTask, warn)
	}

	// 3. up 成功但期间配置被改写：保持 succeeded 并保留 syncWarning
	casUp, warn := finalizedOperationFallback(store.ComposeOperation{
		TaskID:     "t3",
		Name:       "openobserve",
		Action:     "up",
		Finalized:  true,
		FinalError: "stack changed or removed before finalization",
	}, 5)
	if casUp.Status != "succeeded" || warn == "" {
		t.Fatalf("up CAS 冲突回退应保留 syncWarning: task=%+v warn=%q", casUp, warn)
	}

	// 4. remove 因期间改写未删记录：如实报 failed
	casRemove, _ := finalizedOperationFallback(store.ComposeOperation{
		TaskID:     "t4",
		Name:       "openobserve",
		Action:     "remove",
		Finalized:  true,
		FinalError: "stack changed or removed before finalization",
	}, 5)
	if casRemove.Status != "failed" || casRemove.ExitCode == nil || *casRemove.ExitCode != -1 {
		t.Fatalf("remove CAS 冲突回退应报 failed: %+v", casRemove)
	}
}

func TestWatcherStopsOnAgentNotFound(t *testing.T) {
	var watchers operationWatchers
	var calls atomic.Int32
	watchers.start(store.ComposeOperation{
		AgentID: "agent",
		TaskID:  "gone-task",
		Name:    "openobserve",
		Action:  "deploy",
	}, time.Millisecond,
		func(context.Context, string, envelope.ComposeOperationGetPayload) (envelope.ComposeOperationResult, *agentlink.ConnError) {
			calls.Add(1)
			return envelope.ComposeOperationResult{}, &agentlink.ConnError{Code: envelope.CodeNotFound, Message: "gone"}
		}, nil)

	time.Sleep(30 * time.Millisecond)
	if err := watchers.close(context.Background()); err != nil {
		t.Fatal(err)
	}
	if got := calls.Load(); got != 1 {
		t.Fatalf("收到 CodeNotFound 后 watcher 应立即退出而不是反复空轮询，实际轮询 %d 次", got)
	}
}
