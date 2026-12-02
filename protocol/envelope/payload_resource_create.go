package envelope

// payload_resource_create.go 定义单机资源创建与基础编辑（新建网络 / 新建存储卷 / 镜像打标签）的协议载荷。

// NetworkCreatePayload 是 network.create 的请求载荷。
type NetworkCreatePayload struct {
	Name       string            `json:"name"`
	Driver     string            `json:"driver,omitempty"`
	Subnet     string            `json:"subnet,omitempty"`
	Gateway    string            `json:"gateway,omitempty"`
	Internal   bool              `json:"internal,omitempty"`
	Attachable bool              `json:"attachable,omitempty"`
	Labels     map[string]string `json:"labels,omitempty"`
}

// NetworkCreateResult 是 network.create 的应答载荷。
type NetworkCreateResult struct {
	ID      string `json:"id"`
	Name    string `json:"name"`
	Warning string `json:"warning,omitempty"`
}

// VolumeCreatePayload 是 volume.create 的请求载荷。
type VolumeCreatePayload struct {
	Name   string            `json:"name"`
	Driver string            `json:"driver,omitempty"`
	Labels map[string]string `json:"labels,omitempty"`
}

// VolumeCreateResult 是 volume.create 的应答载荷。
type VolumeCreateResult struct {
	Name       string `json:"name"`
	Driver     string `json:"driver"`
	Mountpoint string `json:"mountpoint,omitempty"`
}

// ImageTagPayload 是 image.tag 的请求载荷。
type ImageTagPayload struct {
	ImageID string `json:"image_id"`
	Repo    string `json:"repo"`
	Tag     string `json:"tag,omitempty"`
}

// ImageTagResult 是 image.tag 的应答载荷。
type ImageTagResult struct {
	ImageID string `json:"image_id"`
	Repo    string `json:"repo"`
	Tag     string `json:"tag"`
}

// NetworkConnectPayload 是 network.connect 的请求载荷。
type NetworkConnectPayload struct {
	NetworkID   string   `json:"network_id"`
	ContainerID string   `json:"container_id"`
	Aliases     []string `json:"aliases,omitempty"`
	IPv4Address string   `json:"ipv4_address,omitempty"`
}

// NetworkDisconnectPayload 是 network.disconnect 的请求载荷。
type NetworkDisconnectPayload struct {
	NetworkID   string `json:"network_id"`
	ContainerID string `json:"container_id"`
	Force       bool   `json:"force,omitempty"`
}

// NetworkAttachResult 是 network.connect / network.disconnect 的应答载荷。
type NetworkAttachResult struct {
	NetworkID   string `json:"network_id"`
	ContainerID string `json:"container_id"`
	Connected   bool   `json:"connected"`
}
