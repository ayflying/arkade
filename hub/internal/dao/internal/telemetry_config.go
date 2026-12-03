// ==========================================================================
// Code generated and maintained by GoFrame CLI tool. DO NOT EDIT.
// ==========================================================================

package internal

import (
	"context"

	"github.com/gogf/gf/v2/database/gdb"
	"github.com/gogf/gf/v2/frame/g"
)

// TelemetryConfigDao is the data access object for the table telemetry_config.
type TelemetryConfigDao struct {
	table    string                 // table is the underlying table name of the DAO.
	group    string                 // group is the database configuration group name of the current DAO.
	columns  TelemetryConfigColumns // columns contains all the column names of Table for convenient usage.
	handlers []gdb.ModelHandler     // handlers for customized model modification.
}

// TelemetryConfigColumns defines and stores column names for the table telemetry_config.
type TelemetryConfigColumns struct {
	Id                string //
	ConfigJson        string //
	SecretsCiphertext string //
	Version           string //
}

// telemetryConfigColumns holds the columns for the table telemetry_config.
var telemetryConfigColumns = TelemetryConfigColumns{
	Id:                "id",
	ConfigJson:        "config_json",
	SecretsCiphertext: "secrets_ciphertext",
	Version:           "version",
}

// NewTelemetryConfigDao creates and returns a new DAO object for table data access.
func NewTelemetryConfigDao(handlers ...gdb.ModelHandler) *TelemetryConfigDao {
	return &TelemetryConfigDao{
		group:    "default",
		table:    "telemetry_config",
		columns:  telemetryConfigColumns,
		handlers: handlers,
	}
}

// DB retrieves and returns the underlying raw database management object of the current DAO.
func (dao *TelemetryConfigDao) DB() gdb.DB {
	return g.DB(dao.group)
}

// Table returns the table name of the current DAO.
func (dao *TelemetryConfigDao) Table() string {
	return dao.table
}

// Columns returns all column names of the current DAO.
func (dao *TelemetryConfigDao) Columns() TelemetryConfigColumns {
	return dao.columns
}

// Group returns the database configuration group name of the current DAO.
func (dao *TelemetryConfigDao) Group() string {
	return dao.group
}

// Ctx creates and returns a Model for the current DAO. It automatically sets the context for the current operation.
func (dao *TelemetryConfigDao) Ctx(ctx context.Context) *gdb.Model {
	model := dao.DB().Model(dao.table)
	for _, handler := range dao.handlers {
		model = handler(model)
	}
	return model.Safe().Ctx(ctx)
}

// Transaction wraps the transaction logic using function f.
func (dao *TelemetryConfigDao) Transaction(ctx context.Context, f func(ctx context.Context, tx gdb.TX) error) (err error) {
	return dao.Ctx(ctx).Transaction(ctx, f)
}
