package compose

import (
	"context"
	"testing"
	"time"

	"arkade/hub/internal/agentlink"
	"arkade/hub/internal/store"
	"arkade/protocol/envelope"
)

type fakeLiveSyncStore struct {
	rec         store.ComposeStack
	updateCalls int
	syncedCalls int
	casConflict bool
	revisions   []store.ComposeStackRevision
}

func (f *fakeLiveSyncStore) GetComposeStack(context.Context, string, string) (store.ComposeStack, error) {
	return f.rec, nil
}

func (f *fakeLiveSyncStore) UpdateComposeProject(_ context.Context, agentID, name, content, envContent, configHash string, expectedVersion int64, at time.Time) (store.ComposeStack, bool, error) {
	f.updateCalls++
	if f.casConflict || f.rec.Version != expectedVersion {
		return store.ComposeStack{}, false, nil
	}
	f.rec.Content = content
	f.rec.EnvContent = envContent
	f.rec.ConfigHash = configHash
	f.rec.Version++
	f.rec.ActiveRevision = f.rec.Version
	f.rec.UpdatedAt = at
	return f.rec, true, nil
}

func (f *fakeLiveSyncStore) MarkComposeStackSynced(context.Context, string, string) error {
	f.syncedCalls++
	f.rec.SyncedAt = time.Now().UTC()
	return nil
}

func (f *fakeLiveSyncStore) RecordComposeRevision(_ context.Context, rev store.ComposeStackRevision, _ int) error {
	f.revisions = append(f.revisions, rev)
	return nil
}

type fakeLiveConfigReader struct {
	res   envelope.ComposeConfigReadResult
	err   *agentlink.ConnError
	calls int
}

func (f *fakeLiveConfigReader) ComposeConfigRead(context.Context, string, envelope.ComposeConfigReadPayload) (envelope.ComposeConfigReadResult, *agentlink.ConnError) {
	f.calls++
	if f.err != nil {
		return envelope.ComposeConfigReadResult{}, f.err
	}
	return f.res, nil
}

func TestSyncLiveFromAgentUpdatesSyncedStack(t *testing.T) {
	baseTime := time.Unix(1_700_000_000, 0).UTC()
	oldContent := "services:\n  web:\n    image: nginx:1.25\n"
	newContent := "services:\n  web:\n    image: nginx:1.27\n"
	newEnv := "PORT=8080\n"

	rec := store.ComposeStack{
		AgentID:    "ag-1",
		Name:       "demo",
		Content:    oldContent,
		EnvContent: "PORT=80\n",
		ConfigHash: ProjectHash(oldContent, "PORT=80\n"),
		Version:    2,
		UpdatedAt:  baseTime,
		SyncedAt:   baseTime,
	}
	db := &fakeLiveSyncStore{rec: rec}
	ops := &fakeLiveConfigReader{
		res: envelope.ComposeConfigReadResult{
			Name:       "demo",
			Exists:     true,
			Content:    newContent,
			EnvContent: newEnv,
			HasEnv:     true,
			ConfigHash: ProjectHash(newContent, newEnv),
		},
	}

	if !ShouldAutoSyncLive(rec, ops.res.ConfigHash) {
		t.Fatal("已同步基线且远端哈希不同时应触发自动同步")
	}

	updated, synced := SyncLiveFromAgent(context.Background(), db, ops, nil, "ag-1", rec)
	if !synced {
		t.Fatal("应成功自动同步服务器变更")
	}
	if updated.Content != newContent || updated.EnvContent != newEnv {
		t.Fatalf("同步后的内容不匹配: %+v", updated)
	}
	if updated.ConfigHash != ProjectHash(newContent, newEnv) || updated.Version != 3 {
		t.Fatalf("同步后的哈希或版本号异常: hash=%s ver=%d", updated.ConfigHash, updated.Version)
	}
	if db.syncedCalls != 1 || updated.SyncedAt.IsZero() {
		t.Fatalf("同步后必须更新 synced_at: calls=%d syncedAt=%v", db.syncedCalls, updated.SyncedAt)
	}
	if len(db.revisions) != 1 || db.revisions[0].Source != "auto_sync" {
		t.Fatalf("同步后应记录 source=auto_sync 的历史版本: %+v", db.revisions)
	}
	// 同步完成后 StackViewOf 不再报告 drift
	view := StackViewOf(updated, &envelope.ComposeProjectSummary{
		Name:       "demo",
		Status:     "running",
		ConfigHash: ops.res.ConfigHash,
	})
	if view.Drift {
		t.Fatal("自动同步完成后不应再报 drift")
	}
}

