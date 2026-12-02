package monitor

import (
	"context"
	"testing"
	"time"

	"arkade/protocol/envelope"
)

type hostDiskSource struct {
	agents []Agent
}

func (s *hostDiskSource) Agents(context.Context) ([]Agent, error) {
	return s.agents, nil
}

func (s *hostDiskSource) Snapshot(context.Context, string, []string) (envelope.MonitorSnapshot, error) {
	return envelope.MonitorSnapshot{Complete: true}, nil
}

func TestEngineHostDiskThresholdAlertAndRecovery(t *testing.T) {
	src := &hostDiskSource{
		agents: []Agent{{
			ID:     "agent-disk-1",
			Name:   "node-1",
			Online: true,
			HostMetrics: &envelope.HostMetrics{
				Disk: &envelope.DiskUsage{
					ResourceUsage: envelope.ResourceUsage{UsedBytes: 92, TotalBytes: 100},
					Scope:         "host_root",
				},
			},
		}},
	}
	cfg := DefaultConfig()
	cfg.Enabled = true
	cfg.DurationSeconds = 0
	cfg.DiskPercent = 85
	cfg.WebhookEnabled = true

	var events []Event
	eng := NewEngine(nil, src, func(context.Context) (Config, error) { return cfg, nil }, func(_ context.Context, ev Event) error {
		events = append(events, ev)
		return nil
	}, nil)
	now := time.Unix(1700000000, 0)
	eng.now = func() time.Time { return now }

	// 1. 磁盘 92% >= 85% 立即触发告警
	if err := eng.Tick(context.Background()); err != nil {
		t.Fatalf("首次 Tick 失败: %v", err)
	}
	if len(events) != 1 || events[0].Incident.Kind != "host_disk" || events[0].Event != "firing" || events[0].Channel != "webhook" {
		t.Fatalf("应触发 host_disk webhook 告警，实际 events=%+v", events)
	}

	// 2. 磁盘降至 60% 后触发恢复通知
	src.agents[0].HostMetrics.Disk.UsedBytes = 60
	now = now.Add(60 * time.Second)
	if err := eng.Tick(context.Background()); err != nil {
		t.Fatalf("恢复 Tick 失败: %v", err)
	}
	if len(events) != 2 || events[1].Incident.Kind != "host_disk" || events[1].Event != "resolved" {
		t.Fatalf("应触发 host_disk 恢复通知，实际 events=%+v", events)
	}
}
