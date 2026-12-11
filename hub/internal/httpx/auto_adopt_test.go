package httpx

import (
	"context"
	"strings"
	"testing"
	"time"

	"arkade/hub/internal/agentlink"
	"arkade/hub/internal/store"
	"arkade/protocol/envelope"
)

type autoBackendFake struct {
	calls       []string
	projects    []envelope.ComposeProjectSummary
	content     string
	envContent  string
	adoptedEnv  string
	blockers    []string
	badHash     bool
	adoptFail   bool
	// sourceErr 让"读配置这一步就失败"可被构造（模拟缺镜像、超时等环境问题）。
	sourceErr *agentlink.ConnError
}

func (f *autoBackendFake) ComposeList(context.Context, string) (envelope.ComposeListResult, *agentlink.ConnError) {
	f.calls = append(f.calls, "list")
	if len(f.projects) > 0 {
		return envelope.ComposeListResult{Projects: f.projects}, nil
	}
	return envelope.ComposeListResult{External: []envelope.ComposeProjectSummary{{Name: "auto-test"}}}, nil
}
func (f *autoBackendFake) ComposeConfigRead(_ context.Context, _ string, p envelope.ComposeConfigReadPayload) (envelope.ComposeConfigReadResult, *agentlink.ConnError) {
	f.calls = append(f.calls, "config_read")
	return envelope.ComposeConfigReadResult{
		Name:       p.Name,
		Exists:     true,
		Content:    f.content,
		EnvContent: f.envContent,
		HasEnv:     strings.TrimSpace(f.envContent) != "",
		ConfigHash: composeProjectHash(f.content, f.envContent),
	}, nil
}
func (f *autoBackendFake) ComposeSource(context.Context, string, string) (envelope.ComposeSourceResult, *agentlink.ConnError) {
	f.calls = append(f.calls, "source")
	if f.sourceErr != nil {
		return envelope.ComposeSourceResult{}, f.sourceErr
	}
	h := composeProjectHash(f.content, f.envContent)
	if f.badHash {
		h = "bad"
	}
	return envelope.ComposeSourceResult{Name: "auto-test", Content: f.content, EnvContent: f.envContent, ConfigHash: h, Blockers: f.blockers}, nil
}
func (f *autoBackendFake) ComposePreview(_ context.Context, _ string, p envelope.ComposePreviewPayload) (envelope.ComposePreviewResult, *agentlink.ConnError) {
	f.calls = append(f.calls, "preview")
	return envelope.ComposePreviewResult{CanImport: true, ConfigHash: composeProjectHash(p.Content, p.EnvContent)}, nil
}
func (f *autoBackendFake) ComposeAdopt(_ context.Context, _ string, p envelope.ComposeAdoptPayload) (envelope.ComposeAdoptResult, *agentlink.ConnError) {
	f.calls = append(f.calls, "adopt")
	f.adoptedEnv = p.EnvContent
	return envelope.ComposeAdoptResult{Adopted: !f.adoptFail, ConfigHash: p.ExpectedContentHash}, nil
}
func TestAutoAdoptSafeRegistrationAndIdempotence(t *testing.T) {
	e := newTestEnv(t)
	ctx := context.Background()
	f := &autoBackendFake{content: "services:\n  app:\n    image: alpine:3.20\n"}
	a := newAutoAdopter(e.db, f, nil)
	a.scan(ctx, "test-agent")
	r, err := e.db.GetComposeStack(ctx, "test-agent", "auto-test")
	if err != nil {
		t.Fatal(err)
	}
	if r.Content != f.content || r.SyncedAt.IsZero() || r.Version != 1 {
		t.Fatalf("incorrect registration: %+v", r)
	}
	if a.state("test-agent", "auto-test").Status != "adopted" {
		t.Fatal("not adopted")
	}
	before := len(f.calls)
	a.scan(ctx, "test-agent")
	if len(f.calls) != before+1 {
		t.Fatalf("repeat mutated: %v", f.calls)
	}
}
func TestAutoAdoptBlockedOrHashMismatchNeverWrites(t *testing.T) {
	for _, tc := range []struct {
		name     string
		blockers []string
		badHash  bool
	}{{"unsafe", []string{"包含外部文件依赖"}, false}, {"changed", nil, true}} {
		t.Run(tc.name, func(t *testing.T) {
			e := newTestEnv(t)
			f := &autoBackendFake{content: "services: {}", blockers: tc.blockers, badHash: tc.badHash}
			a := newAutoAdopter(e.db, f, nil)
			a.scan(context.Background(), "a")
			rows, err := e.db.ListComposeStacks(context.Background(), "a")
			if err != nil || len(rows) != 0 {
				t.Fatal("blocked project persisted")
			}
			if len(f.calls) != 2 {
				t.Fatalf("unsafe RPC: %v", f.calls)
			}
			if a.state("a", "auto-test").Status != "skipped" {
				t.Fatal("missing reason")
			}
		})
	}
}

