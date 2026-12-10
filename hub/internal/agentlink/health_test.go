package agentlink

import (
	"context"
	"log/slog"
	"testing"
	"time"

	"arkade/protocol/envelope"
)

func TestHealthExpiryAndPartialMetrics(t *testing.T) {
	var sample healthSample
	now := time.Now()
	cpu, runtimeOK := 0.0, false
	cores, badCores := 4, 0
	load, badLoad := [3]float64{0.12, 0.34, 0.56}, [3]float64{-1, 0.2, 0.3}
	sample.record(&runtimeOK, &envelope.HostMetrics{
		CPUPercent: &cpu,
		CPUCores:   &cores,
		LoadAvg:    &load,
		Memory:     &envelope.ResourceUsage{UsedBytes: 3, TotalBytes: 2},
	}, now)
	got := sample.current(now.Add(heartbeatTimeout - time.Second))
	if got == nil || got.RuntimeOK == nil || *got.RuntimeOK || got.SampledAt != now.Unix() ||
		got.HostMetrics == nil || got.HostMetrics.CPUPercent == nil || *got.HostMetrics.CPUPercent != 0 ||
		got.HostMetrics.CPUCores == nil || *got.HostMetrics.CPUCores != 4 ||
		got.HostMetrics.LoadAvg == nil || *got.HostMetrics.LoadAvg != load ||
		got.HostMetrics.Memory != nil {
		t.Fatalf("unexpected sample: %+v", got)
	}
	if validHostMetrics(&envelope.HostMetrics{CPUCores: &badCores, LoadAvg: &badLoad}) != nil {
		t.Fatal("invalid cpu_cores or load_avg must be rejected")
	}
	if sample.current(now.Add(heartbeatTimeout)) != nil {
		t.Fatal("expired sample presented as current")
	}
	sample.record(nil, nil, now)
	if sample.current(now) != nil {
		t.Fatal("old-format heartbeat must not turn missing values into zeros")
	}
}

func TestHealthBoundToActiveConnection(t *testing.T) {
	r := NewRegistry()
	old := newConnection("remote", nil, slog.Default())
	r.Add(old)
	ok := true
	old.health.record(&ok, nil, time.Now())
	if r.Health("remote") == nil {
		t.Fatal("expected registered connection sample")
	}
	r.Remove(old)
	current := newConnection("remote", nil, slog.Default())
	r.Add(current)
	old.health.record(&ok, nil, time.Now())
	if r.Health("remote") != nil {
		t.Fatal("new connection must not expose old samples")
	}
	local := localFunc(func(context.Context, string, []byte) ([]byte, *envelope.Error) { return nil, nil })
	if err := r.RegisterLocal("local", local); err != nil {
		t.Fatal(err)
	}
	record := r.LocalHealthRecorder("local")
	record(true, nil)
	if r.Health("local") == nil {
		t.Fatal("expected local sample")
	}
	r.RemoveLocal("local")
	if err := r.RegisterLocal("local", local); err != nil {
		t.Fatal(err)
	}
	record(false, nil)
	if r.Health("local") != nil {
		t.Fatal("new executor must not expose old samples")
	}
	r.RemoveLocal("local")
}
