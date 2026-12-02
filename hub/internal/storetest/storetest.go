// Package storetest 提供基于预迁移模板库与单库 TRUNCATE 复用的快速测试数据库打开助手，
// 供 httpx、controller、monitor、service 等业务层单测复用。
package storetest

import (
	"context"
	"sync"
	"testing"
	"time"

	"arkade/hub/internal/dbmigrate"
	"arkade/hub/internal/store"
	"arkade/hub/internal/testdb"
)

type pooledDB struct {
	db  *store.DB
	dsn string
}

var (
	poolMu sync.Mutex
	idle   []*pooledDB
)

// Open 借出一个已完成全量迁移、元数据和种子行初始化的干净 PostgreSQL 测试库。
// 测试结束时自动归还到进程内连接池，下一条用例通过 TRUNCATE 毫秒级复原初始态。
func Open(t testing.TB) (*store.DB, string) {
	t.Helper()
	var item *pooledDB
	poolMu.Lock()
	if n := len(idle); n > 0 {
		item = idle[n-1]
		idle = idle[:n-1]
	}
	poolMu.Unlock()

	if item != nil {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		err := item.db.ResetForTest(ctx)
		cancel()
		if err != nil {
			// 若前一条测试手动关闭了连接或连接已坏，则丢弃并新建。
			_ = item.db.Close()
			item = nil
		}
	}

	if item == nil {
		fp, err := dbmigrate.Fingerprint()
		if err != nil {
			t.Fatalf("计算迁移指纹失败: %v", err)
		}
		dsn := testdb.NewPersistentFromTemplate(t, fp, func(ctx context.Context, tmplDSN string) error {
			_, merr := dbmigrate.Run(ctx, tmplDSN)
			return merr
		})
		db, err := store.OpenPreMigrated(context.Background(), dsn)
		if err != nil {
			t.Fatalf("打开测试数据库失败: %v", err)
		}
		item = &pooledDB{db: db, dsn: dsn}
	}

	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		ok := item.db.Ping(ctx) == nil
		cancel()
		if !ok {
			_ = item.db.Close()
			return
		}
		poolMu.Lock()
		idle = append(idle, item)
		poolMu.Unlock()
	})
	return item.db, item.dsn
}
