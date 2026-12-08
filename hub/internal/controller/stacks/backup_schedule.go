package stacks

import (
	"context"
	"errors"
	"strings"
	"time"

	api "arkade/hub/api/stacks/v1"
	"arkade/hub/internal/controller"
	"arkade/hub/internal/httpwire"
	"arkade/hub/internal/service/backupsched"
	"arkade/hub/internal/store"
	"arkade/hub/internal/user"
)

// GetBackupSchedule 查询指定编排的定时备份策略（未配置时返回 configured=false，不报错）。
func (c *Controller) GetBackupSchedule(ctx context.Context, r *api.BackupScheduleGetReq) (*api.BackupScheduleRes, error) {
	if err := c.check(ctx, r.AgentID, r.Name, user.PermView); err != nil {
		return nil, err
	}
	tzLabel, tzOffset := backupsched.FormatTimezone(time.Now())
	rec, err := c.d.DB.GetComposeBackupSchedule(ctx, r.AgentID, r.Name)
	if errors.Is(err, store.ErrNotFound) {
		return &api.BackupScheduleRes{
			Configured:          false,
			CronExpr:            "0 3 * * *",
			ServerTimezone:      tzLabel,
			ServerOffsetSeconds: tzOffset,
		}, nil
	}
	if err != nil {
		return nil, controller.ErrInternal
	}
	return backupScheduleView(rec, tzLabel, tzOffset), nil
}

// PreviewBackupSchedule 按 Hub 服务器本地时区校验 Cron 表达式并计算接下来几次执行时间。
// 与保存接口、后台调度器共用同一套 ParseCron + time.Now() 逻辑，保证「预览时间 == 实际执行时间」。
func (c *Controller) PreviewBackupSchedule(ctx context.Context, r *api.BackupSchedulePreviewReq) (*api.BackupSchedulePreviewRes, error) {
	if err := c.check(ctx, r.AgentID, r.Name, user.PermView); err != nil {
		return nil, err
	}
	return buildBackupSchedulePreview(r.CronExpr, r.Count, time.Now()), nil
}

func buildBackupSchedulePreview(rawExpr string, count int, now time.Time) *api.BackupSchedulePreviewRes {
	tzLabel, tzOffset := backupsched.FormatTimezone(now)
	expr := strings.TrimSpace(rawExpr)
	if count <= 0 {
		count = 5
	}
	if count > 10 {
		count = 10
	}
	spec, err := backupsched.ParseCron(expr)
	if err != nil {
		return &api.BackupSchedulePreviewRes{
			Valid:               false,
			Error:               err.Error(),
			CronExpr:            expr,
			ServerTimezone:      tzLabel,
			ServerOffsetSeconds: tzOffset,
			UpcomingRuns:        []int64{},
		}
	}
	times := spec.NextN(now, count)
	if len(times) == 0 {
		return &api.BackupSchedulePreviewRes{
			Valid:               false,
			Error:               "该计划在未来 4 年内无可执行时间点",
			CronExpr:            expr,
			ServerTimezone:      tzLabel,
			ServerOffsetSeconds: tzOffset,
			UpcomingRuns:        []int64{},
		}
	}
	upcoming := make([]int64, 0, len(times))
	for _, ts := range times {
		upcoming = append(upcoming, ts.Unix())
	}
	return &api.BackupSchedulePreviewRes{
		Valid:               true,
		CronExpr:            expr,
		ServerTimezone:      tzLabel,
		ServerOffsetSeconds: tzOffset,
		UpcomingRuns:        upcoming,
	}
}

// SaveBackupSchedule 新增或更新指定编排的定时备份策略。
func (c *Controller) SaveBackupSchedule(ctx context.Context, r *api.BackupSchedulePutReq) (*api.BackupScheduleRes, error) {
	if err := c.check(ctx, r.AgentID, r.Name, user.PermManage); err != nil {
		return nil, err
	}
	var in api.BackupScheduleInput
	if err := httpwire.DecodeJSON(httpwire.RestoreRawBody(ctx), &in); err != nil {
		return nil, controller.Failure("bad_request", "请求体格式不正确")
	}
	expr := strings.TrimSpace(in.CronExpr)
	spec, err := backupsched.ParseCron(expr)
	if err != nil {
		return nil, controller.Failure("bad_request", err.Error())
	}
	// 使用 Hub 服务器本地时区，与 backupsched.Scheduler 保持一致，避免 UTC 与本地时间偏差。
	now := time.Now()
	tzLabel, tzOffset := backupsched.FormatTimezone(now)
	var nextRun int64
	if in.Enabled {
		next := spec.Next(now)
		if next.IsZero() {
			return nil, controller.Failure("bad_request", "该 Cron 表达式在未来 4 年内无可执行时间点")
		}
		nextRun = next.Unix()
	}
	rec := store.ComposeBackupSchedule{
		AgentID:        r.AgentID,
		StackName:      r.Name,
		Enabled:        in.Enabled,
		CronExpr:       expr,
		IncludeVolumes: in.IncludeVolumes,
		NextRunAt:      nextRun,
		UpdatedAt:      now.Unix(),
	}
	if err := c.d.DB.UpsertComposeBackupSchedule(ctx, rec); err != nil {
		return nil, controller.ErrInternal
	}
	saved, err := c.d.DB.GetComposeBackupSchedule(ctx, r.AgentID, r.Name)
	if err != nil {
		return backupScheduleView(rec, tzLabel, tzOffset), nil
	}
	return backupScheduleView(saved, tzLabel, tzOffset), nil
}

// DeleteBackupSchedule 删除指定编排的定时备份策略。
func (c *Controller) DeleteBackupSchedule(ctx context.Context, r *api.BackupScheduleDeleteReq) (*api.BackupScheduleDeleteRes, error) {
	if err := c.check(ctx, r.AgentID, r.Name, user.PermManage); err != nil {
		return nil, err
	}
	if err := c.d.DB.DeleteComposeBackupSchedule(ctx, r.AgentID, r.Name); err != nil {
		return nil, controller.ErrInternal
	}
	return &api.BackupScheduleDeleteRes{Deleted: true}, nil
}

func backupScheduleView(rec store.ComposeBackupSchedule, tzLabel string, tzOffset int) *api.BackupScheduleRes {
	return &api.BackupScheduleRes{
		Configured:          true,
		Enabled:             rec.Enabled,
		CronExpr:            rec.CronExpr,
		IncludeVolumes:      rec.IncludeVolumes,
		LastRunAt:           rec.LastRunAt,
		LastStatus:          rec.LastStatus,
		LastError:           rec.LastError,
		NextRunAt:           rec.NextRunAt,
		UpdatedAt:           rec.UpdatedAt,
		ServerTimezone:      tzLabel,
		ServerOffsetSeconds: tzOffset,
	}
}