// TestAutoAdoptRetryAndNeverOverwriteDifferentConfig 覆盖三件事：
//  1. 环境性失败要落库并按退避排期（不是 30 秒硬刷）；
//  2. 退避期内不再重复读取配置（也就是不再创建 helper 容器）；
//  3. 手动重试清掉结论后才能恢复，且绝不会覆盖用户已保存的同名配置。
func TestAutoAdoptRetryAndNeverOverwriteDifferentConfig(t *testing.T) {
	e := newTestEnv(t)
	f := &autoBackendFake{content: "services: {}", adoptFail: true}
	a := newAutoAdopter(e.db, f, nil)
	ctx := context.Background()
	a.scan(ctx, "a")
	r, err := e.db.GetComposeStack(ctx, "a", "auto-test")
	if err != nil || !r.SyncedAt.IsZero() {
		t.Fatal("failed adopt marked synced")
	}

	// 失败结论必须落库：重启后不该把所有失败项重新扫一遍。
	prev, err := e.db.GetAutoAdoptState(ctx, "a", "auto-test")
	if err != nil {
		t.Fatalf("失败结论未落库: %v", err)
	}
	if prev.Status != store.AutoAdoptStatusFailed || prev.Attempts != 1 {
		t.Fatalf("失败结论不符: %+v", prev)
	}
	if prev.NextCheckAt.IsZero() || prev.NextCheckAt.Before(time.Now()) {
		t.Fatalf("失败后应排到将来的重试时间: %v", prev.NextCheckAt)
	}

	// 退避期内再扫一轮：除了列项目，不应有任何读取配置/接管的调用。
	before := len(f.calls)
	a.scan(ctx, "a")
	if len(f.calls) != before+1 {
		t.Fatalf("退避期内不应重读配置: %v", f.calls)
	}

	// 手动重试（页面上那个按钮）清掉结论后，下一轮才真正重新读取。
	if err := a.RetryAutoAdopt(ctx, "a", "auto-test"); err != nil {
		t.Fatal(err)
	}
	if _, err := e.db.GetAutoAdoptState(ctx, "a", "auto-test"); err == nil {
		t.Fatal("重试后结论应被清除")
	}
	f.adoptFail = false
	a.scan(ctx, "a")
	r, err = e.db.GetComposeStack(ctx, "a", "auto-test")
	if err != nil || r.SyncedAt.IsZero() {
		t.Fatal("retry failed")
	}
	// 接管成功后残留的结论行也要清掉，否则下次 synced_at 被重置会带着老结论卡住。
	if _, err := e.db.GetAutoAdoptState(ctx, "a", "auto-test"); err == nil {
		t.Fatal("接管成功后不应残留结论")
	}

	// 未同步同名记录内容不同，自动发现绝不能替换用户已保存内容。
	other := store.ComposeStack{ID: "different", AgentID: "b", Name: "auto-test", Content: "user-data", ConfigHash: "different", Version: 4, CreatedAt: time.Now(), UpdatedAt: time.Now()}
	if err := e.db.CreateComposeStack(ctx, other); err != nil {
		t.Fatal(err)
	}
	before = len(f.calls)
	a.scan(ctx, "b")
	// 只允许 list + source：读到内容不同就必须停手，不能进入 preview/adopt。
	if len(f.calls) != before+2 {
		t.Fatal("different config reached adopt")
	}
	got, _ := e.db.GetComposeStack(ctx, "b", "auto-test")
	if got.Content != "user-data" || got.Version != 4 {
		t.Fatal("overwrote user record")
	}
}

