package store

import (
	"context"
	"math"

	"arkade/protocol/envelope"
	"github.com/gogf/gf/v2/errors/gerror"
)

const (
	// HostMetricBucketSeconds 宿主机历史按整点小时聚合（3600 秒）。
	HostMetricBucketSeconds int64 = 3600
	// HostMetricRetentionDays 宿主机每小时历史保留 30 天。
	HostMetricRetentionDays = 30
)

// HostMetricBucket 是一台服务器某一个小时桶的聚合指标。
//
// 所有可选指标字段均使用指针：该小时内未采集到对应指标时返回 nil，
// 前端据此断线而非把「无采样」误绘成 0。
type HostMetricBucket struct {
	At                 int64
	SampleCount        int
	CPUPercent         *float64
	CPUMaxPercent      *float64
	MemoryPercent      *float64
	MemoryUsedBytes    *int64
	MemoryTotalBytes   *int64
	DiskPercent        *float64
	DiskUsedBytes      *int64
	DiskTotalBytes     *int64
	Load1m             *float64
	NetworkRxPerSecond *float64
	NetworkTxPerSecond *float64
	NetworkRxMax       *float64
	NetworkTxMax       *float64
	DiskReadPerSecond  *float64
	DiskWritePerSecond *float64
}

// HostMetricHourFloor 将 Unix 秒时间戳向下对齐到 UTC 整点小时。
func HostMetricHourFloor(ts int64) int64 {
	if ts <= 0 {
		return 0
	}
	return ts - (ts % HostMetricBucketSeconds)
}

func finiteNonNeg(v float64) bool {
	return !math.IsNaN(v) && !math.IsInf(v, 0) && v >= 0
}

