package telemetry

import (
	"context"
	"crypto/tls"
	"sync"

	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/exporters/otlp/otlpmetric/otlpmetrichttp"
	"go.opentelemetry.io/otel/metric"
	sdkmetric "go.opentelemetry.io/otel/sdk/metric"
	"go.opentelemetry.io/otel/sdk/metric/metricdata"
)

// ContainerSample 是与 monitor 包解耦的容器资源单次采样视图。
// 标签维度仅取稳定业务标识，不把频繁变化的 container_id 作为 Metric 标签，防止时序高基数。
type ContainerSample struct {
	AgentID             string
	AgentName           string
	Project             string
	ContainerName       string
	State               string
	StatsAvailable      bool
	CPUPercent          float64
	MemoryBytes         int64
	MemoryLimitBytes    int64
	MemoryPercent       float64
	NetworkRatesAvail   bool
	NetworkRXPerSecond  float64
	NetworkTXPerSecond  float64
	BlockRatesAvail     bool
	BlockReadPerSecond  float64
	BlockWritePerSecond float64
	RestartCount        int
}

// metricsPipeline 持有 OTLP/HTTP 容器指标导出流水线。
//
// 采用 ManualReader + 监控每轮采集完成后按需触发 Collect/Export：
//   - 与 Arkade 监控采样周期精准对齐，不会在无新样本时反复上报旧值；
//   - 已删除或失联过期的容器自然从最新快照消失，不会长期残留在内存 Gauge 中。
type metricsPipeline struct {
	provider *sdkmetric.MeterProvider
	reader   *sdkmetric.ManualReader
	exporter sdkmetric.Exporter
	reg      metric.Registration

	mu      sync.Mutex
	samples []ContainerSample
}

func newMetricsPipeline(ctx context.Context, cfg Config, sec secrets, hubVersion string) (*metricsPipeline, error) {
	endpointURL := signalEndpointURL(cfg.Endpoint, "/v1/metrics")
	opts := []otlpmetrichttp.Option{
		otlpmetrichttp.WithEndpointURL(endpointURL),
		otlpmetrichttp.WithCompression(otlpmetrichttp.GzipCompression),
		otlpmetrichttp.WithTimeout(otlpExportTimeout),
	}
	if headers := buildHeaders(sec.Authorization, "", false); len(headers) > 0 {
		opts = append(opts, otlpmetrichttp.WithHeaders(headers))
	}
	if isHTTPS(endpointURL) && cfg.InsecureSkipVerify {
		opts = append(opts, otlpmetrichttp.WithTLSClientConfig(&tls.Config{InsecureSkipVerify: true}))
	}

	exporter, err := otlpmetrichttp.New(ctx, opts...)
	if err != nil {
		return nil, err
	}

	reader := sdkmetric.NewManualReader()
	res := buildResource(cfg.ServiceName, hubVersion)
	provider := sdkmetric.NewMeterProvider(
		sdkmetric.WithResource(res),
		sdkmetric.WithReader(reader),
	)

	p := &metricsPipeline{
		provider: provider,
		reader:   reader,
		exporter: exporter,
	}
	if err := p.registerInstruments(cfg.ServiceName, hubVersion); err != nil {
		_ = provider.Shutdown(ctx)
		_ = exporter.Shutdown(ctx)
		return nil, err
	}
	return p, nil
}

