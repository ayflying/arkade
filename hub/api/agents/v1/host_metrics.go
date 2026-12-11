package v1

import "github.com/gogf/gf/v2/frame/g"

type HostMetricsHistoryReq struct {
	g.Meta  `path:"/api/agents/{agentID}/host-metrics/history" method:"get" tags:"Agents" summary:"宿主机每小时资源历史"`
	AgentID string `json:"-" in:"path" name:"agentID"`
	From    string `json:"-" in:"query" name:"from"`
	To      string `json:"-" in:"query" name:"to"`
}

type AllHostMetricsHistoryReq struct {
	g.Meta `path:"/api/host-metrics/history" method:"get" tags:"Agents" summary:"全部可访问宿主机每小时资源历史聚合"`
	From   string `json:"-" in:"query" name:"from"`
	To     string `json:"-" in:"query" name:"to"`
}

type HostMetricPointView struct {
	At                 int64    `json:"at"`
	SampleCount        int      `json:"sample_count"`
	CPUPercent         *float64 `json:"cpu_percent,omitempty"`
	CPUMaxPercent      *float64 `json:"cpu_max_percent,omitempty"`
	MemoryPercent      *float64 `json:"memory_percent,omitempty"`
	MemoryUsedBytes    *int64   `json:"memory_used_bytes,omitempty"`
	MemoryTotalBytes   *int64   `json:"memory_total_bytes,omitempty"`
	DiskPercent        *float64 `json:"disk_percent,omitempty"`
	DiskUsedBytes      *int64   `json:"disk_used_bytes,omitempty"`
	DiskTotalBytes     *int64   `json:"disk_total_bytes,omitempty"`
	Load1m             *float64 `json:"load_1m,omitempty"`
	NetworkRxPerSecond *float64 `json:"network_rx_per_second,omitempty"`
	NetworkTxPerSecond *float64 `json:"network_tx_per_second,omitempty"`
	NetworkRxMax       *float64 `json:"network_rx_max,omitempty"`
	NetworkTxMax       *float64 `json:"network_tx_max,omitempty"`
	DiskReadPerSecond  *float64 `json:"disk_read_per_second,omitempty"`
	DiskWritePerSecond *float64 `json:"disk_write_per_second,omitempty"`
}

type HostMetricsHistoryRes struct {
	AgentID       string                `json:"agent_id"`
	AgentCount    int                   `json:"agent_count,omitempty"`
	From          int64                 `json:"from"`
	To            int64                 `json:"to"`
	BucketSeconds int64                 `json:"bucket_seconds"`
	RetentionDays int                   `json:"retention_days"`
	Points        []HostMetricPointView `json:"points"`
}
