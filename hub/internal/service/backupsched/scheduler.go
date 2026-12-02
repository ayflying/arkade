package backupsched

import (
	"context"
	"fmt"
	"log/slog"
	"sync"
	"time"

	"arkade/hub/internal/store"
)

// StoreBackend 抽象定时备份表读写，便于单测注入内存桩。
type StoreBackend interface {
	ListDueComposeBackupSchedules(ctx context.Context, nowUnix int64) ([]store.ComposeBackupSchedule, error)
	AdvanceComposeBackupScheduleNext(ctx context.Context, agentID, stackName string, nextRunAt int64) error
	RecordComposeBackupScheduleRun(ctx context.Context, agentID, stackName string, runAt, nextRunAt int64, status, errMsg string) error
}

// RunnerBackend 抽象向 Agent 下发编排备份的能力。
type RunnerBackend interface {
	IsOnline(agentID string) bool
	RunBackup(ctx context.Context, agentID, stackName string, includeVolumes bool) error
}

// Scheduler 周期扫描到期定时备份任务，触发 Agent 执行备份并回写结果。
type Scheduler struct {
	store    StoreBackend
	runner   RunnerBackend
	log      *slog.Logger
	now      func() time.Time
	interval time.Duration

	mu     sync.Mutex
	cancel context.CancelFunc
	done   chan struct{}
}

// New 构造编排定时备份调度器（默认每 30 秒扫描一次）。
func New(st StoreBackend, runner RunnerBackend, log *slog.Logger) *Scheduler {
	if log == nil {
		log = slog.Default()
	}
	return &Scheduler{
		store:    st,
		runner:   runner,
		log:      log,
		now:      time.Now,
		interval: 30 * time.Second,
	}
}

// Start 启动后台轮询 goroutine；重复调用安全幂等。
func (s *Scheduler) Start(ctx context.Context) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.done != nil {
		return
	}
	runCtx, cancel := context.WithCancel(ctx)
	s.cancel = cancel
	s.done = make(chan struct{})
	go func() {
		defer close(s.done)
		ticker := time.NewTicker(s.interval)
		defer ticker.Stop()
		for {
			select {
			case <-runCtx.Done():
				return
			case <-ticker.C:
				s.Tick(runCtx)
			}
		}
	}()
}

// Shutdown 优雅停止后台调度器，等待在途扫描退出。
func (s *Scheduler) Shutdown(ctx context.Context) error {
	s.mu.Lock()
	cancel, done := s.cancel, s.done
	s.mu.Unlock()
	if cancel == nil {
		return nil
	}
	cancel()
	select {
	case <-done:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

// Tick 扫描并执行当前已到期的定时备份任务。
func (s *Scheduler) Tick(ctx context.Context) {
	if s.store == nil || s.runner == nil {
		return
	}
	now := s.now()
	due, err := s.store.ListDueComposeBackupSchedules(ctx, now.Unix())
	if err != nil {
		if ctx.Err() == nil {
			s.log.Warn("读取到期编排定时备份失败", "err", err)
		}
		return
	}
	for _, item := range due {
		if ctx.Err() != nil {
			return
		}
		s.executeOne(ctx, item, now)
	}
}

func (s *Scheduler) executeOne(ctx context.Context, item store.ComposeBackupSchedule, now time.Time) {
	var nextUnix int64
	if spec, err := ParseCron(item.CronExpr); err == nil {
		if next := spec.Next(now); !next.IsZero() {
			nextUnix = next.Unix()
		}
	}
	// 先推进 next_run_at，避免备份耗时较长时被下一轮 30s 扫描重复触发。
	_ = s.store.AdvanceComposeBackupScheduleNext(ctx, item.AgentID, item.StackName, nextUnix)

	runAt := now.Unix()
	if !s.runner.IsOnline(item.AgentID) {
		_ = s.store.RecordComposeBackupScheduleRun(ctx, item.AgentID, item.StackName, runAt, nextUnix, "failed", "服务器当前离线，已跳过本次定时备份")
		return
	}
	runCtx, cancel := context.WithTimeout(ctx, 10*time.Minute)
	defer cancel()
	if err := s.runner.RunBackup(runCtx, item.AgentID, item.StackName, item.IncludeVolumes); err != nil {
		s.log.Warn("定时编排备份失败", "agent_id", item.AgentID, "stack", item.StackName, "err", err)
		_ = s.store.RecordComposeBackupScheduleRun(ctx, item.AgentID, item.StackName, runAt, nextUnix, "failed", fmt.Sprintf("备份失败: %v", err))
		return
	}
	_ = s.store.RecordComposeBackupScheduleRun(ctx, item.AgentID, item.StackName, runAt, nextUnix, "succeeded", "")
}
