// =================================================================================
// Code generated and maintained by GoFrame CLI tool. DO NOT EDIT.
// =================================================================================

package do

import (
	"github.com/gogf/gf/v2/frame/g"
)

// TelemetryConfig is the golang structure of table telemetry_config for DAO operations like Where/Data.
type TelemetryConfig struct {
	g.Meta            `orm:"table:telemetry_config, do:true"`
	Id                any //
	ConfigJson        any //
	SecretsCiphertext any //
	Version           any //
}
