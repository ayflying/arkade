package v1

import (
	"arkade/hub/internal/telemetry"
	"github.com/gogf/gf/v2/frame/g"
)

type ConfigReq struct {
	g.Meta `path:"/api/telemetry/config" method:"get"`
}
type ConfigRes = telemetry.ConfigView

type UpdateReq struct {
	g.Meta `path:"/api/telemetry/config" method:"put"`
}
type UpdateRes = telemetry.ConfigView
