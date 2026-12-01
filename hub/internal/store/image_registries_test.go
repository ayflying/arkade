package store

import (
	"context"
	"errors"
	"testing"
	"time"
)

func TestImageRegistriesCRUDAndCAS(t *testing.T) {
	db := newTestDB(t)
	ctx := context.Background()
	now := time.Now().UTC().Truncate(time.Second)

	rec := ImageRegistry{
		ID:                 "reg-test-1",
		Name:               "Harbor Main",
		Kind:               "harbor",
		ServerAddress:      "harbor.example.local",
		Username:           "robot",
		PasswordCiphertext: "v1:cipher",
		RewritePrefix:      "ghcr.io/org",
		RewriteTarget:      "harbor.example.local/org",
		Enabled:            true,
		CreatedAt:          now,
		UpdatedAt:          now,
	}
	if err := db.SaveImageRegistry(ctx, rec, 0); err != nil {
		t.Fatalf("新建镜像仓库失败: %v", err)
	}

	// 同名（忽略大小写）应返回 ErrDuplicate
	dup := rec
	dup.ID = "reg-test-2"
	dup.Name = "harbor main"
	if err := db.SaveImageRegistry(ctx, dup, 0); !errors.Is(err, ErrDuplicate) {
		t.Fatalf("重复名称应返回 ErrDuplicate，实际 %v", err)
	}

	list, err := db.ListImageRegistries(ctx)
	if err != nil || len(list) != 1 || list[0].Version != 1 || list[0].ServerAddress != "harbor.example.local" {
		t.Fatalf("列表结果异常: err=%v list=%+v", err, list)
	}

	// 正确版本号更新
	rec.Name = "Harbor Updated"
	rec.UpdatedAt = now.Add(time.Minute)
	if err := db.SaveImageRegistry(ctx, rec, 1); err != nil {
		t.Fatalf("更新失败: %v", err)
	}
	got, err := db.GetImageRegistry(ctx, rec.ID)
	if err != nil || got.Version != 2 || got.Name != "Harbor Updated" {
		t.Fatalf("读取更新后记录异常: err=%v got=%+v", err, got)
	}

	// 旧版本号更新应返回 ErrConflict
	if err := db.SaveImageRegistry(ctx, rec, 1); !errors.Is(err, ErrConflict) {
		t.Fatalf("旧版本号应返回 ErrConflict，实际 %v", err)
	}

	if err := db.DeleteImageRegistry(ctx, rec.ID); err != nil {
		t.Fatalf("删除失败: %v", err)
	}
	if err := db.DeleteImageRegistry(ctx, rec.ID); !errors.Is(err, ErrNotFound) {
		t.Fatalf("重复删除应返回 ErrNotFound，实际 %v", err)
	}
}
