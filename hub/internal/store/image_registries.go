package store

// image_registries.go 负责镜像仓库授权配置的持久化读写与 CAS 并发控制。

import (
	"context"
	"strings"
	"time"

	"github.com/gogf/gf/v2/database/gdb"
)

const tableImageRegistries = "image_registries"

// ImageRegistry 是数据库中的一条镜像仓库配置记录。
// PasswordCiphertext 为 Hub 主密钥 AEAD 加密后的密文，绝不回显给前端或审计日志。
type ImageRegistry struct {
	ID                 string
	Name               string
	Kind               string
	ServerAddress      string
	Username           string
	PasswordCiphertext string
	RewritePrefix      string
	RewriteTarget      string
	Enabled            bool
	Version            int64
	CreatedAt          time.Time
	UpdatedAt          time.Time
}

type imageRegistryRow struct {
	ID                 string `orm:"id"`
	Name               string `orm:"name"`
	Kind               string `orm:"kind"`
	ServerAddress      string `orm:"server_address"`
	Username           string `orm:"username"`
	PasswordCiphertext string `orm:"password_ciphertext"`
	RewritePrefix      string `orm:"rewrite_prefix"`
	RewriteTarget      string `orm:"rewrite_target"`
	Enabled            int    `orm:"enabled"`
	Version            int64  `orm:"version"`
	CreatedAt          int64  `orm:"created_at"`
	UpdatedAt          int64  `orm:"updated_at"`
}

func imageRegistryFrom(r imageRegistryRow) ImageRegistry {
	return ImageRegistry{
		ID:                 r.ID,
		Name:               r.Name,
		Kind:               r.Kind,
		ServerAddress:      r.ServerAddress,
		Username:           r.Username,
		PasswordCiphertext: r.PasswordCiphertext,
		RewritePrefix:      r.RewritePrefix,
		RewriteTarget:      r.RewriteTarget,
		Enabled:            r.Enabled != 0,
		Version:            r.Version,
		CreatedAt:          unixToTime(r.CreatedAt),
		UpdatedAt:          unixToTime(r.UpdatedAt),
	}
}

// ListImageRegistries 按创建时间与名称列出全部镜像仓库配置。
func (d *DB) ListImageRegistries(ctx context.Context) ([]ImageRegistry, error) {
	var rows []imageRegistryRow
	err := scanAll(ctx, d.gdb.Model(tableImageRegistries).Order("created_at ASC, id ASC"), &rows)
	if err != nil {
		return nil, err
	}
	out := make([]ImageRegistry, 0, len(rows))
	for _, r := range rows {
		out = append(out, imageRegistryFrom(r))
	}
	return out, nil
}

// GetImageRegistry 按 ID 读取单条镜像仓库配置。
func (d *DB) GetImageRegistry(ctx context.Context, id string) (ImageRegistry, error) {
	var row imageRegistryRow
	err := scanOne(ctx, d.gdb.Model(tableImageRegistries).Where("id", id), &row)
	return imageRegistryFrom(row), err
}

// SaveImageRegistry 新建或按 CAS 版本号更新一条镜像仓库配置。
// expectedVersion == 0 表示新建（写入 version=1）；> 0 表示更新并要求版本匹配。
func (d *DB) SaveImageRegistry(ctx context.Context, rec ImageRegistry, expectedVersion int64) error {
	return d.TxModel(ctx, func(ctx context.Context, tx gdb.TX) error {
		// 名称按大小写不敏感唯一，便于运维识别，避免同名冲突。
		dupQuery := tx.Model(tableImageRegistries).Ctx(ctx).Where("LOWER(name) = ?", strings.ToLower(rec.Name))
		if expectedVersion > 0 {
			dupQuery = dupQuery.WhereNot("id", rec.ID)
		}
		dupCount, err := dupQuery.Count()
		if err != nil {
			return err
		}
		if dupCount > 0 {
			return ErrDuplicate
		}

		data := gdb.Map{
			"name":                rec.Name,
			"kind":                rec.Kind,
			"server_address":      rec.ServerAddress,
			"username":            rec.Username,
			"password_ciphertext": rec.PasswordCiphertext,
			"rewrite_prefix":      rec.RewritePrefix,
			"rewrite_target":      rec.RewriteTarget,
			"enabled":             boolToInt(rec.Enabled),
			"version":             expectedVersion + 1,
			"updated_at":          timeToUnix(rec.UpdatedAt),
		}
		m := tx.Model(tableImageRegistries).Ctx(ctx)
		if expectedVersion == 0 {
			data["id"] = rec.ID
			data["created_at"] = timeToUnix(rec.CreatedAt)
			_, err := m.Data(data).Insert()
			return normalizeExecError(err, "创建镜像仓库")
		}
		var previous imageRegistryRow
		if err := scanOne(ctx, tx.Model(tableImageRegistries).Where("id", rec.ID), &previous); err != nil {
			return err
		}
		if previous.Version != expectedVersion {
			return ErrConflict
		}
		result, err := m.Where("id", rec.ID).Where("version", expectedVersion).Data(data).Update()
		if err != nil {
			return normalizeExecError(err, "更新镜像仓库")
		}
		n, err := result.RowsAffected()
		if err != nil {
			return err
		}
		if n == 0 {
			return ErrConflict
		}
		return nil
	})
}

// DeleteImageRegistry 按 ID 删除镜像仓库配置。
func (d *DB) DeleteImageRegistry(ctx context.Context, id string) error {
	result, err := d.gdb.Model(tableImageRegistries).Ctx(ctx).Where("id", id).Delete()
	if err != nil {
		return normalizeExecError(err, "删除镜像仓库")
	}
	n, err := result.RowsAffected()
	if err != nil {
		return err
	}
	if n == 0 {
		return ErrNotFound
	}
	return nil
}
