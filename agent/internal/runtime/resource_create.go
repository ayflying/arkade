package runtime

// resource_create.go 实现单机资源创建与镜像打标签（POST /networks/create、POST /volumes/create、POST /images/{id}/tag）。
//
// 以可选接口 ResourceCreator 暴露给上层 handler，避免改动 Runtime 核心接口导致所有历史测试桩破裂。

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"strings"
)

// NetworkCreateOptions 描述新建网络的参数。
type NetworkCreateOptions struct {
	Name       string
	Driver     string
	Subnet     string
	Gateway    string
	Internal   bool
	Attachable bool
	Labels     map[string]string
}

// NetworkCreateResult 是引擎返回的新建网络结果。
type NetworkCreateResult struct {
	ID      string
	Name    string
	Warning string
}

// VolumeCreateOptions 描述新建存储卷的参数。
type VolumeCreateOptions struct {
	Name   string
	Driver string
	Labels map[string]string
}

// VolumeCreateResult 是引擎返回的新建存储卷结果。
type VolumeCreateResult struct {
	Name       string
	Driver     string
	Mountpoint string
}

// ResourceCreator 是单机资源创建与镜像打标签的可选扩展接口。
type ResourceCreator interface {
	CreateNetwork(ctx context.Context, opts NetworkCreateOptions) (NetworkCreateResult, error)
	CreateVolume(ctx context.Context, opts VolumeCreateOptions) (VolumeCreateResult, error)
	TagImage(ctx context.Context, imageID, repo, tag string) error
}

var _ ResourceCreator = (*engine)(nil)

type dockerNetworkCreateReq struct {
	Name       string            `json:"Name"`
	Driver     string            `json:"Driver,omitempty"`
	Internal   bool              `json:"Internal,omitempty"`
	Attachable bool              `json:"Attachable,omitempty"`
	IPAM       *dockerIPAM       `json:"IPAM,omitempty"`
	Labels     map[string]string `json:"Labels,omitempty"`
}

type dockerIPAM struct {
	Driver string             `json:"Driver,omitempty"`
	Config []dockerIPAMConfig `json:"Config,omitempty"`
}

type dockerIPAMConfig struct {
	Subnet  string `json:"Subnet,omitempty"`
	Gateway string `json:"Gateway,omitempty"`
}

type dockerNetworkCreateResp struct {
	ID      string `json:"Id"`
	Warning string `json:"Warning"`
}

// CreateNetwork 调用 POST /networks/create 创建容器网络。
func (e *engine) CreateNetwork(ctx context.Context, opts NetworkCreateOptions) (NetworkCreateResult, error) {
	name := strings.TrimSpace(opts.Name)
	if name == "" {
		return NetworkCreateResult{}, errors.New("网络名称不能为空")
	}
	driver := strings.TrimSpace(opts.Driver)
	if driver == "" {
		driver = "bridge"
	}
	reqBody := dockerNetworkCreateReq{
		Name:       name,
		Driver:     driver,
		Internal:   opts.Internal,
		Attachable: opts.Attachable,
		Labels:     opts.Labels,
	}
	subnet := strings.TrimSpace(opts.Subnet)
	gateway := strings.TrimSpace(opts.Gateway)
	if subnet != "" || gateway != "" {
		if subnet == "" {
			return NetworkCreateResult{}, errors.New("指定网关时必须同时提供子网（CIDR，例如 172.30.0.0/24）")
		}
		reqBody.IPAM = &dockerIPAM{
			Driver: "default",
			Config: []dockerIPAMConfig{{Subnet: subnet, Gateway: gateway}},
		}
	}

	raw, err := json.Marshal(reqBody)
	if err != nil {
		return NetworkCreateResult{}, fmt.Errorf("编码网络创建请求失败: %w", err)
	}
	data, err := e.client.do(ctx, "POST", pathNetworks+"/create", bytes.NewReader(raw))
	if err != nil {
		return NetworkCreateResult{}, translateCreateError(err, "网络")
	}
	var resp dockerNetworkCreateResp
	if len(data) > 0 {
		_ = json.Unmarshal(data, &resp)
	}
	return NetworkCreateResult{
		ID:      resp.ID,
		Name:    name,
		Warning: strings.TrimSpace(resp.Warning),
	}, nil
}

type dockerVolumeCreateReq struct {
	Name   string            `json:"Name"`
	Driver string            `json:"Driver,omitempty"`
	Labels map[string]string `json:"Labels,omitempty"`
}

type dockerVolumeCreateResp struct {
	Name       string `json:"Name"`
	Driver     string `json:"Driver"`
	Mountpoint string `json:"Mountpoint"`
}

// CreateVolume 调用 POST /volumes/create 创建具名存储卷。
func (e *engine) CreateVolume(ctx context.Context, opts VolumeCreateOptions) (VolumeCreateResult, error) {
	name := strings.TrimSpace(opts.Name)
	if name == "" {
		return VolumeCreateResult{}, errors.New("存储卷名称不能为空")
	}
	driver := strings.TrimSpace(opts.Driver)
	if driver == "" {
		driver = "local"
	}
	raw, err := json.Marshal(dockerVolumeCreateReq{
		Name:   name,
		Driver: driver,
		Labels: opts.Labels,
	})
	if err != nil {
		return VolumeCreateResult{}, fmt.Errorf("编码存储卷创建请求失败: %w", err)
	}
	data, err := e.client.do(ctx, "POST", pathVolumes+"/create", bytes.NewReader(raw))
	if err != nil {
		return VolumeCreateResult{}, translateCreateError(err, "存储卷")
	}
	var resp dockerVolumeCreateResp
	if len(data) > 0 {
		_ = json.Unmarshal(data, &resp)
	}
	if resp.Name == "" {
		resp.Name = name
	}
	if resp.Driver == "" {
		resp.Driver = driver
	}
	return VolumeCreateResult{
		Name:       resp.Name,
		Driver:     resp.Driver,
		Mountpoint: resp.Mountpoint,
	}, nil
}

// TagImage 调用 POST /images/{name}/tag 为本地已有镜像添加新标签。
func (e *engine) TagImage(ctx context.Context, imageID, repo, tag string) error {
	ref := strings.TrimSpace(imageID)
	repo = strings.TrimSpace(repo)
	tag = strings.TrimSpace(tag)
	if ref == "" {
		return errors.New("镜像 ID 不能为空")
	}
	if repo == "" {
		return errors.New("目标仓库名不能为空")
	}
	if tag == "" {
		tag = "latest"
	}
	q := url.Values{}
	q.Set("repo", repo)
	q.Set("tag", tag)
	endpoint := pathImagePrefix + url.PathEscape(ref) + "/tag?" + q.Encode()
	if _, err := e.client.do(ctx, "POST", endpoint, nil); err != nil {
		return translateCreateError(err, "镜像")
	}
	return nil
}

// translateCreateError 翻译创建/打标签阶段的引擎 HTTP 错误。
//
// 与删除场景（translateResourceError）区分：创建阶段返回 409 代表名称或配置冲突，
// 必须包装 ErrContainerConflict，让上层映射到 HTTP 409 Conflict，而不是误报"正被使用无法删除"或 503。
func translateCreateError(err error, kind string) error {
	if err == nil {
		return nil
	}
	var se *statusError
	if !errors.As(err, &se) {
		return err
	}
	switch se.Status {
	case 404:
		return fmt.Errorf("%w: %s不存在", ErrNotFound, kind)
	case 409:
		return fmt.Errorf("%w: %s已存在或与现有资源冲突：%s", ErrContainerConflict, kind, se.Body)
	default:
		return err
	}
}
