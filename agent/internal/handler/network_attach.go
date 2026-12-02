package handler

// network_attach.go 实现 network.connect / network.disconnect 处理器。

import (
	"context"
	"encoding/json"
	"strings"

	"arkade/agent/internal/runtime"
	"arkade/protocol/envelope"
)

func newNetworkConnectHandler(rt runtime.Runtime) Handler {
	return func(ctx context.Context, payload []byte) (any, error) {
		attacher, ok := rt.(runtime.NetworkAttacher)
		if !ok {
			return nil, envelope.NewError(envelope.CodeUnsupported, "当前运行时不支持容器接入网络")
		}
		if len(payload) == 0 || string(payload) == "null" {
			return nil, badRequestf("缺少载荷：需要 network_id 与 container_id")
		}
		var p envelope.NetworkConnectPayload
		if err := json.Unmarshal(payload, &p); err != nil {
			return nil, badRequestf("载荷格式错误: %v", err)
		}
		netID := strings.TrimSpace(p.NetworkID)
		cid := strings.TrimSpace(p.ContainerID)
		if netID == "" || cid == "" {
			return nil, badRequestf("network_id 与 container_id 不能为空")
		}
		if err := attacher.ConnectNetwork(ctx, runtime.NetworkConnectOptions{
			NetworkID:   netID,
			ContainerID: cid,
			Aliases:     p.Aliases,
			IPv4Address: strings.TrimSpace(p.IPv4Address),
		}); err != nil {
			return nil, err
		}
		return envelope.NetworkAttachResult{
			NetworkID:   netID,
			ContainerID: cid,
			Connected:   true,
		}, nil
	}
}

func newNetworkDisconnectHandler(rt runtime.Runtime) Handler {
	return func(ctx context.Context, payload []byte) (any, error) {
		attacher, ok := rt.(runtime.NetworkAttacher)
		if !ok {
			return nil, envelope.NewError(envelope.CodeUnsupported, "当前运行时不支持容器断开网络")
		}
		if len(payload) == 0 || string(payload) == "null" {
			return nil, badRequestf("缺少载荷：需要 network_id 与 container_id")
		}
		var p envelope.NetworkDisconnectPayload
		if err := json.Unmarshal(payload, &p); err != nil {
			return nil, badRequestf("载荷格式错误: %v", err)
		}
		netID := strings.TrimSpace(p.NetworkID)
		cid := strings.TrimSpace(p.ContainerID)
		if netID == "" || cid == "" {
			return nil, badRequestf("network_id 与 container_id 不能为空")
		}
		if err := attacher.DisconnectNetwork(ctx, runtime.NetworkDisconnectOptions{
			NetworkID:   netID,
			ContainerID: cid,
			Force:       p.Force,
		}); err != nil {
			return nil, err
		}
		return envelope.NetworkAttachResult{
			NetworkID:   netID,
			ContainerID: cid,
			Connected:   false,
		}, nil
	}
}
