// Package storetest 提供基于预迁移模板库的快速测试数据库打开助手，
// 供 httpx、controller、monitor、service 等业务层单测复用，避免每个用例重复回放全套 SQL 迁移。
package storetest

import (
	"context"
	"testing"

	"arkade/hub/internal/dbmigrate"
	"arkade/hub/internal/store"
	"arkade/hub/internal/testdb"
)

// Open 克隆一个已完成全量迁移与 schema 校验的独立 PostgreSQL 测试库并注册清理钩子。
func Open(t testing.TB) (*store.DB, string) {
	t.Helper()
	fp, err := dbmigrate.Fingerprint()
	if err != nil {
		t.Fatalf("计算迁移指纹失败: %v", err)
	}
	dsn := testdb.NewFromTemplate(t, fp, func(ctx context.Context, tmplDSN string) error {
		_, merr := dbmigrate.Run(ctx, tmplDSN)
		return merr
	})
	db, err := store.OpenPreMigrated(context.Background(), dsn)
	if err != nil {
		t.Fatalf("打开测试数据库失败: %v", err)
	}
	t.Cleanup(func() { _ = db.Close() })
	return db, dsn
}
