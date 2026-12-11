package store

import (
	"context"
	"math"
	"strings"

	"arkade/protocol/envelope"
	"github.com/gogf/gf/v2/database/gdb"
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

const hostMetricSampleColumns = `
    bucket_at, sample_count,
    cpu_sum, cpu_count, cpu_max,
    mem_percent_sum, mem_used_bytes, mem_total_bytes, mem_count,
    disk_percent_sum, disk_used_bytes, disk_total_bytes, disk_count,
    load1_sum, load_count,
    net_rx_sum, net_tx_sum, net_count, net_rx_max, net_tx_max,
    disk_read_sum, disk_write_sum, disk_io_count`

type rawHostMetricRow struct {
	bucketAt       int64
	sampleCount    int
	cpuSum         float64
	cpuCount       int
	cpuMax         float64
	memPercentSum  float64
	memUsedBytes   int64
	memTotalBytes  int64
	memCount       int
	diskPercentSum float64
	diskUsedBytes  int64
	diskTotalBytes int64
	diskCount      int
	load1Sum       float64
	loadCount      int
	netRxSum       float64
	netTxSum       float64
	netCount       int
	netRxMax       float64
	netTxMax       float64
	diskReadSum    float64
	diskWriteSum   float64
	diskIOCount    int
}

func scanHostMetricRawRows(rows gdb.Result) []rawHostMetricRow {
	out := make([]rawHostMetricRow, 0, len(rows))
	for _, r := range rows {
		out = append(out, rawHostMetricRow{
			bucketAt:       r["bucket_at"].Int64(),
			sampleCount:    r["sample_count"].Int(),
			cpuSum:         r["cpu_sum"].Float64(),
			cpuCount:       r["cpu_count"].Int(),
			cpuMax:         r["cpu_max"].Float64(),
			memPercentSum:  r["mem_percent_sum"].Float64(),
			memUsedBytes:   r["mem_used_bytes"].Int64(),
			memTotalBytes:  r["mem_total_bytes"].Int64(),
			memCount:       r["mem_count"].Int(),
			diskPercentSum: r["disk_percent_sum"].Float64(),
			diskUsedBytes:  r["disk_used_bytes"].Int64(),
			diskTotalBytes: r["disk_total_bytes"].Int64(),
			diskCount:      r["disk_count"].Int(),
			load1Sum:       r["load1_sum"].Float64(),
			loadCount:      r["load_count"].Int(),
			netRxSum:       r["net_rx_sum"].Float64(),
			netTxSum:       r["net_tx_sum"].Float64(),
			netCount:       r["net_count"].Int(),
			netRxMax:       r["net_rx_max"].Float64(),
			netTxMax:       r["net_tx_max"].Float64(),
			diskReadSum:    r["disk_read_sum"].Float64(),
			diskWriteSum:   r["disk_write_sum"].Float64(),
			diskIOCount:    r["disk_io_count"].Int(),
		})
	}
	return out
}

// aggregateHostMetricRows 按 bucket_at 升序将一台或多台服务器的小时桶记录汇总为统一曲线点。
//
// 汇总语义：
// - 流量/读写类（网络收发、磁盘读写）：按各节点小时均值求和，反映所选范围的总吞吐；网络峰值同样求和保证峰值不小于均值；
// - 使用率类（CPU/内存/磁盘）：CPU 取采样加权均值与全局峰值，内存与磁盘优先按各节点容量加权平均（单节点时与原值完全一致）；
// - 缺失指标保持 nil，不在某小时无采样时补 0。
func aggregateHostMetricRows(rows []rawHostMetricRow) []HostMetricBucket {
	if len(rows) == 0 {
		return []HostMetricBucket{}
	}
	out := make([]HostMetricBucket, 0, len(rows))
	for i := 0; i < len(rows); {
		bucketAt := rows[i].bucketAt
		j := i + 1
		for j < len(rows) && rows[j].bucketAt == bucketAt {
			j++
		}
		out = append(out, mergeHourBucketGroup(bucketAt, rows[i:j]))
		i = j
	}
	return out
}

func mergeHourBucketGroup(bucketAt int64, group []rawHostMetricRow) HostMetricBucket {
	b := HostMetricBucket{At: bucketAt}

	var (
		cpuSum         float64
		cpuCount       int
		cpuMax         float64
		hasCPU         bool
		memPctSum      float64
		memCount       int
		memUsedSum     int64
		memTotalSum    int64
		memWeightedPct float64
		memWeightTotal int64
		diskPctSum     float64
		diskCount      int
		diskUsedSum    int64
		diskTotalSum   int64
		diskWeighted   float64
		diskWeightTot  int64
		load1Sum       float64
		loadCount      int
		netRxAvgSum    float64
		netTxAvgSum    float64
		netRxMaxSum    float64
		netTxMaxSum    float64
		hasNet         bool
		diskReadSum    float64
		diskWriteSum   float64
		hasDiskIO      bool
	)

	for _, r := range group {
		b.SampleCount += r.sampleCount
		if r.cpuCount > 0 {
			cpuSum += r.cpuSum
			cpuCount += r.cpuCount
			if !hasCPU || r.cpuMax > cpuMax {
				cpuMax = r.cpuMax
				hasCPU = true
			}
		}
		if r.memCount > 0 {
			memPctSum += r.memPercentSum
			memCount += r.memCount
			memUsedSum += r.memUsedBytes
			memTotalSum += r.memTotalBytes
			if r.memTotalBytes > 0 {
				nodeAvg := r.memPercentSum / float64(r.memCount)
				memWeightedPct += nodeAvg * float64(r.memTotalBytes)
				memWeightTotal += r.memTotalBytes
			}
		}
		if r.diskCount > 0 {
			diskPctSum += r.diskPercentSum
			diskCount += r.diskCount
			diskUsedSum += r.diskUsedBytes
			diskTotalSum += r.diskTotalBytes
			if r.diskTotalBytes > 0 {
				nodeAvg := r.diskPercentSum / float64(r.diskCount)
				diskWeighted += nodeAvg * float64(r.diskTotalBytes)
				diskWeightTot += r.diskTotalBytes
			}
		}
		if r.loadCount > 0 {
			load1Sum += r.load1Sum
			loadCount += r.loadCount
		}
		if r.netCount > 0 {
			netRxAvgSum += r.netRxSum / float64(r.netCount)
			netTxAvgSum += r.netTxSum / float64(r.netCount)
			netRxMaxSum += r.netRxMax
			netTxMaxSum += r.netTxMax
			hasNet = true
		}
		if r.diskIOCount > 0 {
			diskReadSum += r.diskReadSum / float64(r.diskIOCount)
			diskWriteSum += r.diskWriteSum / float64(r.diskIOCount)
			hasDiskIO = true
		}
	}

	if cpuCount > 0 {
		avg := cpuSum / float64(cpuCount)
		maxV := cpuMax
		b.CPUPercent = &avg
		b.CPUMaxPercent = &maxV
	}
	if memCount > 0 {
		var avg float64
		if memWeightTotal > 0 {
			avg = memWeightedPct / float64(memWeightTotal)
		} else {
			avg = memPctSum / float64(memCount)
		}
		used := memUsedSum
		total := memTotalSum
		b.MemoryPercent = &avg
		b.MemoryUsedBytes = &used
		b.MemoryTotalBytes = &total
	}
	if diskCount > 0 {
		var avg float64
		if diskWeightTot > 0 {
			avg = diskWeighted / float64(diskWeightTot)
		} else {
			avg = diskPctSum / float64(diskCount)
		}
		used := diskUsedSum
		total := diskTotalSum
		b.DiskPercent = &avg
		b.DiskUsedBytes = &used
		b.DiskTotalBytes = &total
	}
	if loadCount > 0 {
		avg := load1Sum / float64(loadCount)
		b.Load1m = &avg
	}
	if hasNet {
		rx := netRxAvgSum
		tx := netTxAvgSum
		rxMax := netRxMaxSum
		txMax := netTxMaxSum
		b.NetworkRxPerSecond = &rx
		b.NetworkTxPerSecond = &tx
		b.NetworkRxMax = &rxMax
		b.NetworkTxMax = &txMax
	}
	if hasDiskIO {
		rd := diskReadSum
		wr := diskWriteSum
		b.DiskReadPerSecond = &rd
		b.DiskWritePerSecond = &wr
	}
	return b
}

// ListHostMetricSamples 按小时桶升序查询指定服务器的历史监控数据。
func (d *DB) ListHostMetricSamples(ctx context.Context, agentID string, fromBucket, toUnix int64) ([]HostMetricBucket, error) {
	rows, err := d.gdb.GetAll(ctx, `
SELECT`+hostMetricSampleColumns+`
FROM host_metric_samples
WHERE agent_id = ?
  AND bucket_at >= ?
  AND bucket_at <= ?
ORDER BY bucket_at ASC
`, agentID, fromBucket, toUnix)
	if err != nil {
		return nil, gerror.Wrap(err, "查询宿主机每小时监控历史失败")
	}
	return aggregateHostMetricRows(scanHostMetricRawRows(rows)), nil
}

// ListHostMetricSamplesByAgents 按小时桶升序查询并聚合多台服务器的历史监控数据。
// 当仅传入 1 台服务器时直接走单机索引查询，避免无谓的 IN 拼接。
func (d *DB) ListHostMetricSamplesByAgents(ctx context.Context, agentIDs []string, fromBucket, toUnix int64) ([]HostMetricBucket, error) {
	unique := make([]string, 0, len(agentIDs))
	seen := make(map[string]struct{}, len(agentIDs))
	for _, id := range agentIDs {
		id = strings.TrimSpace(id)
		if id == "" {
			continue
		}
		if _, ok := seen[id]; ok {
			continue
		}
		seen[id] = struct{}{}
		unique = append(unique, id)
	}
	if len(unique) == 0 {
		return []HostMetricBucket{}, nil
	}
	if len(unique) == 1 {
		return d.ListHostMetricSamples(ctx, unique[0], fromBucket, toUnix)
	}

	placeholders := strings.TrimRight(strings.Repeat("?,", len(unique)), ",")
	args := make([]any, 0, len(unique)+2)
	for _, id := range unique {
		args = append(args, id)
	}
	args = append(args, fromBucket, toUnix)

	rows, err := d.gdb.GetAll(ctx, `
SELECT`+hostMetricSampleColumns+`
FROM host_metric_samples
WHERE agent_id IN (`+placeholders+`)
  AND bucket_at >= ?
  AND bucket_at <= ?
ORDER BY bucket_at ASC, agent_id ASC
`, args...)
	if err != nil {
		return nil, gerror.Wrap(err, "查询全部宿主机每小时监控历史失败")
	}
	return aggregateHostMetricRows(scanHostMetricRawRows(rows)), nil
}

// PruneHostMetricSamples 清理早于 beforeUnix 的宿主机小时桶数据。
func (d *DB) PruneHostMetricSamples(ctx context.Context, beforeUnix int64) error {
	_, err := d.gdb.Exec(ctx, `DELETE FROM host_metric_samples WHERE bucket_at < ?`, beforeUnix)
	if err != nil {
		return gerror.Wrap(err, "清理宿主机历史监控采样失败")
	}
	return nil
}
