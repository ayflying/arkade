package resources

// network_attach.go 实现容器网络热接入与断开的 Hub 控制器方法。

import (
	"context"
	"net/netip"
	"strings"

	api "arkade/hub/api/resources/v1"
	"arkade/hub/internal/controller"
	"arkade/hub/internal/user"
	"arkade/protocol/envelope"
)

// ConnectNetwork 将容器接入指定网络（要求 manage 权限）。
func (c *Controller) ConnectNetwork(ctx context.Context, req *api.ConnectNetworkReq) (*api.NetworkAttachRes, error) {
	if err := c.access.Require(ctx, req.AgentID, user.PermManage); err != nil {
		return nil, err
	}
	netID := strings.TrimSpace(req.NetworkID)
	if netID == "" {
		return nil, controller.Failure("bad_request", "网络标识不能为空")
	}
	var in api.ConnectNetworkInput
	if err := decodeResourceJSON(ctx, &in); err != nil {
		return nil, err
	}
	cid := strings.TrimSpace(in.ContainerID)
	if cid == "" {
		return nil, controller.Failure("bad_request", "容器标识不能为空")
	}

	ipv4 := strings.TrimSpace(in.IPv4Address)
	if ipv4 != "" {
		addr, err := netip.ParseAddr(ipv4)
		if err != nil || !addr.Is4() {
			return nil, controller.Failure("bad_request", "静态 IPv4 地址格式不合法")
		}
	}

	var aliases []string
	seen := make(map[string]struct{}, len(in.Aliases))
	for _, raw := range in.Aliases {
		a := strings.TrimSpace(raw)
		if a == "" {
			continue
		}
		if strings.ContainsAny(a, " \t\r\n/") || len(a) > 128 {
			return nil, controller.Failure("bad_request", "网络别名不能包含空白字符或斜杠，且不超过 128 字符")
		}
		if _, dup := seen[a]; dup {
			continue
		}
		seen[a] = struct{}{}
		aliases = append(aliases, a)
		if len(aliases) > 16 {
			return nil, controller.Failure("bad_request", "单次接入最多指定 16 个网络别名")
		}
	}

	out, ce := c.deps.Ops.ConnectNetwork(ctx, req.AgentID, envelope.NetworkConnectPayload{
		NetworkID:   netID,
		ContainerID: cid,
		Aliases:     aliases,
		IPv4Address: ipv4,
	})
	if ce != nil {
		return nil, controller.ConnectionError(ce)
	}
	return &api.NetworkAttachRes{
		NetworkID:   out.NetworkID,
		ContainerID: out.ContainerID,
		Connected:   out.Connected,
	}, nil
}

// DisconnectNetwork 将容器从指定网络断开（要求 manage 权限）。
func (c *Controller) DisconnectNetwork(ctx context.Context, req *api.DisconnectNetworkReq) (*api.NetworkAttachRes, error) {
	if err := c.access.Require(ctx, req.AgentID, user.PermManage); err != nil {
		return nil, err
	}
	netID := strings.TrimSpace(req.NetworkID)
	if netID == "" {
		return nil, controller.Failure("bad_request", "网络标识不能为空")
	}
	var in api.DisconnectNetworkInput
	if err := decodeResourceJSON(ctx, &in); err != nil {
		return nil, err
	}
	cid := strings.TrimSpace(in.ContainerID)
	if cid == "" {
		return nil, controller.Failure("bad_request", "容器标识不能为空")
	}

	out, ce := c.deps.Ops.DisconnectNetwork(ctx, req.AgentID, envelope.NetworkDisconnectPayload{
		NetworkID:   netID,
		ContainerID: cid,
		Force:       in.Force,
	})
	if ce != nil {
		return nil, controller.ConnectionError(ce)
	}
	return &api.NetworkAttachRes{
		NetworkID:   out.NetworkID,
		ContainerID: out.ContainerID,
		Connected:   out.Connected,
	}, nil
}
