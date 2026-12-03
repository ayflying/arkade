package telemetry

import (
	"bytes"
	"compress/gzip"
	"context"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"
	"time"

	collogspb "go.opentelemetry.io/proto/otlp/collector/logs/v1"
	colmetricspb "go.opentelemetry.io/proto/otlp/collector/metrics/v1"
	"google.golang.org/protobuf/proto"
)

func TestValidateConfig(t *testing.T) {
	validCases := []Config{
		DefaultConfig(),
		{Endpoint: "http://127.0.0.1:5080/api/default", ServiceName: "arkade-hub", StreamName: "arkade", LogsEnabled: true, LogsLevel: "info"},
		{Endpoint: "https://api.openobserve.ai/api/my-org/", ServiceName: "hub", LogsLevel: "warn", MetricsEnabled: true},
		{Endpoint: "http://otel-collector:4318", LogsLevel: "debug"},
	}
	for _, tc := range validCases {
		if err := ValidateConfig(tc); err != nil {
			t.Fatalf("期望配置合法 %+v，实际报错: %v", tc, err)
		}
	}

	invalidCases := []struct {
		name string
		cfg  Config
	}{
		{"suffix_logs", Config{Endpoint: "http://127.0.0.1:5080/api/default/v1/logs", LogsLevel: "info"}},
		{"suffix_metrics", Config{Endpoint: "http://127.0.0.1:5080/api/default/v1/metrics", LogsLevel: "info"}},
		{"bad_scheme", Config{Endpoint: "grpc://127.0.0.1:4317", LogsLevel: "info"}},
		{"with_userinfo", Config{Endpoint: "http://user:pass@127.0.0.1:5080/api/default", LogsLevel: "info"}},
		{"with_query", Config{Endpoint: "http://127.0.0.1:5080/api/default?a=1", LogsLevel: "info"}},
		{"bad_level", Config{Endpoint: "http://127.0.0.1:5080/api/default", LogsLevel: "trace"}},
		{"stream_crlf", Config{Endpoint: "http://127.0.0.1:5080/api/default", StreamName: "bad\r\nheader", LogsLevel: "info"}},
	}
	for _, tc := range invalidCases {
		if err := ValidateConfig(tc.cfg); err == nil {
			t.Fatalf("用例 %s 期望校验失败，实际通过", tc.name)
		}
	}
	if err := validateAuthorization("Basic abc\r\nX-Evil: 1"); err == nil {
		t.Fatalf("包含 CRLF 的 Authorization 必须被拒绝")
	}
}

func TestDynamicHandlerHotSwitchWithDerivedLogger(t *testing.T) {
	var localBuf bytes.Buffer
	dyn := NewDynamicHandler(slog.NewTextHandler(&localBuf, &slog.HandlerOptions{Level: slog.LevelInfo}))
	root := slog.New(dyn)
	// 模拟 Hub 启动早期创建的子组件 logger
	child := root.With("component", "agent")

	// 阶段 1：未启用远端，只写本地
	child.Info("local-only")
	if !bytes.Contains(localBuf.Bytes(), []byte("local-only")) {
		t.Fatalf("本地日志缺失: %s", localBuf.String())
	}

	// 阶段 2：热启用远端（最低级别 warn）
	var remoteBuf bytes.Buffer
	dyn.SetRemote(slog.NewTextHandler(&remoteBuf, &slog.HandlerOptions{Level: slog.LevelDebug}), slog.LevelWarn)

	child.Info("below-remote-threshold")
	child.Warn("forwarded-warning", "agent_id", "node-1")

	if bytes.Contains(remoteBuf.Bytes(), []byte("below-remote-threshold")) {
		t.Fatalf("低于远端阈值的 info 不应进入远端: %s", remoteBuf.String())
	}
	if !bytes.Contains(remoteBuf.Bytes(), []byte("forwarded-warning")) ||
		!bytes.Contains(remoteBuf.Bytes(), []byte("component=agent")) ||
		!bytes.Contains(remoteBuf.Bytes(), []byte("agent_id=node-1")) {
		t.Fatalf("派生 logger 热切换后未正确携带属性写入远端: %s", remoteBuf.String())
	}

	// 阶段 3：热关闭远端
	remoteBuf.Reset()
	dyn.SetRemote(nil, slog.LevelInfo)
	child.Error("after-disable")
	if remoteBuf.Len() != 0 {
		t.Fatalf("关闭远端后不应再有输出: %s", remoteBuf.String())
	}
	if !bytes.Contains(localBuf.Bytes(), []byte("after-disable")) {
		t.Fatalf("关闭远端后本地日志应继续输出")
	}
}