// TestAutoAdoptDependencyMissingIsRetryable 验证"服务器缺 helper 基础镜像"这类
// 环境问题按可自愈处理。
//
// 回归背景：这个错误以前被 Agent 报成 unsupported，于是 Hub 判成确定性阻塞，
// 落地成 skipped 并永久停扫——用户照着提示把镜像拉下来，后台却再也不会试。
// 因此这里锁住两点：
//  1. 结论必须是 failed（会退避重试），不是 skipped；
//  2. 原因里要保留 Agent 给出的具体信息（缺的是哪个镜像），不能被泛泛文案盖掉。
func TestAutoAdoptDependencyMissingIsRetryable(t *testing.T) {
	e := newTestEnv(t)
	msg := "服务器上缺少文件助手镜像 alpine:3.20，可在「镜像」页拉取"
	f := &autoBackendFake{sourceErr: &agentlink.ConnError{Code: envelope.CodeDependencyMissing, Message: msg}}
	a := newAutoAdopter(e.db, f, nil)
	a.scan(context.Background(), "a")
	prev, err := e.db.GetAutoAdoptState(context.Background(), "a", "auto-test")
	if err != nil {
		t.Fatalf("结论未落库: %v", err)
	}
	if prev.Status != store.AutoAdoptStatusFailed {
		t.Fatalf("缺依赖属于环境问题，应落 failed 并按退避重试，实际: %+v", prev)
	}
	if prev.NextCheckAt.IsZero() {
		t.Fatal("可自愈的失败必须排定下一次扫描")
	}
	if !strings.Contains(prev.Reason, msg) {
		t.Fatalf("原因应保留 Agent 给出的具体信息，实际: %s", prev.Reason)
	}
	if !strings.Contains(prev.Reason, "将按退避自动重试") {
		t.Fatalf("可自愈失败应告知会自动重试，实际: %s", prev.Reason)
	}
}

// TestAutoAdoptPreservesEnvContent 验证自动接管带 .env / stack.env 的外部编排时，
// Hub 数据库记录与下发给 Agent 的 ComposeAdopt 均完整保留 EnvContent。
func TestAutoAdoptPreservesEnvContent(t *testing.T) {
	e := newTestEnv(t)
	ctx := context.Background()
	f := &autoBackendFake{
		content:    "services:\n  hindsight:\n    image: hindsight:1.1.0\n",
		envContent: "HINDSIGHT_API_KEY=demo-key\nMODE=prod\n",
	}
	a := newAutoAdopter(e.db, f, nil)
	a.scan(ctx, "test-agent")

	r, err := e.db.GetComposeStack(ctx, "test-agent", "auto-test")
	if err != nil {
		t.Fatal(err)
	}
	if r.EnvContent != f.envContent {
		t.Fatalf("Hub 记录未保留 EnvContent: got=%q want=%q", r.EnvContent, f.envContent)
	}
	if f.adoptedEnv != f.envContent {
		t.Fatalf("ComposeAdopt 未下发 EnvContent: got=%q want=%q", f.adoptedEnv, f.envContent)
	}
	if r.ConfigHash != composeProjectHash(f.content, f.envContent) {
		t.Fatalf("ConfigHash 未覆盖 EnvContent: %s", r.ConfigHash)
	}
}

