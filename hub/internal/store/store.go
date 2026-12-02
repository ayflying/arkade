// Package store is the Hub PostgreSQL data access layer.
package store

import (
	"context"
	"database/sql"

	"github.com/gogf/gf/v2/database/gdb"
	"github.com/gogf/gf/v2/errors/gerror"

	"arkade/hub/internal/dbdiag"
	"arkade/hub/internal/dbmigrate"
)

// Open opens a PostgreSQL DSN, migrates and warms ORM metadata. No file paths.
func Open(ctx context.Context, dsn string) (*DB, error) {
	inst, err := openGDB(dsn)
	if err != nil {
		return nil, err
	}
	raw, err := masterOf(inst)
	if err != nil {
		return nil, err
	}
	if err = raw.PingContext(ctx); err != nil {
		closeGDB(inst)
		// 原始错误只说明"连不上"，这里补一次带分类的探测，把网络/认证/权限原因说清楚。
		if probeErr := dbdiag.Probe(ctx, dsn); probeErr != nil {
			return nil, gerror.Wrap(probeErr, "连接 PostgreSQL 失败")
		}
		return nil, gerror.Wrap(err, "连接 PostgreSQL 失败")
	}
	if _, err = dbmigrate.Run(ctx, dsn); err != nil {
		closeGDB(inst)
		return nil, err
	}
	db := &DB{gdb: inst}
	if err = warmTableMetadata(ctx, db); err != nil {
		closeGDB(inst)
		return nil, err
	}
	// 打开库即把保留期收敛到当前策略（审计最多 30 天）。
	// 放在这里而不是迁移脚本里：见 audit_retention_floor.go 的说明。
	if err = db.clampAuditRetention(ctx); err != nil {
		closeGDB(inst)
		return nil, err
	}
	return db, nil
}

// OpenPreMigrated 打开已由同版本迁移模板克隆出的 PostgreSQL 库，仅校验版本表已达最新版本，
// 若未达标则自动退回完整 Open 流程；专用于加速非迁移类单元测试，不绕过任何业务约束。
func OpenPreMigrated(ctx context.Context, dsn string) (*DB, error) {
	latest, err := dbmigrate.LatestVersion()
	if err != nil {
		return nil, err
	}
	inst, err := openGDB(dsn)
	if err != nil {
		return nil, err
	}
	raw, err := masterOf(inst)
	if err != nil {
		closeGDB(inst)
		return nil, err
	}
	var ver int
	var dirty bool
	qErr := raw.QueryRowContext(ctx, "SELECT version, dirty FROM public."+dbmigrate.MigrationsTable+" LIMIT 1").Scan(&ver, &dirty)
	if qErr != nil || dirty || ver != latest {
		closeGDB(inst)
		return Open(ctx, dsn)
	}
	db := &DB{gdb: inst}
	if err = warmTableMetadata(ctx, db); err != nil {
		closeGDB(inst)
		return nil, err
	}
	if err = db.clampAuditRetention(ctx); err != nil {
		closeGDB(inst)
		return nil, err
	}
	return db, nil
}

// DB owns the ORM pool and background lifecycle.
type DB struct {
	gdb       gdb.DB
	lifecycle lifecycleGate
}

// Close waits for background work before releasing the pool. Idempotent.
func (d *DB) Close() error {
	if d.gdb == nil {
		return nil
	}
	d.lifecycle.shutdown()
	return d.gdb.Close(context.Background())
}
func (d *DB) goBackground(ctx context.Context, fn func(context.Context)) bool {
	return d.lifecycle.spawn(ctx, fn)
}
func (d *DB) Ping(ctx context.Context) error {
	raw, err := d.gdb.Master()
	if err != nil {
		return err
	}
	return raw.PingContext(ctx)
}

// TxModel 在多连接、多个 Open 实例乃至多个 Hub 进程之间保护多行不变量。
// 最后管理员/最后登录方式、规范化同名服务器、编排幂等键与容量等均含先查后写，
// 因此采用数据库级 advisory 事务锁，而不是只在单进程有效的 Go mutex。
// 锁随事务提交/回滚（含 panic）自动释放，回调必须使用 tx.Model 保持事务边界。
// 显式 READ COMMITTED 保证等待锁之后各查询获得新快照，不能改成可重复读旧快照。
// 锁键有意与迁移器相同：启动迁移与业务事务互斥，避免迁移时读取半成品结构。
func (d *DB) TxModel(ctx context.Context, fn func(context.Context, gdb.TX) error) error {
	opts := gdb.DefaultTxOptions()
	opts.Isolation = sql.LevelReadCommitted
	return d.gdb.TransactionWithOptions(ctx, opts, func(ctx context.Context, tx gdb.TX) error {
		if _, err := tx.ExecContext(ctx, "SELECT pg_advisory_xact_lock(1095912257, 1)"); err != nil {
			return gerror.Wrap(err, "获取仓储事务锁失败")
		}
		return fn(ctx, tx)
	})
}
