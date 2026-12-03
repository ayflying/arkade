package telemetry

import (
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"errors"
	"log/slog"
	"sync"
	"sync/atomic"

	"go.opentelemetry.io/otel"

	"arkade/hub/internal/store"
)

const secretsAAD = "arkade.telemetry.secrets.v1"

// Service 管理可观测性配置的加密持久化以及 OTLP 日志/容器指标流水线的热切换。
type Service struct {
	db         *store.DB
	aead       cipher.AEAD
	dynHandler *DynamicHandler
	localLog   *slog.Logger
	hubVersion string

	mu          sync.Mutex
	activeLogs  *logPipeline
	activeMetr  *metricsPipeline
	metricInFly atomic.Bool
	closed      bool
}

// NewService 构造可观测性服务。key 必须是 32 字节 AES-256 主密钥（复用 settings_key_file）。
func NewService(db *store.DB, key []byte, dynHandler *DynamicHandler, hubVersion string) (*Service, error) {
	if len(key) != 32 {
		return nil, errors.New("可观测性配置加密主密钥必须为 32 字节")
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, err
	}
	aead, err := cipher.NewGCM(block)
	if err != nil {
		return nil, err
	}
	localLog := slog.Default()
	if dynHandler != nil {
		localLog = dynHandler.LocalLogger()
	}
	// 将 OTel SDK 内部错误重定向到本地日志，杜绝导出失败再触发日志上报造成递归循环。
	otel.SetErrorHandler(otel.ErrorHandlerFunc(func(err error) {
		if err != nil {
			localLog.Warn("OTLP 上报异常", "error", err.Error())
		}
	}))
	return &Service{
		db:         db,
		aead:       aead,
		dynHandler: dynHandler,
		localLog:   localLog,
		hubVersion: hubVersion,
	}, nil
}

// Get 读取当前可观测性配置视图（不含明文凭据）。
func (s *Service) Get(ctx context.Context) (ConfigView, error) {
	row, cfg, sec, err := s.load(ctx)
	if err != nil {
		return ConfigView{}, err
	}
	return configView(row.Version, cfg, sec), nil
}

