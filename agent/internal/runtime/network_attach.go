package runtime

// network_attach.go 实现容器网络接入与断开（POST /networks/{id}/connect 与 /disconnect）。
//
// 以可选接口 NetworkAttacher 暴露给上层 handler，避免改动 Runtime 核心接口。

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"strings"
)

// NetworkConnectOptions 描述将容器接入网络的参数。
type NetworkConnectOptions struct {
	NetworkID   string
	ContainerID string
	Aliases     []string
	IPv4Address string
}

// NetworkDisconnectOptions 描述将容器从网络断开的参数。
type NetworkDisconnectOptions struct {
	NetworkID   string
	ContainerID string
	Force       bool
}

// NetworkAttacher 是容器网络热接入/断开的可选扩展接口。
type NetworkAttacher interface {
	ConnectNetwork(ctx context.Context, opts NetworkConnectOptions) error
	DisconnectNetwork(ctx context.Context, opts NetworkDisconnectOptions) error
}

var _ NetworkAttacher = (*engine)(nil)

type dockerNetworkConnectReq struct {
	Container      string                `json:"Container"`
	EndpointConfig *dockerEndpointConfig `json:"EndpointConfig,omitempty"`
}

type dockerEndpointConfig struct {
	Aliases    []string                `json:"Aliases,omitempty"`
	IPAMConfig *dockerEndpointIPAMConf `json:"IPAMConfig,omitempty"`
}

type dockerEndpointIPAMConf struct {
	IPv4Address string `json:"IPv4Address,omitempty"`
}

type dockerNetworkDisconnectReq struct {
	Container string `json:"Container"`
	Force     bool   `json:"Force,omitempty"`
}

// ConnectNetwork 调用 POST /networks/{id}/connect 将容器接入网络。
func (e *engine) ConnectNetwork(ctx context.Context, opts NetworkConnectOptions) error {
	netID := strings.TrimSpace(opts.NetworkID)
	containerID := strings.TrimSpace(opts.ContainerID)
	if netID == "" {
		return errors.New("网络标识不能为空")
	}
	if containerID == "" {
		return errors.New("容器标识不能为空")
	}

	reqBody := dockerNetworkConnectReq{Container: containerID}
	var aliases []string
	for _, a := range opts.Aliases {
		if trimmed := strings.TrimSpace(a); trimmed != "" {
			aliases = append(aliases, trimmed)
		}
	}
	ipv4 := strings.TrimSpace(opts.IPv4Address)
	if len(aliases) > 0 || ipv4 != "" {
		ep := &dockerEndpointConfig{Aliases: aliases}
		if ipv4 != "" {
			ep.IPAMConfig = &dockerEndpointIPAMConf{IPv4Address: ipv4}
		}
		reqBody.EndpointConfig = ep
	}

	raw, err := json.Marshal(reqBody)
	if err != nil {
		return fmt.Errorf("编码网络接入请求失败: %w", err)
	}
	endpoint := pathNetworks + "/" + url.PathEscape(netID) + "/connect"
	if _, err := e.client.do(ctx, "POST", endpoint, bytes.NewReader(raw)); err != nil {
		return translateCreateError(err, "网络或容器")
	}
	return nil
}

// DisconnectNetwork 调用 POST /networks/{id}/disconnect 将容器从网络断开。
func (e *engine) DisconnectNetwork(ctx context.Context, opts NetworkDisconnectOptions) error {
	netID := strings.TrimSpace(opts.NetworkID)
	containerID := strings.TrimSpace(opts.ContainerID)
	if netID == "" {
		return errors.New("网络标识不能为空")
	}
	if containerID == "" {
		return errors.New("容器标识不能为空")
	}

	raw, err := json.Marshal(dockerNetworkDisconnectReq{
		Container: containerID,
		Force:     opts.Force,
	})
	if err != nil {
		return fmt.Errorf("编码网络断开请求失败: %w", err)
	}
	endpoint := pathNetworks + "/" + url.PathEscape(netID) + "/disconnect"
	if _, err := e.client.do(ctx, "POST", endpoint, bytes.NewReader(raw)); err != nil {
		return translateCreateError(err, "网络或容器")
	}
	return nil
}
