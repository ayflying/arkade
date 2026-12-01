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