func TestOpenObserveOTLPHTTPExportLogsAndMetrics(t *testing.T) {
	type capturedReq struct {
		path    string
		auth    string
		stream  string
		payload []byte
	}
	var (
		mu       sync.Mutex
		requests []capturedReq
	)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var reader io.Reader = r.Body
		if r.Header.Get("Content-Encoding") == "gzip" {
			gz, err := gzip.NewReader(r.Body)
			if err != nil {
				http.Error(w, err.Error(), http.StatusBadRequest)
				return
			}
			defer gz.Close()
			reader = gz
		}
		body, err := io.ReadAll(reader)
		if err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		mu.Lock()
		requests = append(requests, capturedReq{
			path:    r.URL.Path,
			auth:    r.Header.Get("Authorization"),
			stream:  r.Header.Get("stream-name"),
			payload: body,
		})
		mu.Unlock()
		w.WriteHeader(http.StatusOK)
	}))
	defer srv.Close()

	cfg := normalizeConfig(Config{
		Endpoint:       srv.URL + "/api/default",
		ServiceName:    "arkade-hub-test",
		StreamName:     "arkade_logs",
		LogsEnabled:    true,
		LogsLevel:      "info",
		MetricsEnabled: true,
	})
	sec := secrets{Authorization: "Basic dGVzdDp0b2tlbg=="}

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	// 1. 验证日志上报路径、请求头与 Protobuf 载荷
	logPipe, err := newLogPipeline(ctx, cfg, sec, "0.2.0-test")
	if err != nil {
		t.Fatalf("创建日志流水线失败: %v", err)
	}
	var localBuf bytes.Buffer
	dyn := NewDynamicHandler(slog.NewTextHandler(&localBuf, &slog.HandlerOptions{Level: slog.LevelInfo}))
	dyn.SetRemote(logPipe.handler, logPipe.level)
	slog.New(dyn).Info("openobserve-log-hello", "agent", "prod-1")

	if err := logPipe.shutdown(ctx); err != nil {
		t.Fatalf("关闭并刷出日志流水线失败: %v", err)
	}

	// 2. 验证容器指标上报路径、请求头与低基数标签
	metrPipe, err := newMetricsPipeline(ctx, cfg, sec, "0.2.0-test")
	if err != nil {
		t.Fatalf("创建指标流水线失败: %v", err)
	}
	err = metrPipe.export(ctx, []ContainerSample{
		{
			AgentID:            "ag-1",
			AgentName:          "node-a",
			Project:            "demo-stack",
			ContainerName:      "web",
			State:              "running",
			StatsAvailable:     true,
			CPUPercent:         23.5,
			MemoryBytes:        128 << 20,
			MemoryLimitBytes:   512 << 20,
			MemoryPercent:      25.0,
			NetworkRatesAvail:  true,
			NetworkRXPerSecond: 1024,
			NetworkTXPerSecond: 2048,
			BlockRatesAvail:    true,
			BlockReadPerSecond: 512,
			BlockWritePerSecond: 256,
			RestartCount:       2,
		},
	})
	if err != nil {
		t.Fatalf("导出容器指标失败: %v", err)
	}
	if err := metrPipe.shutdown(ctx); err != nil {
		t.Fatalf("关闭指标流水线失败: %v", err)
	}

	mu.Lock()
	defer mu.Unlock()
	var gotLogReq, gotMetricReq *capturedReq
	for i := range requests {
		switch requests[i].path {
		case "/api/default/v1/logs":
			gotLogReq = &requests[i]
		case "/api/default/v1/metrics":
			gotMetricReq = &requests[i]
		}
	}

	if gotLogReq == nil {
		t.Fatalf("未收到 /api/default/v1/logs 请求，实际路径: %+v", requests)
	}
	if gotLogReq.auth != sec.Authorization || gotLogReq.stream != "arkade_logs" {
		t.Fatalf("日志请求头不符合 OpenObserve 规则: auth=%q stream=%q", gotLogReq.auth, gotLogReq.stream)
	}
	var logPB collogspb.ExportLogsServiceRequest
	if err := proto.Unmarshal(gotLogReq.payload, &logPB); err != nil {
		t.Fatalf("日志 OTLP Protobuf 解析失败: %v", err)
	}
	foundMsg := false
	for _, rl := range logPB.GetResourceLogs() {
		for _, sl := range rl.GetScopeLogs() {
			for _, rec := range sl.GetLogRecords() {
				if rec.GetBody().GetStringValue() == "openobserve-log-hello" {
					foundMsg = true
				}
			}
		}
	}
	if !foundMsg {
		t.Fatalf("解码后的 OTLP 日志中未找到期望消息")
	}

	if gotMetricReq == nil {
		t.Fatalf("未收到 /api/default/v1/metrics 请求，实际路径: %+v", requests)
	}
	if gotMetricReq.auth != sec.Authorization || gotMetricReq.stream != "" {
		t.Fatalf("指标请求头异常: auth=%q stream=%q", gotMetricReq.auth, gotMetricReq.stream)
	}
	var metrPB colmetricspb.ExportMetricsServiceRequest
	if err := proto.Unmarshal(gotMetricReq.payload, &metrPB); err != nil {
		t.Fatalf("指标 OTLP Protobuf 解析失败: %v", err)
	}
	metricNames := map[string]bool{}
	for _, rm := range metrPB.GetResourceMetrics() {
		for _, sm := range rm.GetScopeMetrics() {
			for _, m := range sm.GetMetrics() {
				metricNames[m.GetName()] = true
			}
		}
	}
	for _, want := range []string{
		"arkade.container.cpu.utilization",
		"arkade.container.memory.usage",
		"arkade.container.memory.limit",
		"arkade.container.memory.utilization",
		"arkade.container.network.rx.rate",
		"arkade.container.network.tx.rate",
		"arkade.container.block.read.rate",
		"arkade.container.block.write.rate",
		"arkade.container.restarts",
		"arkade.container.running",
	} {
		if !metricNames[want] {
			t.Fatalf("缺少期望的容器指标 %s，实际收到: %+v", want, metricNames)
		}
	}
}