// RecordHostMetricSample 将一次宿主机采样并入对应小时桶。
func (d *DB) RecordHostMetricSample(ctx context.Context, agentID string, at int64, m *envelope.HostMetrics) error {
	if agentID == "" || m == nil || at <= 0 {
		return nil
	}
	var (
		cpuVal, cpuMax          float64
		cpuCnt                  int
		memPct                  float64
		memUsed, memTotal       int64
		memCnt                  int
		diskPct                 float64
		diskUsed, diskTotal     int64
		diskCnt                 int
		load1                   float64
		loadCnt                 int
		netRx, netTx            float64
		netCnt                  int
		diskRead, diskWrite     float64
		diskIOCnt               int
	)

	if m.CPUPercent != nil && finiteNonNeg(*m.CPUPercent) && *m.CPUPercent <= 100 {
		cpuVal = *m.CPUPercent
		cpuMax = *m.CPUPercent
		cpuCnt = 1
	}
	if m.Memory != nil && m.Memory.TotalBytes > 0 && m.Memory.UsedBytes <= m.Memory.TotalBytes {
		memPct = float64(m.Memory.UsedBytes) * 100 / float64(m.Memory.TotalBytes)
		memUsed = int64(m.Memory.UsedBytes)
		memTotal = int64(m.Memory.TotalBytes)
		memCnt = 1
	}
	if m.Disk != nil && m.Disk.TotalBytes > 0 && m.Disk.UsedBytes <= m.Disk.TotalBytes &&
		(m.Disk.Scope == envelope.DiskScopeHostRoot || m.Disk.Scope == envelope.DiskScopeHostFilesystem) {
		diskPct = float64(m.Disk.UsedBytes) * 100 / float64(m.Disk.TotalBytes)
		diskUsed = int64(m.Disk.UsedBytes)
		diskTotal = int64(m.Disk.TotalBytes)
		diskCnt = 1
	}
	if m.LoadAvg != nil && finiteNonNeg(m.LoadAvg[0]) {
		load1 = m.LoadAvg[0]
		loadCnt = 1
	}
	if m.Network != nil {
		netRx = float64(m.Network.RxBytesPerSec)
		netTx = float64(m.Network.TxBytesPerSec)
		netCnt = 1
	}
	if m.DiskIO != nil {
		diskRead = float64(m.DiskIO.ReadBytesPerSec)
		diskWrite = float64(m.DiskIO.WriteBytesPerSec)
		diskIOCnt = 1
	}
	if cpuCnt == 0 && memCnt == 0 && diskCnt == 0 && loadCnt == 0 && netCnt == 0 && diskIOCnt == 0 {
		return nil
	}

	bucketAt := HostMetricHourFloor(at)
	_, err := d.gdb.Exec(ctx, `
INSERT INTO host_metric_samples (
    agent_id, bucket_at, sample_count,
    cpu_sum, cpu_count, cpu_max,
    mem_percent_sum, mem_used_bytes, mem_total_bytes, mem_count,
    disk_percent_sum, disk_used_bytes, disk_total_bytes, disk_count,
    load1_sum, load_count,
    net_rx_sum, net_tx_sum, net_count, net_rx_max, net_tx_max,
    disk_read_sum, disk_write_sum, disk_io_count,
    last_at
) VALUES (
    ?, ?, 1,
    ?, ?, ?,
    ?, ?, ?, ?,
    ?, ?, ?, ?,
    ?, ?,
    ?, ?, ?, ?, ?,
    ?, ?, ?,
    ?
)
ON CONFLICT (agent_id, bucket_at) DO UPDATE SET
    sample_count     = host_metric_samples.sample_count + 1,
    cpu_sum          = host_metric_samples.cpu_sum + EXCLUDED.cpu_sum,
    cpu_count        = host_metric_samples.cpu_count + EXCLUDED.cpu_count,
    cpu_max          = GREATEST(host_metric_samples.cpu_max, EXCLUDED.cpu_max),
    mem_percent_sum  = host_metric_samples.mem_percent_sum + EXCLUDED.mem_percent_sum,
    mem_used_bytes   = CASE WHEN EXCLUDED.mem_count > 0 THEN EXCLUDED.mem_used_bytes ELSE host_metric_samples.mem_used_bytes END,
    mem_total_bytes  = CASE WHEN EXCLUDED.mem_count > 0 THEN EXCLUDED.mem_total_bytes ELSE host_metric_samples.mem_total_bytes END,
    mem_count        = host_metric_samples.mem_count + EXCLUDED.mem_count,
    disk_percent_sum = host_metric_samples.disk_percent_sum + EXCLUDED.disk_percent_sum,
    disk_used_bytes  = CASE WHEN EXCLUDED.disk_count > 0 THEN EXCLUDED.disk_used_bytes ELSE host_metric_samples.disk_used_bytes END,
    disk_total_bytes = CASE WHEN EXCLUDED.disk_count > 0 THEN EXCLUDED.disk_total_bytes ELSE host_metric_samples.disk_total_bytes END,
    disk_count       = host_metric_samples.disk_count + EXCLUDED.disk_count,
    load1_sum        = host_metric_samples.load1_sum + EXCLUDED.load1_sum,
    load_count       = host_metric_samples.load_count + EXCLUDED.load_count,
    net_rx_sum       = host_metric_samples.net_rx_sum + EXCLUDED.net_rx_sum,
    net_tx_sum       = host_metric_samples.net_tx_sum + EXCLUDED.net_tx_sum,
    net_count        = host_metric_samples.net_count + EXCLUDED.net_count,
    net_rx_max       = GREATEST(host_metric_samples.net_rx_max, EXCLUDED.net_rx_max),
    net_tx_max       = GREATEST(host_metric_samples.net_tx_max, EXCLUDED.net_tx_max),
    disk_read_sum    = host_metric_samples.disk_read_sum + EXCLUDED.disk_read_sum,
    disk_write_sum   = host_metric_samples.disk_write_sum + EXCLUDED.disk_write_sum,
    disk_io_count    = host_metric_samples.disk_io_count + EXCLUDED.disk_io_count,
    last_at          = GREATEST(host_metric_samples.last_at, EXCLUDED.last_at)
`,
		agentID, bucketAt,
		cpuVal, cpuCnt, cpuMax,
		memPct, memUsed, memTotal, memCnt,
		diskPct, diskUsed, diskTotal, diskCnt,
		load1, loadCnt,
		netRx, netTx, netCnt, netRx, netTx,
		diskRead, diskWrite, diskIOCnt,
		at,
	)
	if err != nil {
		return gerror.Wrap(err, "写入宿主机每小时监控采样失败")
	}
	return nil
}

