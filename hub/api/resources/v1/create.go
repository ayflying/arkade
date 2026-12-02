package v1

import "github.com/gogf/gf/v2/frame/g"

// CreateNetworkReq 在指定服务器上创建容器网络。
type CreateNetworkReq struct {
	g.Meta  `path:"/api/agents/{agentID}/networks" method:"post" tags:"Resources"`
	AgentID string `json:"-" in:"path"`
}

type CreateNetworkInput struct {
	Name       string            `json:"name"`
	Driver     string            `json:"driver,omitempty"`
	Subnet     string            `json:"subnet,omitempty"`
	Gateway    string            `json:"gateway,omitempty"`
	Internal   bool              `json:"internal,omitempty"`
	Attachable bool              `json:"attachable,omitempty"`
	Labels     map[string]string `json:"labels,omitempty"`
}

type CreateNetworkRes struct {
	ID      string `json:"id"`
	Name    string `json:"name"`
	Warning string `json:"warning,omitempty"`
}

// CreateVolumeReq 在指定服务器上创建存储卷。
type CreateVolumeReq struct {
	g.Meta  `path:"/api/agents/{agentID}/volumes" method:"post" tags:"Resources"`
	AgentID string `json:"-" in:"path"`
}

type CreateVolumeInput struct {
	Name   string            `json:"name"`
	Driver string            `json:"driver,omitempty"`
	Labels map[string]string `json:"labels,omitempty"`
}

type CreateVolumeRes struct {
	Name       string `json:"name"`
	Driver     string `json:"driver"`
	Mountpoint string `json:"mountpoint,omitempty"`
}

// TagImageReq 为已有镜像添加新标签。
type TagImageReq struct {
	g.Meta  `path:"/api/agents/{agentID}/images/{imageID}/tag" method:"post" tags:"Resources"`
	AgentID string `json:"-" in:"path"`
	ImageID string `json:"-" in:"path"`
}

type TagImageInput struct {
	Repo string `json:"repo"`
	Tag  string `json:"tag,omitempty"`
}

type TagImageRes struct {
	ImageID string `json:"image_id"`
	Repo    string `json:"repo"`
	Tag     string `json:"tag"`
}

// ConnectNetworkReq 将容器接入指定网络。
type ConnectNetworkReq struct {
	g.Meta    `path:"/api/agents/{agentID}/networks/{networkID}/connect" method:"post" tags:"Resources"`
	AgentID   string `json:"-" in:"path"`
	NetworkID string `json:"-" in:"path"`
}

type ConnectNetworkInput struct {
	ContainerID string   `json:"container_id"`
	Aliases     []string `json:"aliases,omitempty"`
	IPv4Address string   `json:"ipv4_address,omitempty"`
}

// DisconnectNetworkReq 将容器从指定网络断开。
type DisconnectNetworkReq struct {
	g.Meta    `path:"/api/agents/{agentID}/networks/{networkID}/disconnect" method:"post" tags:"Resources"`
	AgentID   string `json:"-" in:"path"`
	NetworkID string `json:"-" in:"path"`
}

type DisconnectNetworkInput struct {
	ContainerID string `json:"container_id"`
	Force       bool   `json:"force,omitempty"`
}

type NetworkAttachRes struct {
	NetworkID   string `json:"network_id"`
	ContainerID string `json:"container_id"`
	Connected   bool   `json:"connected"`
}
