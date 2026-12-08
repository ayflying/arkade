package store

import (
	"context"
	"fmt"
	"testing"
	"time"
)

func TestComposeStackRevisionsRetentionAndQuery(t *testing.T) {
	db := newTestDB(t)
	ctx := context.Background()
	now := time.Now().UTC()

	s := mkStack("ag-rev", "demo", "services:\n  web:\n    image: nginx:1\n")
	if err := db.CreateComposeStack(ctx, s); err != nil {
		t.Fatal(err)
	}

	// 连续更新 24 次，总版本到 25；验证只保留最近 20 版（v6 ~ v25）。
	cur := s
	for v := 2; v <= 25; v++ {
		updated, ok, err := db.UpdateComposeProject(
			ctx, "ag-rev", "demo",
			fmt.Sprintf("services:\n  web:\n    image: nginx:%d\n", v),
			fmt.Sprintf("VER=%d\n", v),
			fmt.Sprintf("hash-%d", v),
			cur.Version,
			now.Add(time.Duration(v)*time.Second),
		)
		if err != nil || !ok {
			t.Fatalf("第 %d 次更新失败: ok=%v err=%v", v, ok, err)
		}
		cur = updated
	}

	revs, err := db.ListComposeRevisions(ctx, "ag-rev", "demo", 50)
	if err != nil {
		t.Fatal(err)
	}
	if len(revs) != DefaultMaxStackRevisions {
		t.Fatalf("应只保留 %d 个历史版本，实际 %d", DefaultMaxStackRevisions, len(revs))
	}
	if revs[0].Version != 25 || revs[len(revs)-1].Version != 6 {
		t.Fatalf("保留版本区间不符: latest=%d oldest=%d", revs[0].Version, revs[len(revs)-1].Version)
	}

	got, err := db.GetComposeRevision(ctx, "ag-rev", "demo", 20)
	if err != nil {
		t.Fatal(err)
	}
	if got.EnvContent != "VER=20\n" || got.ConfigHash != "hash-20" {
		t.Fatalf("读取指定历史版本不符: %+v", got)
	}

	if err := db.DeleteComposeStack(ctx, "ag-rev", "demo"); err != nil {
		t.Fatal(err)
	}
	after, err := db.ListComposeRevisions(ctx, "ag-rev", "demo", 20)
	if err != nil || len(after) != 0 {
		t.Fatalf("删除编排后应自动清空历史版本: err=%v len=%d", err, len(after))
	}
}

// TestComposeStackRollbackMovesActiveRevisionWithoutCreatingSnapshot 验证：
// 从 v4 回滚到 v3 时，active_revision 切回 3、乐观锁 version 推进到 5，
// 但不新增 v5 快照；随后基于 v3 再次编辑保存时连续生成 v5，不覆盖 v4 也不跳号。
func TestComposeStackRollbackMovesActiveRevisionWithoutCreatingSnapshot(t *testing.T) {
	db := newTestDB(t)
	ctx := context.Background()
	now := time.Now().UTC()

	s := mkStack("ag-rb", "demo", "services:\n  web:\n    image: nginx:1\n")
	if err := db.CreateComposeStack(ctx, s); err != nil {
		t.Fatal(err)
	}
	cur := s
	for v := 2; v <= 4; v++ {
		updated, ok, err := db.UpdateComposeProject(
			ctx, "ag-rb", "demo",
			fmt.Sprintf("services:\n  web:\n    image: nginx:%d\n", v),
			fmt.Sprintf("VER=%d\n", v),
			fmt.Sprintf("hash-%d", v),
			cur.Version,
			now.Add(time.Duration(v)*time.Second),
		)
		if err != nil || !ok {
			t.Fatalf("更新到 v%d 失败: ok=%v err=%v", v, ok, err)
		}
		cur = updated
	}

	// 回滚到 v3
	rev3, err := db.GetComposeRevision(ctx, "ag-rb", "demo", 3)
	if err != nil {
		t.Fatal(err)
	}
	rolled, ok, err := db.RollbackComposeProject(ctx, "ag-rb", "demo", rev3.Content, rev3.EnvContent, rev3.ConfigHash, 3, cur.Version, now.Add(10*time.Second))
	if err != nil || !ok {
		t.Fatalf("回滚到 v3 失败: ok=%v err=%v", ok, err)
	}
	if rolled.EffectiveRevision() != 3 {
		t.Fatalf("回滚后 active_revision 应为 3，实际 %d", rolled.EffectiveRevision())
	}
	if rolled.Version != 5 {
		t.Fatalf("回滚后乐观锁 version 应递增为 5，实际 %d", rolled.Version)
	}

	// 历史列表仍只有 v4..v1，不新建 v5
	revs, err := db.ListComposeRevisions(ctx, "ag-rb", "demo", 20)
	if err != nil {
		t.Fatal(err)
	}
	if len(revs) != 4 || revs[0].Version != 4 {
		t.Fatalf("回滚不应创建新快照: len=%d latest=%d", len(revs), revs[0].Version)
	}

	// 拿回滚前的旧乐观锁版本提交应冲突
	if _, ok, err := db.UpdateComposeProject(ctx, "ag-rb", "demo", "stale", "", "stale-hash", cur.Version, now.Add(11*time.Second)); err != nil || ok {
		t.Fatalf("旧乐观锁版本应被拒绝: ok=%v err=%v", ok, err)
	}

	// 在 v3 基础上再次编辑保存：应连续生成 v5，不覆盖 v4，也不跳号到 v6
	saved, ok, err := db.UpdateComposeProject(ctx, "ag-rb", "demo", "services:\n  web:\n    image: nginx:5\n", "VER=5\n", "hash-5", rolled.Version, now.Add(12*time.Second))
	if err != nil || !ok {
		t.Fatalf("回滚后再次保存失败: ok=%v err=%v", ok, err)
	}
	if saved.EffectiveRevision() != 5 {
		t.Fatalf("回滚后新保存快照编号应连续为 5，实际 %d", saved.EffectiveRevision())
	}
	if saved.Version != 6 {
		t.Fatalf("新保存后乐观锁 version 应为 6，实际 %d", saved.Version)
	}
	revsAfter, err := db.ListComposeRevisions(ctx, "ag-rb", "demo", 20)
	if err != nil {
		t.Fatal(err)
	}
	if len(revsAfter) != 5 || revsAfter[0].Version != 5 || revsAfter[1].Version != 4 {
		t.Fatalf("保存后历史应连续为 v5..v1: len=%d top=%d second=%d", len(revsAfter), revsAfter[0].Version, revsAfter[1].Version)
	}
}
