package handler

// resource_create.go 实现 network.create / volume.create / image.tag 处理器。

import (
	"context"
	"encoding/json"
	"strings"

	"arkade/agent/internal/runtime"
	"arkade/protocol/envelope"
)

func newNetworkCreateHandler(rt runtime.Runtime) Handler {
	return func(ctx context.Context, payload []byte) (any, error) {
		creator, ok := rt.(runtime.ResourceCreator)
		if !ok {
			return nil, envelope.NewError(envelope.CodeUnsupported, "当前运行时不支持创建网络")
		}
		var p envelope.NetworkCreatePayload
		if len(payload) == 0 || string(payload) == "null" {
			return nil, badRequestf("缺少载荷：需要网络名称")
		}
		if err := json.Unmarshal(payload, &p); err != nil {
			return nil, badRequestf("载荷格式错误: %v", err)
		}
		if strings.TrimSpace(p.Name) == "" {
			return nil, badRequestf("网络名称不能为空")
		}
		res, err := creator.CreateNetwork(ctx, runtime.NetworkCreateOptions{
			Name:       p.Name,
			Driver:     p.Driver,
			Subnet:     p.Subnet,
			Gateway:    p.Gateway,
			Internal:   p.Internal,
			Attachable: p.Attachable,
			Labels:     p.Labels,
		})
		if err != nil {
			return nil, err
		}
		return envelope.NetworkCreateResult{
			ID:      res.ID,
			Name:    res.Name,
			Warning: res.Warning,
		}, nil
	}
}

func newVolumeCreateHandler(rt runtime.Runtime) Handler {
	return func(ctx context.Context, payload []byte) (any, error) {
		creator, ok := rt.(runtime.ResourceCreator)
		if !ok {
			return nil, envelope.NewError(envelope.CodeUnsupported, "当前运行时不支持创建存储卷")
		}
		var p envelope.VolumeCreatePayload
		if len(payload) == 0 || string(payload) == "null" {
			return nil, badRequestf("缺少载荷：需要存储卷名称")
		}
		if err := json.Unmarshal(payload, &p); err != nil {
			return nil, badRequestf("载荷格式错误: %v", err)
		}
		if strings.TrimSpace(p.Name) == "" {
			return nil, badRequestf("存储卷名称不能为空")
		}
		res, err := creator.CreateVolume(ctx, runtime.VolumeCreateOptions{
			Name:   p.Name,
			Driver: p.Driver,
			Labels: p.Labels,
		})
		if err != nil {
			return nil, err
		}
		return envelope.VolumeCreateResult{
			Name:       res.Name,
			Driver:     res.Driver,
			Mountpoint: res.Mountpoint,
		}, nil
	}
}

func newImageTagHandler(rt runtime.Runtime) Handler {
	return func(ctx context.Context, payload []byte) (any, error) {
		creator, ok := rt.(runtime.ResourceCreator)
		if !ok {
			return nil, envelope.NewError(envelope.CodeUnsupported, "当前运行时不支持为镜像打标签")
		}
		var p envelope.ImageTagPayload
		if len(payload) == 0 || string(payload) == "null" {
			return nil, badRequestf("缺少载荷：需要 image_id 与 repo")
		}
		if err := json.Unmarshal(payload, &p); err != nil {
			return nil, badRequestf("载荷格式错误: %v", err)
		}
		if strings.TrimSpace(p.ImageID) == "" || strings.TrimSpace(p.Repo) == "" {
			return nil, badRequestf("image_id 与 repo 不能为空")
		}
		tag := strings.TrimSpace(p.Tag)
		if tag == "" {
			tag = "latest"
		}
		if err := creator.TagImage(ctx, p.ImageID, p.Repo, tag); err != nil {
			return nil, err
		}
		return envelope.ImageTagResult{
			ImageID: strings.TrimSpace(p.ImageID),
			Repo:    strings.TrimSpace(p.Repo),
			Tag:     tag,
		}, nil
	}
}
