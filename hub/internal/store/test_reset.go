package store

import (
	"context"
	"strings"

	"arkade/hub/internal/dbmigrate"
	"github.com/gogf/gf/v2/errors/gerror"
)

// ResetForTest 清空全部业务表并恢复迁移脚本自带的初始种子行（system_settings、monitor_config），
// 供进程内测试库池复用，避免每个用例重复建库与预热 25 张表元数据。
func (d *DB) ResetForTest(ctx context.Context) error {
	rows, err := d.gdb.GetAll(ctx, `
SELECT tablename FROM pg_tables
WHERE schemaname = 'public'
  AND tablename NOT IN (?, ?)
ORDER BY tablename`, dbmigrate.MigrationsTable, dbmigrate.ChecksumsTable)
	if err != nil {
		return gerror.Wrap(err, "读取测试业务表清单失败")
	}
	if len(rows) > 0 {
		quoted := make([]string, 0, len(rows))
		for _, r := range rows {
			name := strings.ReplaceAll(r["tablename"].String(), `"`, `""`)
			quoted = append(quoted, `"`+name+`"`)
		}
		if _, err = d.gdb.Exec(ctx, "TRUNCATE TABLE "+strings.Join(quoted, ", ")+" RESTART IDENTITY CASCADE"); err != nil {
			return gerror.Wrap(err, "清空测试业务表失败")
		}
	}
	// 恢复与最新迁移（000001+000002+000003+000008+000009+000015）完全一致的默认种子行。
	if _, err = d.gdb.Exec(ctx, `
INSERT INTO system_settings
    (id, site_name, login_notice, registration_enabled, registration_group_id,
     session_ttl_seconds, login_max_attempts, login_window_seconds, audit_retention_days, auto_adopt_enabled, version)
VALUES (1, 'Arkade', '', 0, NULL, 2592000, 5, 900, 30, 1, 2)`); err != nil {
		return gerror.Wrap(err, "恢复 system_settings 初始行失败")
	}
	if _, err = d.gdb.Exec(ctx, `INSERT INTO monitor_config (id) VALUES (1)`); err != nil {
		return gerror.Wrap(err, "恢复 monitor_config 初始行失败")
	}
	if _, err = d.gdb.Exec(ctx, `INSERT INTO telemetry_config (id) VALUES (1)`); err != nil {
		return gerror.Wrap(err, "恢复 telemetry_config 初始行失败")
	}
	return nil
}
