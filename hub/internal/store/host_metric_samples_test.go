package store

import (
	"math"
	"testing"
)

func almostEqual(a, b float64) bool {
	return math.Abs(a-b) < 1e-6
}

func TestAggregateHostMetricRowsMultiAgent(t *testing.T) {
	rows := []rawHostMetricRow{
		// 小时 1：两台服务器均有上报，检验「流量/磁盘IO求和，CPU均值加权/峰值取最大，内存/磁盘按容量加权」
		{
			bucketAt:       1_800_000_000,
			sampleCount:    60,
			cpuSum:         60 * 20, // 均值 20%
			cpuCount:       60,
			cpuMax:         45,
			memPercentSum:  60 * 50, // 50% of 10GB
			memUsedBytes:   5_000_000_000,
			memTotalBytes:  10_000_000_000,
			memCount:       60,
			diskPercentSum: 60 * 20, // 20% of 100GB
			diskUsedBytes:  20_000_000_000,
			diskTotalBytes: 100_000_000_000,
			diskCount:      60,
			load1Sum:       60 * 1.0,
			loadCount:      60,
			netRxSum:       60 * 1000, // 1000 B/s
			netTxSum:       60 * 500,  // 500 B/s
			netCount:       60,
			netRxMax:       2000,
			netTxMax:       1200,
			diskReadSum:    60 * 300,
			diskWriteSum:   60 * 400,
			diskIOCount:    60,
		},
		{
			bucketAt:       1_800_000_000,
			sampleCount:    30,
			cpuSum:         30 * 50, // 均值 50%
			cpuCount:       30,
			cpuMax:         85,
			memPercentSum:  30 * 20, // 20% of 30GB
			memUsedBytes:   6_000_000_000,
			memTotalBytes:  30_000_000_000,
			memCount:       30,
			diskPercentSum: 30 * 60, // 60% of 300GB
			diskUsedBytes:  180_000_000_000,
			diskTotalBytes: 300_000_000_000,
			diskCount:      30,
			load1Sum:       30 * 4.0,
			loadCount:      30,
			netRxSum:       30 * 2500, // 2500 B/s
			netTxSum:       30 * 1500, // 1500 B/s
			netCount:       30,
			netRxMax:       4000,
			netTxMax:       3000,
			diskReadSum:    30 * 700,
			diskWriteSum:   30 * 600,
			diskIOCount:    30,
		},
		// 小时 2：仅一台服务器且仅上报 CPU，其他指标应保持 nil
		{
			bucketAt:    1_800_003_600,
			sampleCount: 10,
			cpuSum:      10 * 30,
			cpuCount:    10,
			cpuMax:      40,
		},
	}

	got := aggregateHostMetricRows(rows)
	if len(got) != 2 {
		t.Fatalf("应聚合为 2 个小时桶，实际 %d", len(got))
	}

	h1 := got[0]
	if h1.At != 1_800_000_000 || h1.SampleCount != 90 {
		t.Fatalf("小时 1 基础字段异常: %+v", h1)
	}
	// CPU 均值 = (60*20 + 30*50) / 90 = 2700/90 = 30%，峰值 = max(45, 85) = 85%
	if h1.CPUPercent == nil || !almostEqual(*h1.CPUPercent, 30) {
		t.Fatalf("CPU 均值应为 30，实际 %v", h1.CPUPercent)
	}
	if h1.CPUMaxPercent == nil || !almostEqual(*h1.CPUMaxPercent, 85) {
		t.Fatalf("CPU 峰值应为 85，实际 %v", h1.CPUMaxPercent)
	}
	// 内存按容量加权 = (50%*10G + 20%*30G) / 40G = 11/40 = 27.5%
	if h1.MemoryPercent == nil || !almostEqual(*h1.MemoryPercent, 27.5) {
		t.Fatalf("内存均值应为 27.5，实际 %v", h1.MemoryPercent)
	}
	if h1.MemoryUsedBytes == nil || *h1.MemoryUsedBytes != 11_000_000_000 || h1.MemoryTotalBytes == nil || *h1.MemoryTotalBytes != 40_000_000_000 {
		t.Fatalf("内存字节汇总异常: used=%v total=%v", h1.MemoryUsedBytes, h1.MemoryTotalBytes)
	}
	// 磁盘按容量加权 = (20%*100G + 60%*300G) / 400G = 200/400 = 50%
	if h1.DiskPercent == nil || !almostEqual(*h1.DiskPercent, 50) {
		t.Fatalf("磁盘均值应为 50，实际 %v", h1.DiskPercent)
	}
	// 网络收发求和：rx = 1000 + 2500 = 3500，tx = 500 + 1500 = 2000，峰值同样求和
	if h1.NetworkRxPerSecond == nil || !almostEqual(*h1.NetworkRxPerSecond, 3500) {
		t.Fatalf("网络接收汇总应为 3500，实际 %v", h1.NetworkRxPerSecond)
	}
	if h1.NetworkTxPerSecond == nil || !almostEqual(*h1.NetworkTxPerSecond, 2000) {
		t.Fatalf("网络发送汇总应为 2000，实际 %v", h1.NetworkTxPerSecond)
	}
	if h1.NetworkRxMax == nil || !almostEqual(*h1.NetworkRxMax, 6000) || h1.NetworkTxMax == nil || !almostEqual(*h1.NetworkTxMax, 4200) {
		t.Fatalf("网络峰值汇总异常: rxMax=%v txMax=%v", h1.NetworkRxMax, h1.NetworkTxMax)
	}
	// 磁盘 IO 求和：read = 300 + 700 = 1000，write = 400 + 600 = 1000
	if h1.DiskReadPerSecond == nil || !almostEqual(*h1.DiskReadPerSecond, 1000) || h1.DiskWritePerSecond == nil || !almostEqual(*h1.DiskWritePerSecond, 1000) {
		t.Fatalf("磁盘 IO 汇总异常: read=%v write=%v", h1.DiskReadPerSecond, h1.DiskWritePerSecond)
	}

	h2 := got[1]
	if h2.At != 1_800_003_600 || h2.CPUPercent == nil || !almostEqual(*h2.CPUPercent, 30) {
		t.Fatalf("小时 2 CPU 异常: %+v", h2)
	}
	if h2.MemoryPercent != nil || h2.DiskPercent != nil || h2.NetworkRxPerSecond != nil || h2.DiskReadPerSecond != nil {
		t.Fatalf("小时 2 缺失指标必须保持 nil: %+v", h2)
	}
}

func TestAggregateHostMetricRowsEmpty(t *testing.T) {
	if got := aggregateHostMetricRows(nil); len(got) != 0 {
		t.Fatalf("空输入应返回空切片，实际 %d", len(got))
	}
}
