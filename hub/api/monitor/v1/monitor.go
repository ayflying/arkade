package v1

import (
	"arkade/hub/internal/monitor"
	"arkade/hub/internal/store"
	"github.com/gogf/gf/v2/frame/g"
)

type ConfigReq struct {
	g.Meta `path:"/api/monitor/config" method:"get"`
}
type ConfigRes = monitor.ConfigView
type UpdateReq struct {
	g.Meta `path:"/api/monitor/config" method:"put"`
}
type UpdateRes = monitor.ConfigView
type TestReq struct {
	g.Meta `path:"/api/monitor/test" method:"post"`
}
type TestRes struct {
	OK bool `json:"ok"`
}
type StatusReq struct {
	g.Meta `path:"/api/monitor/status" method:"get"`
}
type StatusRes struct {
	Metrics    []monitor.Metric        `json:"metrics"`
	Incidents  []store.MonitorIncident `json:"incidents"`
	Deliveries []store.MonitorDelivery `json:"deliveries"`
}

// 多实例通知通道管理接口（同类型可添加多个，独立增删改、启停、测试）
type CreateChannelReq struct {
	g.Meta `path:"/api/monitor/channels" method:"post"`
}
type ChannelMutationRes struct {
	Version      int64                     `json:"version"`
	Channel      *monitor.ChannelItemView  `json:"channel,omitempty"`
	ChannelItems []monitor.ChannelItemView `json:"channel_items"`
}
type UpdateChannelReq struct {
	g.Meta    `path:"/api/monitor/channels/{channelID}" method:"put"`
	ChannelID string `json:"-" in:"path"`
}
type ToggleChannelReq struct {
	g.Meta    `path:"/api/monitor/channels/{channelID}/toggle" method:"patch"`
	ChannelID string `json:"-" in:"path"`
}
type DeleteChannelReq struct {
	g.Meta    `path:"/api/monitor/channels/{channelID}" method:"delete"`
	ChannelID string `json:"-" in:"path"`
}
type TestChannelReq struct {
	g.Meta    `path:"/api/monitor/channels/{channelID}/test" method:"post"`
	ChannelID string `json:"-" in:"path"`
}
