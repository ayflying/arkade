package stackmigrate

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"
)

type enhancedFakeBackend struct {
	*fakeBackend
	platforms      map[string][2]string
	diskFree       map[string]uint64
	targetVolumes  []string
	targetPorts    []int
	stoppedSources []string
	cleanedCompose []string
	cleanedVolumes []string
	failOnImport   bool
}

func (e *enhancedFakeBackend) RuntimePlatform(agentID string) (string, string) {
	if p, ok := e.platforms[agentID]; ok {
		return p[0], p[1]
	}
	return "", ""
}

func (e *enhancedFakeBackend) TargetDiskFreeBytes(agentID string) (uint64, bool) {
	v, ok := e.diskFree[agentID]
	return v, ok
}

func (e *enhancedFakeBackend) ListTargetVolumes(context.Context, string) ([]string, error) {
	return e.targetVolumes, nil
}

func (e *enhancedFakeBackend) ListTargetPublishedPorts(context.Context, string) ([]int, error) {
	return e.targetPorts, nil
}

func (e *enhancedFakeBackend) StopStack(_ context.Context, agentID, stackName string) error {
	e.stoppedSources = append(e.stoppedSources, agentID+"/"+stackName)
	return nil
}

func (e *enhancedFakeBackend) CleanupTargetCompose(_ context.Context, target, stackName string) error {
	e.cleanedCompose = append(e.cleanedCompose, target+"/"+stackName)
	return nil
}

func (e *enhancedFakeBackend) CleanupTargetVolume(_ context.Context, target, vol string) error {
	e.cleanedVolumes = append(e.cleanedVolumes, target+"/"+vol)
	return nil
}

func (e *enhancedFakeBackend) ImportCompose(ctx context.Context, agent, stack, config, env, hash string) error {
	if e.failOnImport {
		return &ResidualError{
			Err:      errors.New("写入配置后校验失败"),
			Residual: Residual{ComposeWritten: true},
		}
	}
	return e.fakeBackend.ImportCompose(ctx, agent, stack, config, env, hash)
}

func TestPreflightDetectsArchPortVolumeAndDiskIssues(t *testing.T) {
	base := newFakeBackend()
	base.online["src"] = true
	base.online["dst"] = true
	base.manage["src/web"] = true
	base.manage["dst/web"] = true
	base.config = "services:\n  web:\n    image: nginx:1.27\n    ports:\n      - \"8080:80\"\n      - \"127.0.0.1:9090:9090\"\n"
	base.images = []string{"nginx:1.27"}
	base.volumeDef = VolumePlan{Volumes: []string{"app_data"}, BindDirs: 1}

	eb := &enhancedFakeBackend{
		fakeBackend: base,
		platforms: map[string][2]string{
			"src": {"linux", "amd64"},
			"dst": {"linux", "arm64"},
		},
		diskFree:      map[string]uint64{"dst": 256 << 20}, // 256 MiB < 1 GiB
		targetVolumes: []string{"app_data"},
		targetPorts:   []int{8080},
	}

	mgr := New(eb)
	defer func() { _ = mgr.Close(context.Background()) }()

	rep, err := mgr.Preflight(context.Background(), PreflightRequest{
		StackName:      "web",
		Source:         "src",
		Target:         "dst",
		IncludeVolumes: true,
		StartAfter:     true,
		OwnerID:        "u1",
	})
	if err != nil {
		t.Fatal(err)
	}
	if rep.Ready {
		t.Fatalf("目标卷冲突时 Ready 必须为 false: %+v", rep)
	}
	hasCode := func(items []PreflightIssue, code string) bool {
		for _, it := range items {
			if it.Code == code {
				return true
			}
		}
		return false
	}
	if !hasCode(rep.Blockers, "target_volume_exists") {
		t.Fatalf("应阻断目标同名卷冲突: %+v", rep.Blockers)
	}
	for _, wantWarn := range []string{"arch_mismatch", "low_disk", "port_conflict", "bind_mounts_not_migrated"} {
		if !hasCode(rep.Warnings, wantWarn) {
			t.Fatalf("应包含警告 %s，实际 %+v", wantWarn, rep.Warnings)
		}
	}
}

func TestStopSourceBeforeVolumesAndResidualCleanup(t *testing.T) {
	base := newFakeBackend()
	base.online["src"] = true
	base.online["dst"] = true
	base.manage["src/pg"] = true
	base.manage["dst/pg"] = true
	base.images = []string{"postgres:16"}
	base.volumeDef = VolumePlan{Volumes: []string{"pg_data"}}

	eb := &enhancedFakeBackend{
		fakeBackend:  base,
		failOnImport: true,
	}
	mgr := New(eb)
	defer func() { _ = mgr.Close(context.Background()) }()

	snap, err := mgr.Submit(context.Background(), Options{
		StackName:               "pg",
		Source:                  "src",
		Target:                  "dst",
		IncludeVolumes:          true,
		StopSourceBeforeVolumes: true,
		StartAfter:              false,
		RequestID:               "req-enhance-1",
		OwnerID:                 "owner-1",
	})
	if err != nil {
		t.Fatal(err)
	}

	// 等待任务进入失败终态。
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		cur, gerr := mgr.Get(snap.TaskID, 0)
		if gerr != nil {
			t.Fatal(gerr)
		}
		if cur.Status == StatusFailed {
			snap = cur
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	if snap.Status != StatusFailed {
		t.Fatalf("预期失败终态，实际 %s", snap.Status)
	}
	if len(eb.stoppedSources) != 1 || eb.stoppedSources[0] != "src/pg" {
		t.Fatalf("勾选停源一致性时应在卷迁移前停止源编排，实际 %+v", eb.stoppedSources)
	}
	if !snap.Residual.SourceStopped || !snap.Residual.ComposeWritten || len(snap.Residual.RestoredVolumeNames) != 1 || snap.Residual.RestoredVolumeNames[0] != "pg_data" {
		t.Fatalf("失败残留记录不完整: %+v", snap.Residual)
	}

	// 非本人非管理员禁止清理。
	if _, err := mgr.CleanupResidual(context.Background(), snap.TaskID, "other-user", false); !errors.Is(err, ErrTaskNotFound) {
		t.Fatalf("非本人应拒绝清理: %v", err)
	}

	// 本人一键清理目标端残留（仅清理本次写入的编排与数据卷）。
	cleanRes, err := mgr.CleanupResidual(context.Background(), snap.TaskID, "owner-1", false)
	if err != nil {
		t.Fatalf("清理失败残留不应报错: %v", err)
	}
	if !cleanRes.ComposeRemoved || len(cleanRes.VolumesRemoved) != 1 || cleanRes.VolumesRemoved[0] != "pg_data" {
		t.Fatalf("清理结果不符: %+v", cleanRes)
	}
	if len(eb.cleanedCompose) != 1 || eb.cleanedCompose[0] != "dst/pg" {
		t.Fatalf("未清理目标编排: %+v", eb.cleanedCompose)
	}
	if len(eb.cleanedVolumes) != 1 || eb.cleanedVolumes[0] != "dst/pg_data" {
		t.Fatalf("未清理目标数据卷: %+v", eb.cleanedVolumes)
	}

	// 重复清理应提示已清理过。
	if _, err := mgr.CleanupResidual(context.Background(), snap.TaskID, "owner-1", false); err == nil || !strings.Contains(err.Error(), "已清理") {
		t.Fatalf("重复清理应拒绝: %v", err)
	}
}
