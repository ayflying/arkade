package agentlink

// ops_resource_create.go 封装单机资源创建（网络 / 存储卷）与镜像打标签的 Agent RPC 调用。

import (
	"context"

	"arkade/protocol/envelope"
)

// CreateNetwork 在指定服务器创建一个容器网络。
func (o *Ops) CreateNetwork(ctx context.Context, agentID string, req envelope.NetworkCreatePayload) (envelope.NetworkCreateResult, *ConnError) {
	var out envelope.NetworkCreateResult
	if cerr := o.callInto(ctx, agentID, envelope.MethodNetworkCreate, req, &out); cerr != nil {
		return out, cerr
	}
	return out, nil
}

// CreateVolume 在指定服务器创建一个存储卷。
func (o *Ops) CreateVolume(ctx context.Context, agentID string, req envelope.VolumeCreatePayload) (envelope.VolumeCreateResult, *ConnError) {
	var out envelope.VolumeCreateResult
	if cerr := o.callInto(ctx, agentID, envelope.MethodVolumeCreate, req, &out); cerr != nil {
		return out, cerr
	}
	return out, nil
}

// TagImage 为指定服务器上的本地镜像添加新标签。
func (o *Ops) TagImage(ctx context.Context, agentID string, req envelope.ImageTagPayload) (envelope.ImageTagResult, *ConnError) {
	var out envelope.ImageTagResult
	if cerr := o.callInto(ctx, agentID, envelope.MethodImageTag, req, &out); cerr != nil {
		return out, cerr
	}
	return out, nil
}

// ConnectNetwork 将指定容器接入目标网络。
func (o *Ops) ConnectNetwork(ctx context.Context, agentID string, req envelope.NetworkConnectPayload) (envelope.NetworkAttachResult, *ConnError) {
	var out envelope.NetworkAttachResult
	if cerr := o.callInto(ctx, agentID, envelope.MethodNetworkConnect, req, &out); cerr != nil {
		return out, cerr
	}
	return out, nil
}

// DisconnectNetwork 将指定容器从目标网络断开。
func (o *Ops) DisconnectNetwork(ctx context.Context, agentID string, req envelope.NetworkDisconnectPayload) (envelope.NetworkAttachResult, *ConnError) {
	var out envelope.NetworkAttachResult
	if cerr := o.callInto(ctx, agentID, envelope.MethodNetworkDisconnect, req, &out); cerr != nil {
		return out, cerr
	}
	return out, nil
}