func (p *metricsPipeline) registerInstruments(scopeName, hubVersion string) error {
	meter := p.provider.Meter(scopeName, metric.WithInstrumentationVersion(hubVersion))

	cpuPct, err := meter.Float64ObservableGauge("arkade.container.cpu.utilization", metric.WithUnit("%"), metric.WithDescription("容器 CPU 使用率百分比"))
	if err != nil {
		return err
	}
	memBytes, err := meter.Int64ObservableGauge("arkade.container.memory.usage", metric.WithUnit("By"), metric.WithDescription("容器内存占用字节数"))
	if err != nil {
		return err
	}
	memLimit, err := meter.Int64ObservableGauge("arkade.container.memory.limit", metric.WithUnit("By"), metric.WithDescription("容器内存上限字节数"))
	if err != nil {
		return err
	}
	memPct, err := meter.Float64ObservableGauge("arkade.container.memory.utilization", metric.WithUnit("%"), metric.WithDescription("容器内存使用率百分比"))
	if err != nil {
		return err
	}
	netRX, err := meter.Float64ObservableGauge("arkade.container.network.rx.rate", metric.WithUnit("By/s"), metric.WithDescription("容器网络入站速率"))
	if err != nil {
		return err
	}
	netTX, err := meter.Float64ObservableGauge("arkade.container.network.tx.rate", metric.WithUnit("By/s"), metric.WithDescription("容器网络出站速率"))
	if err != nil {
		return err
	}
	blkRead, err := meter.Float64ObservableGauge("arkade.container.block.read.rate", metric.WithUnit("By/s"), metric.WithDescription("容器磁盘读取速率"))
	if err != nil {
		return err
	}
	blkWrite, err := meter.Float64ObservableGauge("arkade.container.block.write.rate", metric.WithUnit("By/s"), metric.WithDescription("容器磁盘写入速率"))
	if err != nil {
		return err
	}
	restarts, err := meter.Int64ObservableGauge("arkade.container.restarts", metric.WithUnit("{restart}"), metric.WithDescription("容器累计重启次数"))
	if err != nil {
		return err
	}
	running, err := meter.Int64ObservableGauge("arkade.container.running", metric.WithUnit("1"), metric.WithDescription("容器运行状态（1=运行中，0=非运行）"))
	if err != nil {
		return err
	}

	reg, err := meter.RegisterCallback(func(_ context.Context, o metric.Observer) error {
		for _, s := range p.samples {
			attrs := metric.WithAttributes(
				attribute.String("agent_id", s.AgentID),
				attribute.String("agent_name", s.AgentName),
				attribute.String("compose_project", s.Project),
				attribute.String("container_name", s.ContainerName),
			)
			var isRunning int64
			if s.State == "running" {
				isRunning = 1
			}
			o.ObserveInt64(running, isRunning, attrs)
			o.ObserveInt64(restarts, int64(s.RestartCount), attrs)

			if s.StatsAvailable {
				o.ObserveFloat64(cpuPct, s.CPUPercent, attrs)
				o.ObserveInt64(memBytes, s.MemoryBytes, attrs)
				o.ObserveFloat64(memPct, s.MemoryPercent, attrs)
				if s.MemoryLimitBytes > 0 {
					o.ObserveInt64(memLimit, s.MemoryLimitBytes, attrs)
				}
			}
			if s.NetworkRatesAvail {
				o.ObserveFloat64(netRX, s.NetworkRXPerSecond, attrs)
				o.ObserveFloat64(netTX, s.NetworkTXPerSecond, attrs)
			}
			if s.BlockRatesAvail {
				o.ObserveFloat64(blkRead, s.BlockReadPerSecond, attrs)
				o.ObserveFloat64(blkWrite, s.BlockWritePerSecond, attrs)
			}
		}
		return nil
	}, cpuPct, memBytes, memLimit, memPct, netRX, netTX, blkRead, blkWrite, restarts, running)
	if err != nil {
		return err
	}
	p.reg = reg
	return nil
}

// export 将本轮容器快照采集为 OTel ResourceMetrics 并通过 OTLP/HTTP 推送。
func (p *metricsPipeline) export(ctx context.Context, samples []ContainerSample) error {
	if len(samples) == 0 {
		return nil
	}
	p.mu.Lock()
	p.samples = samples
	var rm metricdata.ResourceMetrics
	err := p.reader.Collect(ctx, &rm)
	p.samples = nil
	p.mu.Unlock()
	if err != nil {
		return err
	}
	if len(rm.ScopeMetrics) == 0 {
		return nil
	}
	return p.exporter.Export(ctx, &rm)
}

func (p *metricsPipeline) shutdown(ctx context.Context) error {
	if p == nil {
		return nil
	}
	if p.reg != nil {
		_ = p.reg.Unregister()
	}
	var firstErr error
	if p.provider != nil {
		if err := p.provider.Shutdown(ctx); err != nil && firstErr == nil {
			firstErr = err
		}
	}
	if p.exporter != nil {
		if err := p.exporter.Shutdown(ctx); err != nil && firstErr == nil {
			firstErr = err
		}
	}
	return firstErr
}
