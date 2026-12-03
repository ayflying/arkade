package telemetry

import (
	"context"
	"crypto/tls"
	"log/slog"
	"net/url"
	"os"
	"time"

	"go.opentelemetry.io/contrib/bridges/otelslog"
	"go.opentelemetry.io/otel/exporters/otlp/otlplog/otlploghttp"
	sdklog "go.opentelemetry.io/otel/sdk/log"
	"go.opentelemetry.io/otel/sdk/resource"
	semconv "go.opentelemetry.io/otel/semconv/v1.37.0"
)

const (
	otlpExportTimeout   = 10 * time.Second
	otlpShutdownTimeout = 5 * time.Second
)

// logPipeline 持有单次激活周期的 OTel LoggerProvider 与 slog 桥接器。
type logPipeline struct {
	provider *sdklog.LoggerProvider
	handler  slog.Handler
	level    slog.Level
}

// newLogPipeline 按当前配置构建 OTLP/HTTP 日志上报流水线。
func newLogPipeline(ctx context.Context, cfg Config, sec secrets, hubVersion string) (*logPipeline, error) {
	lvl, err := parseSlogLevel(cfg.LogsLevel)
	if err != nil {
		return nil, err
	}
	res := buildResource(cfg.ServiceName, hubVersion)

	endpointURL := signalEndpointURL(cfg.Endpoint, "/v1/logs")
	opts := []otlploghttp.Option{
		otlploghttp.WithEndpointURL(endpointURL),
		otlploghttp.WithCompression(otlploghttp.GzipCompression),
		otlploghttp.WithTimeout(otlpExportTimeout),
	}
	if headers := buildHeaders(sec.Authorization, cfg.StreamName, true); len(headers) > 0 {
		opts = append(opts, otlploghttp.WithHeaders(headers))
	}
	if isHTTPS(endpointURL) && cfg.InsecureSkipVerify {
		opts = append(opts, otlploghttp.WithTLSClientConfig(&tls.Config{InsecureSkipVerify: true}))
	}

	exporter, err := otlploghttp.New(ctx, opts...)
	if err != nil {
		return nil, err
	}

	// 使用 BatchProcessor 异步批量导出：队列有界、后端不可达时自动丢弃，不拖慢 Hub 主流程。
	processor := sdklog.NewBatchProcessor(
		exporter,
		sdklog.WithExportTimeout(otlpExportTimeout),
	)
	provider := sdklog.NewLoggerProvider(
		sdklog.WithResource(res),
		sdklog.WithProcessor(processor),
	)

	handler := otelslog.NewHandler(
		cfg.ServiceName,
		otelslog.WithLoggerProvider(provider),
		otelslog.WithVersion(hubVersion),
		otelslog.WithSource(lvl <= slog.LevelDebug),
	)
	return &logPipeline{
		provider: provider,
		handler:  handler,
		level:    lvl,
	}, nil
}

func (p *logPipeline) shutdown(ctx context.Context) error {
	if p == nil || p.provider == nil {
		return nil
	}
	return p.provider.Shutdown(ctx)
}

// buildResource 构造统一的 OTel Resource（service.name、service.version、host.name）。
func buildResource(serviceName, hubVersion string) *resource.Resource {
	attrs := []resource.Option{
		resource.WithAttributes(
			semconv.ServiceName(serviceName),
			semconv.ServiceVersion(hubVersion),
		),
	}
	if host, err := os.Hostname(); err == nil && host != "" {
		attrs = append(attrs, resource.WithAttributes(semconv.HostName(host)))
	}
	res, err := resource.New(context.Background(), attrs...)
	if err != nil {
		return resource.Default()
	}
	return res
}

// buildHeaders 组装 OTLP HTTP 请求头。
// OpenObserve 通过 stream-name 路由日志流，指标则按 metric 名称自动分流，因此仅日志附带 stream-name。
func buildHeaders(authorization, streamName string, includeStream bool) map[string]string {
	headers := map[string]string{}
	if authorization != "" {
		headers["Authorization"] = authorization
	}
	if includeStream && streamName != "" {
		headers["stream-name"] = streamName
	}
	return headers
}

func isHTTPS(rawURL string) bool {
	u, err := url.Parse(rawURL)
	return err == nil && u.Scheme == "https"
}
