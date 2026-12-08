package backupsched

import (
	"context"
	"errors"
	"testing"
	"time"

	"arkade/hub/internal/store"
)

func TestParseCronAndNext(t *testing.T) {
	spec, err := ParseCron("0 3 * * *")
	if err != nil {
		t.Fatalf("ParseCron 失败: %v", err)
	}
	base := time.Date(2026, 12, 2, 10, 30, 0, 0, time.UTC)
	got := spec.Next(base)
	want := time.Date(2026, 12, 3, 3, 0, 0, 0, time.UTC)
	if !got.Equal(want) {
		t.Fatalf("Next = %v，期望 %v", got, want)
	}

	stepSpec, err := ParseCron("*/15 * * * *")
	if err != nil {
		t.Fatalf("ParseCron 步长失败: %v", err)
	}
	got2 := stepSpec.Next(time.Date(2026, 12, 2, 10, 14, 0, 0, time.UTC))
	want2 := time.Date(2026, 12, 2, 10, 15, 0, 0, time.UTC)
	if !got2.Equal(want2) {
		t.Fatalf("步长 Next = %v，期望 %v", got2, want2)
	}

	// 周日 7 等价于 0
	sunSpec, err := ParseCron("30 4 * * 7")
	if err != nil {
		t.Fatalf("ParseCron 周日=7 失败: %v", err)
	}
	// 2026-12-06 是周日
	got3 := sunSpec.Next(time.Date(2026, 12, 5, 12, 0, 0, 0, time.UTC))
	if got3.Weekday() != time.Sunday || got3.Hour() != 4 || got3.Minute() != 30 {
		t.Fatalf("周日匹配异常: %v", got3)
	}

	for _, bad := range []string{"", "0 3 * *", "60 3 * * *", "0 25 * * *", "0 3 * * */0"} {
		if _, err := ParseCron(bad); err == nil {
			t.Fatalf("非法 Cron 应被拒绝: %q", bad)
		}
	}
}

func TestNextNAndFormatTimezone(t *testing.T) {
	shanghai := time.FixedZone("CST", 8*3600)
	spec, err := ParseCron("30 3 * * *")
	if err != nil {
		t.Fatalf("ParseCron 失败: %v", err)
	}
	base := time.Date(2026, 12, 8, 2, 0, 0, 0, shanghai)
	runs := spec.NextN(base, 5)
	if len(runs) != 5 {
		t.Fatalf("期望 5 次，实际 %d", len(runs))
	}
	for i, ts := range runs {
		if ts.Location() != shanghai || ts.Hour() != 3 || ts.Minute() != 30 {
			t.Fatalf("第 %d 次时间异常: %v", i, ts)
		}
		if i > 0 && !ts.After(runs[i-1]) {
			t.Fatalf("时间应严格递增: %v <= %v", ts, runs[i-1])
		}
	}
	if len(spec.NextN(base, 0)) != 0 {
		t.Fatalf("count=0 应返回空切片")
	}

	label, offset := FormatTimezone(base)
	if offset != 8*3600 || label != "CST (UTC+08:00)" {
		t.Fatalf("FormatTimezone = (%q, %d)，期望 (\"CST (UTC+08:00)\", 28800)", label, offset)
	}
	utcLabel, utcOffset := FormatTimezone(time.Date(2026, 12, 8, 2, 0, 0, 0, time.UTC))
	if utcOffset != 0 || utcLabel != "UTC+00:00" {
		t.Fatalf("UTC FormatTimezone = (%q, %d)", utcLabel, utcOffset)
	}
}

type fakeSchedStore struct {
	due      []store.ComposeBackupSchedule
	advanced map[string]int64
	recorded map[string]struct {
		status string
		errMsg string
		next   int64
	}
}

func (f *fakeSchedStore) ListDueComposeBackupSchedules(_ context.Context, _ int64) ([]store.ComposeBackupSchedule, error) {
	return f.due, nil
}
func (f *fakeSchedStore) AdvanceComposeBackupScheduleNext(_ context.Context, agentID, stackName string, nextRunAt int64) error {
	f.advanced[agentID+"/"+stackName] = nextRunAt
	return nil
}
func (f *fakeSchedStore) RecordComposeBackupScheduleRun(_ context.Context, agentID, stackName string, _, nextRunAt int64, status, errMsg string) error {
	f.recorded[agentID+"/"+stackName] = struct {
		status string
		errMsg string
		next   int64
	}{status: status, errMsg: errMsg, next: nextRunAt}
	return nil
}

type fakeRunner struct {
	online map[string]bool
	fail   map[string]error
	called []string
}

func (r *fakeRunner) IsOnline(agentID string) bool { return r.online[agentID] }
func (r *fakeRunner) RunBackup(_ context.Context, agentID, stackName string, _ bool) error {
	r.called = append(r.called, agentID+"/"+stackName)
	return r.fail[agentID+"/"+stackName]
}

func TestSchedulerTickSuccessOfflineAndFailure(t *testing.T) {
	st := &fakeSchedStore{
		due: []store.ComposeBackupSchedule{
			{AgentID: "a1", StackName: "ok-stack", Enabled: true, CronExpr: "0 3 * * *", IncludeVolumes: true},
			{AgentID: "a2", StackName: "off-stack", Enabled: true, CronExpr: "0 3 * * *"},
			{AgentID: "a1", StackName: "err-stack", Enabled: true, CronExpr: "0 3 * * *"},
		},
		advanced: map[string]int64{},
		recorded: map[string]struct {
			status string
			errMsg string
			next   int64
		}{},
	}
	runner := &fakeRunner{
		online: map[string]bool{"a1": true, "a2": false},
		fail:   map[string]error{"a1/err-stack": errors.New("disk full")},
	}
	sched := New(st, runner, nil)
	sched.now = func() time.Time { return time.Date(2026, 12, 2, 3, 0, 5, 0, time.UTC) }

	sched.Tick(context.Background())

	if st.recorded["a1/ok-stack"].status != "succeeded" {
		t.Fatalf("ok-stack 应成功: %+v", st.recorded["a1/ok-stack"])
	}
	if st.recorded["a2/off-stack"].status != "failed" || st.recorded["a2/off-stack"].errMsg == "" {
		t.Fatalf("off-stack 应记录离线失败: %+v", st.recorded["a2/off-stack"])
	}
	if st.recorded["a1/err-stack"].status != "failed" {
		t.Fatalf("err-stack 应记录执行失败: %+v", st.recorded["a1/err-stack"])
	}
	if st.advanced["a1/ok-stack"] <= sched.now().Unix() {
		t.Fatalf("next_run_at 应被推进至未来: %d", st.advanced["a1/ok-stack"])
	}
}
