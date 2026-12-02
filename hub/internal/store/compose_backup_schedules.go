package store

import (
	"context"

	"github.com/gogf/gf/v2/database/gdb"
	"github.com/gogf/gf/v2/errors/gerror"
)

// ComposeBackupSchedule 表示某台服务器上某个已纳管编排的定时备份策略。
type ComposeBackupSchedule struct {
	AgentID        string
	StackName      string
	Enabled        bool
	CronExpr       string
	IncludeVolumes bool
	LastRunAt      int64
	LastStatus     string
	LastError      string
	NextRunAt      int64
	UpdatedAt      int64
}

func recordToBackupSchedule(r gdb.Record) ComposeBackupSchedule {
	return ComposeBackupSchedule{
		AgentID:        r["agent_id"].String(),
		StackName:      r["stack_name"].String(),
		Enabled:        r["enabled"].Int() == 1,
		CronExpr:       r["cron_expr"].String(),
		IncludeVolumes: r["include_volumes"].Int() == 1,
		LastRunAt:      r["last_run_at"].Int64(),
		LastStatus:     r["last_status"].String(),
		LastError:      r["last_error"].String(),
		NextRunAt:      r["next_run_at"].Int64(),
		UpdatedAt:      r["updated_at"].Int64(),
	}
}

// GetComposeBackupSchedule 读取指定编排的定时备份策略；未配置时返回 ErrNotFound。
func (d *DB) GetComposeBackupSchedule(ctx context.Context, agentID, stackName string) (ComposeBackupSchedule, error) {
	const q = `
SELECT agent_id, stack_name, enabled, cron_expr, include_volumes,
       last_run_at, last_status, last_error, next_run_at, updated_at
FROM compose_backup_schedules
WHERE agent_id = ? AND stack_name = ?
LIMIT 1`
	r, err := d.gdb.GetOne(ctx, q, agentID, stackName)
	if err != nil {
		return ComposeBackupSchedule{}, gerror.Wrap(err, "查询编排定时备份策略失败")
	}
	if r.IsEmpty() {
		return ComposeBackupSchedule{}, ErrNotFound
	}
	return recordToBackupSchedule(r), nil
}

// UpsertComposeBackupSchedule 新增或更新指定编排的定时备份策略（保留历史最近一次执行状态）。
func (d *DB) UpsertComposeBackupSchedule(ctx context.Context, rec ComposeBackupSchedule) error {
	enabled := 0
	if rec.Enabled {
		enabled = 1
	}
	includeVols := 0
	if rec.IncludeVolumes {
		includeVols = 1
	}
	const q = `
INSERT INTO compose_backup_schedules
    (agent_id, stack_name, enabled, cron_expr, include_volumes, next_run_at, updated_at)
VALUES (?, ?, ?, ?, ?, ?, ?)
ON CONFLICT (agent_id, stack_name) DO UPDATE SET
    enabled = EXCLUDED.enabled,
    cron_expr = EXCLUDED.cron_expr,
    include_volumes = EXCLUDED.include_volumes,
    next_run_at = EXCLUDED.next_run_at,
    updated_at = EXCLUDED.updated_at`
	_, err := d.gdb.Exec(ctx, q, rec.AgentID, rec.StackName, enabled, rec.CronExpr, includeVols, rec.NextRunAt, rec.UpdatedAt)
	if err != nil {
		return gerror.Wrap(err, "保存编排定时备份策略失败")
	}
	return nil
}

// DeleteComposeBackupSchedule 删除指定编排的定时备份策略。
func (d *DB) DeleteComposeBackupSchedule(ctx context.Context, agentID, stackName string) error {
	_, err := d.gdb.Exec(ctx,
		`DELETE FROM compose_backup_schedules WHERE agent_id = ? AND stack_name = ?`,
		agentID, stackName,
	)
	if err != nil {
		return gerror.Wrap(err, "删除编排定时备份策略失败")
	}
	return nil
}

// ListDueComposeBackupSchedules 列出所有已启用且已到触发时间的编排定时备份策略。
func (d *DB) ListDueComposeBackupSchedules(ctx context.Context, nowUnix int64) ([]ComposeBackupSchedule, error) {
	const q = `
SELECT agent_id, stack_name, enabled, cron_expr, include_volumes,
       last_run_at, last_status, last_error, next_run_at, updated_at
FROM compose_backup_schedules
WHERE enabled = 1 AND next_run_at > 0 AND next_run_at <= ?
ORDER BY next_run_at ASC
LIMIT 100`
	rows, err := d.gdb.GetAll(ctx, q, nowUnix)
	if err != nil {
		return nil, gerror.Wrap(err, "查询到期编排定时备份失败")
	}
	out := make([]ComposeBackupSchedule, 0, len(rows))
	for _, r := range rows {
		out = append(out, recordToBackupSchedule(r))
	}
	return out, nil
}

// AdvanceComposeBackupScheduleNext 提前推进下次触发时间，避免长耗时备份被下一次轮询重复触发。
func (d *DB) AdvanceComposeBackupScheduleNext(ctx context.Context, agentID, stackName string, nextRunAt int64) error {
	_, err := d.gdb.Exec(ctx,
		`UPDATE compose_backup_schedules SET next_run_at = ? WHERE agent_id = ? AND stack_name = ?`,
		nextRunAt, agentID, stackName,
	)
	return err
}

// RecordComposeBackupScheduleRun 回写一次定时备份的执行结果与下次触发时间。
func (d *DB) RecordComposeBackupScheduleRun(ctx context.Context, agentID, stackName string, runAt, nextRunAt int64, status, errMsg string) error {
	if len(errMsg) > 512 {
		errMsg = errMsg[:512]
	}
	_, err := d.gdb.Exec(ctx, `
UPDATE compose_backup_schedules
SET last_run_at = ?,
    next_run_at = ?,
    last_status = ?,
    last_error = ?
WHERE agent_id = ? AND stack_name = ?`,
		runAt, nextRunAt, status, errMsg, agentID, stackName,
	)
	return err
}
