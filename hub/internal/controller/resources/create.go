package resources

// create.go 实现单机资源创建（网络 / 存储卷）与镜像手动打标签的 Hub 控制器方法。

import (
	"context"
	"net/netip"
	"regexp"
	"strings"

	api "arkade/hub/api/resources/v1"
	"arkade/hub/internal/controller"
	"arkade/hub/internal/httpwire"
	"arkade/hub/internal/user"
	"arkade/protocol/envelope"
)

var validResourceNameRe = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_.-]{0,127}$`)

func decodeResourceJSON[T any](ctx context.Context, out *T) error {
	raw := httpwire.RestoreRawBody(ctx)
	if raw == nil {
		return controller.Failure("bad_request", "请求体不能为空")
	}
	if err := httpwire.DecodeJSON(raw, out); err != nil {
		return controller.Failure("bad_request", "请求体格式无效: "+err.Error())
	}
	return nil
}

// CreateNetwork 在目标服务器上创建容器网络（要求 manage 权限）。
func (c *Controller) CreateNetwork(ctx context.Context, req *api.CreateNetworkReq) (*api.CreateNetworkRes, error) {
	if err := c.access.Require(ctx, req.AgentID, user.PermManage); err != nil {
		return nil, err
	}
	var in api.CreateNetworkInput
	if err := decodeResourceJSON(ctx, &in); err != nil {
		return nil, err
	}
	name := strings.TrimSpace(in.Name)
	if !validResourceNameRe.MatchString(name) {
		return nil, controller.Failure("bad_request", "网络名称仅支持字母、数字、点、下划线与短横线（1-128 字符）")
	}
	driver := strings.TrimSpace(in.Driver)
	if driver == "" {
		driver = "bridge"
	}
	switch driver {
	case "bridge", "overlay", "macvlan", "ipvlan":
	default:
		return nil, controller.Failure("bad_request", "不支持的网络驱动（支持 bridge / overlay / macvlan / ipvlan）")
	}
	subnet := strings.TrimSpace(in.Subnet)
	gateway := strings.TrimSpace(in.Gateway)
	if subnet != "" {
		if _, err := netip.ParsePrefix(subnet); err != nil {
			return nil, controller.Failure("bad_request", "子网 CIDR 格式不合法（例如 172.30.0.0/24）")
		}
	}
	if gateway != "" {
		if subnet == "" {
			return nil, controller.Failure("bad_request", "指定网关时必须同时提供子网 CIDR")
		}
		if _, err := netip.ParseAddr(gateway); err != nil {
			return nil, controller.Failure("bad_request", "网关 IP 格式不合法")
		}
	}

	out, ce := c.deps.Ops.CreateNetwork(ctx, req.AgentID, envelope.NetworkCreatePayload{
		Name:       name,
		Driver:     driver,
		Subnet:     subnet,
		Gateway:    gateway,
		Internal:   in.Internal,
		Attachable: in.Attachable,
		Labels:     in.Labels,
	})
	if ce != nil {
		return nil, controller.ConnectionError(ce)
	}
	controller.Status(ctx, 201)
	return &api.CreateNetworkRes{ID: out.ID, Name: out.Name, Warning: out.Warning}, nil
}

// CreateVolume 在目标服务器上创建具名存储卷（要求 manage 权限）。
func (c *Controller) CreateVolume(ctx context.Context, req *api.CreateVolumeReq) (*api.CreateVolumeRes, error) {
	if err := c.access.Require(ctx, req.AgentID, user.PermManage); err != nil {
		return nil, err
	}
	var in api.CreateVolumeInput
	if err := decodeResourceJSON(ctx, &in); err != nil {
		return nil, err
	}
	name := strings.TrimSpace(in.Name)
	if !validResourceNameRe.MatchString(name) {
		return nil, controller.Failure("bad_request", "存储卷名称仅支持字母、数字、点、下划线与短横线（1-128 字符）")
	}
	driver := strings.TrimSpace(in.Driver)
	if driver == "" {
		driver = "local"
	}
	out, ce := c.deps.Ops.CreateVolume(ctx, req.AgentID, envelope.VolumeCreatePayload{
		Name:   name,
		Driver: driver,
		Labels: in.Labels,
	})
	if ce != nil {
		return nil, controller.ConnectionError(ce)
	}
	controller.Status(ctx, 201)
	return &api.CreateVolumeRes{Name: out.Name, Driver: out.Driver, Mountpoint: out.Mountpoint}, nil
}

// TagImage 为目标服务器上的本地镜像添加新标签（要求 manage 权限）。
func (c *Controller) TagImage(ctx context.Context, req *api.TagImageReq) (*api.TagImageRes, error) {
	if err := c.access.Require(ctx, req.AgentID, user.PermManage); err != nil {
		return nil, err
	}
	imageID := strings.TrimSpace(req.ImageID)
	if imageID == "" {
		return nil, controller.Failure("bad_request", "镜像 ID 不能为空")
	}
	var in api.TagImageInput
	if err := decodeResourceJSON(ctx, &in); err != nil {
		return nil, err
	}
	repo := strings.TrimSpace(in.Repo)
	tag := strings.TrimSpace(in.Tag)
	if repo == "" || strings.ContainsAny(repo, " \t\r\n") {
		return nil, controller.Failure("bad_request", "目标仓库名不能为空且不能包含空白字符")
	}
	if tag == "" {
		tag = "latest"
	}
	if strings.ContainsAny(tag, " \t\r\n/:") {
		return nil, controller.Failure("bad_request", "标签格式不合法")
	}
	out, ce := c.deps.Ops.TagImage(ctx, req.AgentID, envelope.ImageTagPayload{
		ImageID: imageID,
		Repo:    repo,
		Tag:     tag,
	})
	if ce != nil {
		return nil, controller.ConnectionError(ce)
	}
	return &api.TagImageRes{ImageID: out.ImageID, Repo: out.Repo, Tag: out.Tag}, nil
}
