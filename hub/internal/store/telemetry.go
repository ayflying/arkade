package store

import (
	"context"
	"math"

	"github.com/gogf/gf/v2/errors/gerror"

	"arkade/hub/internal/dao"
	"arkade/hub/internal/model/do"
	"arkade/hub/internal/model/entity"
)

const (
	// MaxTelemetryConfigBytes 限制可观测性配置 JSON 体积，避免异常大请求撑爆单行字段。
	MaxTelemetryConfigBytes = 16 << 10
	// MaxTelemetrySecretsBytes 限制加密凭据密文体积。
	MaxTelemetrySecretsBytes = 16 << 10
)

// TelemetryConfig 是 telemetry_config 单行持久化记录。
type TelemetryConfig struct {
	ConfigJSON        string
	SecretsCiphertext string
	Version           int64
}

// GetTelemetryConfig 读取可观测性上报配置。
func (d *DB) GetTelemetryConfig(ctx context.Context) (TelemetryConfig, error) {
	var e entity.TelemetryConfig
	err := scanOne(ctx, d.gdb.Model(dao.TelemetryConfig.Table()).Where(dao.TelemetryConfig.Columns().Id, 1), &e)
	return TelemetryConfig{
		ConfigJSON:        e.ConfigJson,
		SecretsCiphertext: e.SecretsCiphertext,
		Version:           e.Version,
	}, err
}

// UpdateTelemetryConfig 使用乐观锁原子更新可观测性配置并递增版本号。
func (d *DB) UpdateTelemetryConfig(ctx context.Context, value TelemetryConfig, expected int64) error {
	if len(value.ConfigJSON) > MaxTelemetryConfigBytes || len(value.SecretsCiphertext) > MaxTelemetrySecretsBytes {
		return gerror.New("telemetry configuration payload exceeds size limit")
	}
	if expected < 1 || expected == math.MaxInt64 {
		return ErrConflict
	}
	c := dao.TelemetryConfig.Columns()
	result, err := d.gdb.Model(dao.TelemetryConfig.Table()).Ctx(ctx).
		Where(c.Id, 1).
		Where(c.Version, expected).
		Data(do.TelemetryConfig{
			ConfigJson:        value.ConfigJSON,
			SecretsCiphertext: value.SecretsCiphertext,
			Version:           expected + 1,
		}).Update()
	if err != nil {
		return normalizeExecError(err, "更新可观测性上报配置")
	}
	n, err := result.RowsAffected()
	if err != nil {
		return gerror.Wrap(err, "确认可观测性上报配置更新失败")
	}
	if n == 0 {
		return ErrConflict
	}
	return nil
}
