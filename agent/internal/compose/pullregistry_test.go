package compose

import (
	"context"
	"testing"
	"time"
)

func TestTaskTimeoutForAction(t *testing.T) {
	pm := NewPullManager(nil, context.Background())
	for _, action := range []string{ActionPull, ActionDeploy, ActionRebuild} {
		if got := pm.taskTimeoutFor(action); got != TimeoutPull {
			t.Fatalf("动作 %s 应使用 TimeoutPull(%v)，实际 %v", action, TimeoutPull, got)
		}
	}
	for _, action := range []string{ActionUp, ActionDown, ActionStop, ActionRestart, ActionBackup} {
		if got := pm.taskTimeoutFor(action); got != TimeoutLong {
			t.Fatalf("动作 %s 应使用 TimeoutLong(%v)，实际 %v", action, TimeoutLong, got)
		}
	}

	// 测试注入短超时时必须保留自定义覆盖值
	pm.timeout = 250 * time.Millisecond
	if got := pm.taskTimeoutFor(ActionDeploy); got != 250*time.Millisecond {
		t.Fatalf("自定义测试超时应优先生效，实际 %v", got)
	}
}

func TestEvictOldestFinishedLocked(t *testing.T) {
	pm := NewPullManager(nil, context.Background())
	now := time.Now()

	_, c1 := context.WithCancel(context.Background())
	_, c2 := context.WithCancel(context.Background())
	_, c3 := context.WithCancel(context.Background())
	defer c1()
	defer c2()
	defer c3()

	// 1. 全部运行中时绝不驱逐
	pm.byID["run-1"] = &PullTask{id: "run-1", requestID: "req-run-1", cancel: c1, status: PullRunning}
	pm.byRequest["req-run-1"] = "run-1"
	if pm.evictOldestFinishedLocked() {
		t.Fatal("仅有运行中任务时不得驱逐")
	}
	if _, ok := pm.byID["run-1"]; !ok {
		t.Fatal("运行中任务被误删")
	}

	// 2. 存在多条已结束任务时优先驱逐最早结束的那一条，同时清理 byRequest 索引
	pm.byID["fin-old"] = &PullTask{id: "fin-old", requestID: "req-old", cancel: c2, status: PullSucceeded, finishedAt: now.Add(-10 * time.Minute)}
	pm.byRequest["req-old"] = "fin-old"
	pm.byID["fin-new"] = &PullTask{id: "fin-new", requestID: "req-new", cancel: c3, status: PullSucceeded, finishedAt: now.Add(-2 * time.Minute)}
	pm.byRequest["req-new"] = "fin-new"

	if !pm.evictOldestFinishedLocked() {
		t.Fatal("有已结束任务时应成功驱逐一条")
	}
	if _, exists := pm.byID["fin-old"]; exists {
		t.Fatal("最早结束的任务 fin-old 应被驱逐")
	}
	if _, exists := pm.byRequest["req-old"]; exists {
		t.Fatal("被驱逐任务的 requestID 映射应同步清理")
	}
	if _, exists := pm.byID["fin-new"]; !exists {
		t.Fatal("较新的终态任务 fin-new 不应被驱逐")
	}
	if _, exists := pm.byID["run-1"]; !exists {
		t.Fatal("运行中任务 run-1 不应被驱逐")
	}
}
