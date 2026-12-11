package agents

import (
	"context"
	"strconv"
	"strings"
	"time"

	api "arkade/hub/api/agents/v1"
	"arkade/hub/internal/store"
	"arkade/hub/internal/user"
	"github.com/gogf/gf/v2/net/ghttp"
)

const (
	defaultHostHistorySpan int64 = 24 * 3600
	maxHostHistorySpan     int64 = int64(store.HostMetricRetentionDays) * 24 * 3600
)

// parseHostHistoryWindow 解析并夹紧查询窗口：默认最近 24 小时，最长不超过 30 天，
// 且起始时间不会早于 30 天保留窗口。
func parseHostHistoryWindow(rawFrom, rawTo string, now int64) (from, to int64, err error) {
	to = now
	if s := strings.TrimSpace(rawTo); s != "" {
		parsed, perr := strconv.ParseInt(s, 10, 64)
		if perr != nil || parsed <= 0 {
			return 0, 0, badRequest("结束时间参数 to 不合法")
		}
		if parsed < to {
			to = parsed
		}
	}

	earliest := now - maxHostHistorySpan
	if to <= earliest {
		return 0, 0, badRequest("查询时间已超出最多 30 天的历史保留范围")
	}

	if s := strings.TrimSpace(rawFrom); s != "" {
		parsed, perr := strconv.ParseInt(s, 10, 64)
		if perr != nil || parsed <= 0 {
			return 0, 0, badRequest("开始时间参数 from 不合法")
		}
		from = parsed
	} else {
		from = to - defaultHostHistorySpan
	}

	if from < earliest {
		from = earliest
	}
	if to-from > maxHostHistorySpan {
		from = to - maxHostHistorySpan
	}
	if from >= to {
		return 0, 0, badRequest("开始时间必须早于结束时间")
	}
	return from, to, nil
}

// HostMetricsHistory 查询指定服务器的每小时宿主机资源历史（默认 24 小时，最多 30 天）。
func (c *Controller) HostMetricsHistory(ctx context.Context, r *api.HostMetricsHistoryReq) (*api.HostMetricsHistoryRes, error) {
	if err := c.access().Require(ctx, r.AgentID, user.PermView); err != nil {
		return nil, err
	}
	now := time.Now().Unix()
	from, to, err := parseHostHistoryWindow(r.From, r.To, now)
	if err != nil {
		return nil, err
	}
	fromBucket := store.HostMetricHourFloor(from)
	buckets, err := c.d.DB.ListHostMetricSamples(ctx, r.AgentID, fromBucket, to)
	if err != nil {
		return nil, internal("查询宿主机资源历史失败", err)
	}

	points := make([]api.HostMetricPointView, 0, len(buckets))
	for _, b := range buckets {
		points = append(points, api.HostMetricPointView{
			At:                 b.At,
			SampleCount:        b.SampleCount,
			CPUPercent:         b.CPUPercent,
			CPUMaxPercent:      b.CPUMaxPercent,
			MemoryPercent:      b.MemoryPercent,
			MemoryUsedBytes:    b.MemoryUsedBytes,
			MemoryTotalBytes:   b.MemoryTotalBytes,
			DiskPercent:        b.DiskPercent,
			DiskUsedBytes:      b.DiskUsedBytes,
			DiskTotalBytes:     b.DiskTotalBytes,
			Load1m:             b.Load1m,
			NetworkRxPerSecond: b.NetworkRxPerSecond,
			NetworkTxPerSecond: b.NetworkTxPerSecond,
			NetworkRxMax:       b.NetworkRxMax,
			NetworkTxMax:       b.NetworkTxMax,
			DiskReadPerSecond:  b.DiskReadPerSecond,
			DiskWritePerSecond: b.DiskWritePerSecond,
		})
	}
	if req := ghttp.RequestFromCtx(ctx); req != nil && req.Response != nil {
		req.Response.Header().Set("Cache-Control", "no-store")
	}
	return &api.HostMetricsHistoryRes{
		AgentID:       r.AgentID,
		From:          from,
		To:            to,
		BucketSeconds: store.HostMetricBucketSeconds,
		RetentionDays: store.HostMetricRetentionDays,
		Points:        points,
	}, nil
}