// TestAutoAdoptRespectsGlobalSettingAndMarkSkipped 验证全局自动接管开关关闭时跳过扫描，
// 以及单个编排调用 MarkSkipped（如解除纳管）后不再被后台重新接管。
func TestAutoAdoptRespectsGlobalSettingAndMarkSkipped(t *testing.T) {
	e := newTestEnv(t)
	ctx := context.Background()
	f := &autoBackendFake{content: "services:\n  web:\n    image: nginx:1.25\n"}
	a := newAutoAdopter(e.db, f, nil)

	// 1. 关闭全局自动接管后，scan 不应发起接管，state 应提示已关闭。
	s, err := e.db.GetSystemSettings(ctx)
	if err != nil {
		t.Fatal(err)
	}
	s.AutoAdoptEnabled = false
	if err := e.db.UpdateSystemSettings(ctx, s, s.Version); err != nil {
		t.Fatal(err)
	}
	a.scan(ctx, "test-agent")
	if _, err := e.db.GetComposeStack(ctx, "test-agent", "auto-test"); err == nil {
		t.Fatal("全局自动接管关闭时不应接管外部编排")
	}
	st := a.state("test-agent", "auto-test")
	if st.Status != store.AutoAdoptStatusSkipped || !strings.Contains(st.Reason, "关闭自动接管") {
		t.Fatalf("关闭开关后状态应为 skipped 并说明已关闭，实际: %+v", st)
	}

	// 2. 重新开启全局自动接管，但对目标编排调用 MarkSkipped（解除纳管语义），scan 仍不应重新接管。
	s, err = e.db.GetSystemSettings(ctx)
	if err != nil {
		t.Fatal(err)
	}
	s.AutoAdoptEnabled = true
	if err := e.db.UpdateSystemSettings(ctx, s, s.Version); err != nil {
		t.Fatal(err)
	}
	a.MarkSkipped(ctx, "test-agent", "auto-test", "已手动解除纳管")
	a.scan(ctx, "test-agent")
	if _, err := e.db.GetComposeStack(ctx, "test-agent", "auto-test"); err == nil {
		t.Fatal("已手动解除纳管的编排不应被后台重新自动接管")
	}

	// 3. 手动清除结论（重试扫描）后，下一轮可恢复自动接管。
	if err := a.RetryAutoAdopt(ctx, "test-agent", "auto-test"); err != nil {
		t.Fatal(err)
	}
	a.scan(ctx, "test-agent")
	if _, err := e.db.GetComposeStack(ctx, "test-agent", "auto-test"); err != nil {
		t.Fatalf("重试扫描后应恢复自动接管，实际失败: %v", err)
	}
}

// TestAutoAdoptSyncsManagedLiveChanges 验证已纳管编排在服务器上被直接修改文件后，
// 后台扫描自动拉回最新 compose.yml 与 .env 到 Hub，且即使全局关闭外部项目自动接管依然生效。
func TestAutoAdoptSyncsManagedLiveChanges(t *testing.T) {
	e := newTestEnv(t)
	ctx := context.Background()

	oldContent := "services:\n  web:\n    image: nginx:1.25\n"
	oldEnv := "PORT=80\n"
	now := time.Now().UTC().Add(-time.Minute)
	if err := e.db.CreateComposeStack(ctx, store.ComposeStack{
		ID:         "stk-sync-1",
		AgentID:    "test-agent",
		Name:       "live-app",
		Content:    oldContent,
		EnvContent: oldEnv,
		ConfigHash: composeProjectHash(oldContent, oldEnv),
		Version:    1,
		CreatedAt:  now,
		UpdatedAt:  now,
		SyncedAt:   now,
	}); err != nil {
		t.Fatal(err)
	}

	// 关闭外部自动接管，验证已纳管编排的服务器变更仍能自动同步回 Hub。
	s, err := e.db.GetSystemSettings(ctx)
	if err != nil {
		t.Fatal(err)
	}
	s.AutoAdoptEnabled = false
	if err := e.db.UpdateSystemSettings(ctx, s, s.Version); err != nil {
		t.Fatal(err)
	}

	newContent := "services:\n  web:\n    image: nginx:1.27\n"
	newEnv := "PORT=8080\n"
	newHash := composeProjectHash(newContent, newEnv)
	f := &autoBackendFake{
		projects:   []envelope.ComposeProjectSummary{{Name: "live-app", Status: "running", ConfigHash: newHash}},
		content:    newContent,
		envContent: newEnv,
	}
	a := newAutoAdopter(e.db, f, nil)
	a.scan(ctx, "test-agent")

	got, err := e.db.GetComposeStack(ctx, "test-agent", "live-app")
	if err != nil {
		t.Fatal(err)
	}
	if got.Content != newContent || got.EnvContent != newEnv || got.ConfigHash != newHash {
		t.Fatalf("服务器修改后的配置未自动同步到 Hub: got=%+v", got)
	}
	if got.Version != 2 || got.SyncedAt.IsZero() {
		t.Fatalf("同步后版本号或 synced_at 异常: version=%d syncedAt=%v", got.Version, got.SyncedAt)
	}
}
