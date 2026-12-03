// Package telemetry 实现 Hub 的 OpenTelemetry（OTLP/HTTP）日志与容器指标热上报。
//
// 设计原则：
//   - 配置存于数据库（telemetry_config），支持在系统设置保存后立即热生效，无需重启 Hub；
//   - 未配置端点或关闭对应开关时，不启动后台导出器，零额外开销；
//   - 兼容标准 OTLP/HTTP（如 OTel Collector）与带组织前缀的 OpenObserve（如 http://host:5080/api/default）；
//   - 凭据使用与监控/OIDC 相同的 AES-256-GCM 主密钥加密落库，绝不回显明文或打入日志。
package telemetry

import (
	"fmt"
	"log/slog"
	"net/url"
	"strings"
)

const (
	// DefaultServiceName 是默认的 OTel resource service.name。
	DefaultServiceName = "arkade-hub"
	// DefaultLogLevel 是默认的 OTLP 日志最低上报级别。
	DefaultLogLevel = "info"
)

// Config 是可观测性上报的非敏感配置（序列化写入 config_json）。
type Config struct {
	Endpoint           string `json:"endpoint"`
	ServiceName        string `json:"service_name"`
	StreamName         string `json:"stream_name"`
	LogsEnabled        bool   `json:"logs_enabled"`
	LogsLevel          string `json:"logs_level"`
	MetricsEnabled     bool   `json:"metrics_enabled"`
	InsecureSkipVerify bool   `json:"insecure_skip_verify"`
}

// ConfigView 是返回给管理端的配置视图，仅暴露凭据配置状态，不返回明文。
type ConfigView struct {
	Version          int64 `json:"version"`
	Config
	HasAuthorization bool `json:"has_authorization"`
}

// UpdateInput 是管理端保存配置时的请求载荷。
type UpdateInput struct {
	Version            int64  `json:"version"`
	Endpoint           string `json:"endpoint"`
	ServiceName        string `json:"service_name"`
	StreamName         string `json:"stream_name"`
	LogsEnabled        bool   `json:"logs_enabled"`
	LogsLevel          string `json:"logs_level"`
	MetricsEnabled     bool   `json:"metrics_enabled"`
	InsecureSkipVerify bool   `json:"insecure_skip_verify"`
	Authorization      string `json:"authorization,omitempty"`
	ClearAuthorization bool   `json:"clear_authorization,omitempty"`
}

// secrets 是加密后存入 secrets_ciphertext 的敏感凭据集合。
type secrets struct {
	Authorization string `json:"authorization,omitempty"`
}

// DefaultConfig 返回首次启动时的默认配置（未配置端点，默认关闭）。
func DefaultConfig() Config {
	return Config{
		ServiceName: DefaultServiceName,
		LogsLevel:   DefaultLogLevel,
	}
}

// normalizeConfig 对可编辑字段做修剪与默认值填充，保证落库与校验一致。
func normalizeConfig(c Config) Config {
	c.Endpoint = strings.TrimRight(strings.TrimSpace(c.Endpoint), "/")
	c.ServiceName = strings.TrimSpace(c.ServiceName)
	if c.ServiceName == "" {
		c.ServiceName = DefaultServiceName
	}
	c.StreamName = strings.TrimSpace(c.StreamName)
	c.LogsLevel = strings.ToLower(strings.TrimSpace(c.LogsLevel))
	if c.LogsLevel == "" {
		c.LogsLevel = DefaultLogLevel
	}
	return c
}

// ValidateConfig 校验 OTLP/HTTP 上报配置。
//
// 端点允许留空（表示停用上报）；填写时必须是合法的 http/https 基础地址，
// 不允许直接带 /v1/logs 或 /v1/metrics 后缀（由服务端按信号类型自动拼接）。
func ValidateConfig(c Config) error {
	c = normalizeConfig(c)
	if len([]rune(c.ServiceName)) > 128 || hasControlChars(c.ServiceName) {
		return fmt.Errorf("服务名称不能超过 128 个字符且不能包含控制字符")
	}
	if len([]rune(c.StreamName)) > 128 || hasControlChars(c.StreamName) {
		return fmt.Errorf("日志流名称（stream-name）不能超过 128 个字符且不能包含控制字符")
	}
	if _, err := parseSlogLevel(c.LogsLevel); err != nil {
		return err
	}
	if c.Endpoint == "" {
		return nil
	}
	if len(c.Endpoint) > 1024 || hasControlChars(c.Endpoint) {
		return fmt.Errorf("OTLP 地址过长或包含非法控制字符")
	}
	u, err := url.Parse(c.Endpoint)
	if err != nil || u.Host == "" || (u.Scheme != "http" && u.Scheme != "https") {
		return fmt.Errorf("OTLP 地址必须是以 http:// 或 https:// 开头的完整地址")
	}
	if u.User != nil {
		return fmt.Errorf("OTLP 地址不能包含用户名密码，请在鉴权请求头中填写")
	}
	if u.RawQuery != "" || u.Fragment != "" {
		return fmt.Errorf("OTLP 基础地址不能包含查询参数或锚点")
	}
	lowerPath := strings.ToLower(strings.TrimRight(u.Path, "/"))
	if strings.HasSuffix(lowerPath, "/v1/logs") || strings.HasSuffix(lowerPath, "/v1/metrics") {
		return fmt.Errorf("请填写 OTLP 基础地址（例如 http://host:5080/api/default），无需手写 /v1/logs 或 /v1/metrics 后缀")
	}
	return nil
}

// validateAuthorization 校验 Authorization 请求头值，防止 Header 注入。
func validateAuthorization(auth string) error {
	if auth == "" {
		return nil
	}
	if len(auth) > 4096 || hasControlChars(auth) {
		return fmt.Errorf("鉴权请求头过长或包含换行等非法字符")
	}
	return nil
}

// logsActive 判断日志上报是否满足启动条件（地址非空且日志开关打开）。
func (c Config) logsActive() bool {
	return strings.TrimSpace(c.Endpoint) != "" && c.LogsEnabled
}

// metricsActive 判断容器指标上报是否满足启动条件（地址非空且指标开关打开）。
func (c Config) metricsActive() bool {
	return strings.TrimSpace(c.Endpoint) != "" && c.MetricsEnabled
}

// signalEndpointURL 基于规范化的基础地址拼接具体 OTLP 信号路径。
// 例如 OpenObserve 的 "http://127.0.0.1:5080/api/default" + "/v1/logs"
// -> "http://127.0.0.1:5080/api/default/v1/logs"。
func signalEndpointURL(baseEndpoint, suffix string) string {
	return strings.TrimRight(strings.TrimSpace(baseEndpoint), "/") + suffix
}

func parseSlogLevel(raw string) (slog.Level, error) {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "", "info":
		return slog.LevelInfo, nil
	case "debug":
		return slog.LevelDebug, nil
	case "warn", "warning":
		return slog.LevelWarn, nil
	case "error":
		return slog.LevelError, nil
	default:
		return slog.LevelInfo, fmt.Errorf("日志上报级别 %q 无效，可选 debug / info / warn / error", raw)
	}
}

func hasControlChars(s string) bool {
	for _, r := range s {
		if r < 0x20 || r == 0x7f {
			return true
		}
	}
	return false
}