// ApplyStored 在 Hub 启动阶段读取已保存配置并按需启动上报流水线。
func (s *Service) ApplyStored(ctx context.Context) error {
	_, cfg, sec, err := s.load(ctx)
	if err != nil {
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.applyLocked(ctx, cfg, sec)
}

// Update 校验、加密持久化配置并立即热切换 OTLP 日志与容器指标上报状态。
func (s *Service) Update(ctx context.Context, input UpdateInput) (ConfigView, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	row, prevCfg, sec, err := s.load(ctx)
	if err != nil {
		return ConfigView{}, err
	}
	if input.Version != row.Version {
		return ConfigView{}, store.ErrConflict
	}

	nextCfg := normalizeConfig(Config{
		Endpoint:           input.Endpoint,
		ServiceName:        input.ServiceName,
		StreamName:         input.StreamName,
		LogsEnabled:        input.LogsEnabled,
		LogsLevel:          input.LogsLevel,
		MetricsEnabled:     input.MetricsEnabled,
		InsecureSkipVerify: input.InsecureSkipVerify,
	})
	if err := ValidateConfig(nextCfg); err != nil {
		return ConfigView{}, err
	}

	newAuth := stringsTrimAuth(input.Authorization)
	if err := validateAuthorization(newAuth); err != nil {
		return ConfigView{}, err
	}

	// 更换非空上报地址时，不得把旧平台的 Authorization 凭据静默发给新目标。
	if nextCfg.Endpoint != "" && nextCfg.Endpoint != prevCfg.Endpoint && sec.Authorization != "" && !input.ClearAuthorization && newAuth == "" {
		return ConfigView{}, errors.New("更换 OTLP 地址时必须重新填写鉴权请求头或明确勾选清除")
	}
	if input.ClearAuthorization {
		sec.Authorization = ""
	}
	if newAuth != "" {
		sec.Authorization = newAuth
	}

	cfgBytes, err := json.Marshal(nextCfg)
	if err != nil {
		return ConfigView{}, err
	}
	cipherText := ""
	if sec.Authorization != "" {
		cipherText, err = s.seal(sec)
		if err != nil {
			return ConfigView{}, err
		}
	}
	if err := s.db.UpdateTelemetryConfig(ctx, store.TelemetryConfig{
		ConfigJSON:        string(cfgBytes),
		SecretsCiphertext: cipherText,
	}, input.Version); err != nil {
		return ConfigView{}, err
	}

	if err := s.applyLocked(ctx, nextCfg, sec); err != nil {
		// 配置已落库，但运行时构建失败时记录本地警告并返回错误提示管理员检查配置。
		s.localLog.Warn("应用 OTLP 上报配置失败", "error", err.Error())
		return ConfigView{}, err
	}
	return configView(row.Version+1, nextCfg, sec), nil
}

// ReportContainers 异步上报一轮最新容器指标快照。
//
// 非阻塞设计：未开启指标上报、服务已关闭、或上一轮导出尚未结束时直接跳过，
// 绝不阻塞 monitor.Engine 的采集与告警评估。
func (s *Service) ReportContainers(samples []ContainerSample) {
	if len(samples) == 0 {
		return
	}
	s.mu.Lock()
	pipe := s.activeMetr
	closed := s.closed
	s.mu.Unlock()
	if closed || pipe == nil {
		return
	}
	if !s.metricInFly.CompareAndSwap(false, true) {
		return
	}
	copied := make([]ContainerSample, len(samples))
	copy(copied, samples)
	go func() {
		defer s.metricInFly.Store(false)
		ctx, cancel := context.WithTimeout(context.Background(), otlpExportTimeout)
		defer cancel()
		if err := pipe.export(ctx, copied); err != nil {
			s.localLog.Warn("OTLP 容器指标上报失败", "error", err.Error())
		}
	}()
}

// Shutdown 优雅刷出缓冲日志并关闭当前所有 OTLP 导出器。
func (s *Service) Shutdown(ctx context.Context) error {
	s.mu.Lock()
	s.closed = true
	oldLogs := s.activeLogs
	oldMetr := s.activeMetr
	s.activeLogs = nil
	s.activeMetr = nil
	if s.dynHandler != nil {
		s.dynHandler.SetRemote(nil, slog.LevelInfo)
	}
	s.mu.Unlock()

	shutCtx, cancel := context.WithTimeout(ctx, otlpShutdownTimeout)
	defer cancel()
	var firstErr error
	if err := oldLogs.shutdown(shutCtx); err != nil && firstErr == nil {
		firstErr = err
	}
	if err := oldMetr.shutdown(shutCtx); err != nil && firstErr == nil {
		firstErr = err
	}
	return firstErr
}

// applyLocked 按配置重建并原子切换日志与指标流水线，旧流水线在切换后优雅关闭。
func (s *Service) applyLocked(ctx context.Context, cfg Config, sec secrets) error {
	if s.closed {
		return nil
	}
	var (
		nextLogs *logPipeline
		nextMetr *metricsPipeline
		err      error
	)
	if cfg.logsActive() && s.dynHandler != nil {
		nextLogs, err = newLogPipeline(ctx, cfg, sec, s.hubVersion)
		if err != nil {
			return err
		}
	}
	if cfg.metricsActive() {
		nextMetr, err = newMetricsPipeline(ctx, cfg, sec, s.hubVersion)
		if err != nil {
			_ = nextLogs.shutdown(ctx)
			return err
		}
	}

	oldLogs := s.activeLogs
	oldMetr := s.activeMetr
	s.activeLogs = nextLogs
	s.activeMetr = nextMetr

	if s.dynHandler != nil {
		if nextLogs != nil {
			s.dynHandler.SetRemote(nextLogs.handler, nextLogs.level)
		} else {
			s.dynHandler.SetRemote(nil, slog.LevelInfo)
		}
	}

	// 在后台优雅关闭旧 Exporter，避免阻塞保存接口响应。
	if oldLogs != nil || oldMetr != nil {
		go func(l *logPipeline, m *metricsPipeline) {
			shutCtx, cancel := context.WithTimeout(context.Background(), otlpShutdownTimeout)
			defer cancel()
			if err := l.shutdown(shutCtx); err != nil {
				s.localLog.Warn("关闭旧 OTLP 日志导出器失败", "error", err.Error())
			}
			if err := m.shutdown(shutCtx); err != nil {
				s.localLog.Warn("关闭旧 OTLP 指标导出器失败", "error", err.Error())
			}
		}(oldLogs, oldMetr)
	}
	return nil
}

func (s *Service) load(ctx context.Context) (store.TelemetryConfig, Config, secrets, error) {
	row, err := s.db.GetTelemetryConfig(ctx)
	cfg := DefaultConfig()
	if err != nil {
		return row, cfg, secrets{}, err
	}
	if row.ConfigJSON != "" && row.ConfigJSON != "{}" {
		if err := json.Unmarshal([]byte(row.ConfigJSON), &cfg); err != nil {
			return row, cfg, secrets{}, errors.New("可观测性配置内容损坏")
		}
	}
	cfg = normalizeConfig(cfg)
	sec, err := s.unseal(row.SecretsCiphertext)
	return row, cfg, sec, err
}

func (s *Service) seal(value secrets) (string, error) {
	raw, err := json.Marshal(value)
	if err != nil {
		return "", err
	}
	nonce := make([]byte, s.aead.NonceSize())
	if _, err = rand.Read(nonce); err != nil {
		return "", err
	}
	sealed := s.aead.Seal(nonce, nonce, raw, []byte(secretsAAD))
	return "v1:" + base64.RawStdEncoding.EncodeToString(sealed), nil
}

func (s *Service) unseal(value string) (secrets, error) {
	var out secrets
	if value == "" {
		return out, nil
	}
	if len(value) < 3 || value[:3] != "v1:" {
		return out, errors.New("可观测性鉴权凭据格式无效")
	}
	raw, err := base64.RawStdEncoding.DecodeString(value[3:])
	if err != nil || len(raw) < s.aead.NonceSize() {
		return out, errors.New("可观测性鉴权凭据格式无效")
	}
	n := s.aead.NonceSize()
	plain, err := s.aead.Open(nil, raw[:n], raw[n:], []byte(secretsAAD))
	if err != nil {
		return out, errors.New("可观测性鉴权凭据无法解密，请恢复原主密钥")
	}
	if json.Unmarshal(plain, &out) != nil {
		return out, errors.New("可观测性鉴权凭据内容无效")
	}
	return out, nil
}

func configView(version int64, cfg Config, sec secrets) ConfigView {
	return ConfigView{
		Version:          version,
		Config:           cfg,
		HasAuthorization: sec.Authorization != "",
	}
}

func stringsTrimAuth(s string) string {
	// 允许用户粘贴时前后带空格/制表符，自动修剪但不破坏内部 "Basic xxx" 的空格。
	for len(s) > 0 && (s[0] == ' ' || s[0] == '\t') {
		s = s[1:]
	}
	for len(s) > 0 && (s[len(s)-1] == ' ' || s[len(s)-1] == '\t') {
		s = s[:len(s)-1]
	}
	return s
}