// ListHostMetricSamples 按小时桶升序查询指定服务器的历史监控数据。
func (d *DB) ListHostMetricSamples(ctx context.Context, agentID string, fromBucket, toUnix int64) ([]HostMetricBucket, error) {
	rows, err := d.gdb.GetAll(ctx, `
SELECT
    bucket_at, sample_count,
    cpu_sum, cpu_count, cpu_max,
    mem_percent_sum, mem_used_bytes, mem_total_bytes, mem_count,
    disk_percent_sum, disk_used_bytes, disk_total_bytes, disk_count,
    load1_sum, load_count,
    net_rx_sum, net_tx_sum, net_count, net_rx_max, net_tx_max,
    disk_read_sum, disk_write_sum, disk_io_count
FROM host_metric_samples
WHERE agent_id = ?
  AND bucket_at >= ?
  AND bucket_at <= ?
ORDER BY bucket_at ASC
`, agentID, fromBucket, toUnix)
	if err != nil {
		return nil, gerror.Wrap(err, "查询宿主机每小时监控历史失败")
	}

	out := make([]HostMetricBucket, 0, len(rows))
	for _, r := range rows {
		b := HostMetricBucket{
			At:          r["bucket_at"].Int64(),
			SampleCount: r["sample_count"].Int(),
		}
		if c := r["cpu_count"].Int(); c > 0 {
			avg := r["cpu_sum"].Float64() / float64(c)
			maxV := r["cpu_max"].Float64()
			b.CPUPercent = &avg
			b.CPUMaxPercent = &maxV
		}
		if c := r["mem_count"].Int(); c > 0 {
			avg := r["mem_percent_sum"].Float64() / float64(c)
			used := r["mem_used_bytes"].Int64()
			total := r["mem_total_bytes"].Int64()
			b.MemoryPercent = &avg
			b.MemoryUsedBytes = &used
			b.MemoryTotalBytes = &total
		}
		if c := r["disk_count"].Int(); c > 0 {
			avg := r["disk_percent_sum"].Float64() / float64(c)
			used := r["disk_used_bytes"].Int64()
			total := r["disk_total_bytes"].Int64()
			b.DiskPercent = &avg
			b.DiskUsedBytes = &used
			b.DiskTotalBytes = &total
		}
		if c := r["load_count"].Int(); c > 0 {
			avg := r["load1_sum"].Float64() / float64(c)
			b.Load1m = &avg
		}
		if c := r["net_count"].Int(); c > 0 {
			rx := r["net_rx_sum"].Float64() / float64(c)
			tx := r["net_tx_sum"].Float64() / float64(c)
			rxMax := r["net_rx_max"].Float64()
			txMax := r["net_tx_max"].Float64()
			b.NetworkRxPerSecond = &rx
			b.NetworkTxPerSecond = &tx
			b.NetworkRxMax = &rxMax
			b.NetworkTxMax = &txMax
		}
		if c := r["disk_io_count"].Int(); c > 0 {
			rd := r["disk_read_sum"].Float64() / float64(c)
			wr := r["disk_write_sum"].Float64() / float64(c)
			b.DiskReadPerSecond = &rd
			b.DiskWritePerSecond = &wr
		}
		out = append(out, b)
	}
	return out, nil
}

// PruneHostMetricSamples 清理早于 beforeUnix 的宿主机小时桶数据。
func (d *DB) PruneHostMetricSamples(ctx context.Context, beforeUnix int64) error {
	_, err := d.gdb.Exec(ctx, `DELETE FROM host_metric_samples WHERE bucket_at < ?`, beforeUnix)
	if err != nil {
		return gerror.Wrap(err, "清理宿主机历史监控采样失败")
	}
	return nil
}