func TestSyncLiveFromAgentSkipsUnsyncedHubChanges(t *testing.T) {
	baseTime := time.Unix(1_700_000_000, 0).UTC()
	content := "services:\n  web:\n    image: nginx:1.25\n"
	cases := []struct {
		name string
		rec  store.ComposeStack
	}{
		{
			name: "从未同步到服务器",
			rec: store.ComposeStack{
				AgentID: "ag-1", Name: "demo", Content: content, ConfigHash: "h1", Version: 1,
				UpdatedAt: baseTime, SyncedAt: time.Time{},
			},
		},
		{
			name: "Hub 侧有更新的未下发保存",
			rec: store.ComposeStack{
				AgentID: "ag-1", Name: "demo", Content: content, ConfigHash: "h1", Version: 2,
				UpdatedAt: baseTime.Add(5 * time.Second), SyncedAt: baseTime,
			},
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if CanAutoSyncLive(tc.rec) || ShouldAutoSyncLive(tc.rec, "different") {
				t.Fatal("Hub 存在未下发保存时绝不能被服务器文件自动覆盖")
			}
			db := &fakeLiveSyncStore{rec: tc.rec}
			ops := &fakeLiveConfigReader{
				res: envelope.ComposeConfigReadResult{Exists: true, Content: "services:\n  web:\n    image: nginx:1.27\n"},
			}
			got, synced := SyncLiveFromAgent(context.Background(), db, ops, nil, "ag-1", tc.rec)
			if synced || ops.calls != 0 || db.updateCalls != 0 || got.ConfigHash != tc.rec.ConfigHash {
				t.Fatalf("不应发起读取或写库: synced=%v ops=%d db=%d", synced, ops.calls, db.updateCalls)
			}
		})
	}
}

func TestSyncLiveFromAgentHandlesValidationErrorAndConcurrency(t *testing.T) {
	baseTime := time.Unix(1_700_000_000, 0).UTC()
	oldContent := "services:\n  web:\n    image: nginx:1.25\n"
	rec := store.ComposeStack{
		AgentID: "ag-1", Name: "demo", Content: oldContent, ConfigHash: ProjectHash(oldContent, ""), Version: 1,
		UpdatedAt: baseTime, SyncedAt: baseTime,
	}

	// 1. 远端文件校验失败（含非法空字符的 .env 或空 compose.yml）时不覆盖 Hub
	dbInvalid := &fakeLiveSyncStore{rec: rec}
	opsInvalid := &fakeLiveConfigReader{
		res: envelope.ComposeConfigReadResult{Exists: true, Content: oldContent + "\n", EnvContent: "BAD=\x00val\n"},
	}
	if got, synced := SyncLiveFromAgent(context.Background(), dbInvalid, opsInvalid, nil, "ag-1", rec); synced || dbInvalid.updateCalls != 0 || got.Content != oldContent {
		t.Fatalf("非法 .env 不应覆盖 Hub: synced=%v calls=%d", synced, dbInvalid.updateCalls)
	}
	opsBlank := &fakeLiveConfigReader{
		res: envelope.ComposeConfigReadResult{Exists: true, Content: "   \n"},
	}
	if got, synced := SyncLiveFromAgent(context.Background(), dbInvalid, opsBlank, nil, "ag-1", rec); synced || dbInvalid.updateCalls != 0 || got.Content != oldContent {
		t.Fatalf("空白 compose.yml 不应覆盖 Hub: synced=%v calls=%d", synced, dbInvalid.updateCalls)
	}

	// 2. Agent 离线时静默降级返回原记录
	dbOffline := &fakeLiveSyncStore{rec: rec}
	opsOffline := &fakeLiveConfigReader{
		err: &agentlink.ConnError{Code: envelope.CodeAgentOffline, Message: "offline"},
	}
	if got, synced := SyncLiveFromAgent(context.Background(), dbOffline, opsOffline, nil, "ag-1", rec); synced || got.Content != oldContent {
		t.Fatalf("Agent 离线时应静默返回原记录: synced=%v", synced)
	}

	// 3. 并发 CAS 冲突时回读库中最新记录
	newContent := "services:\n  web:\n    image: nginx:1.27\n"
	newHash := ProjectHash(newContent, "")
	alreadySynced := rec
	alreadySynced.Content = newContent
	alreadySynced.ConfigHash = newHash
	alreadySynced.Version = 2
	dbRace := &fakeLiveSyncStore{rec: alreadySynced, casConflict: true}
	opsRace := &fakeLiveConfigReader{
		res: envelope.ComposeConfigReadResult{Exists: true, Content: newContent, ConfigHash: newHash},
	}
	got, synced := SyncLiveFromAgent(context.Background(), dbRace, opsRace, nil, "ag-1", rec)
	if !synced || got.Version != 2 || got.ConfigHash != newHash {
		t.Fatalf("并发已完成同步时应回读并返回最新记录: synced=%v got=%+v", synced, got)
	}
}
