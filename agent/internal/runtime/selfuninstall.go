package runtime

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"strings"
)

// SelfUninstallTarget 描述已精准定位的当前 Agent 自身容器。
type SelfUninstallTarget struct {
	ContainerID string
	Name        string
}

// SelfUninstallRuntime 是可选能力：允许独立运行的容器化 Agent 在收到 Hub 删除通知时卸载自身容器。
// 只删除当前 Agent 自己所在的容器，绝不触碰任何其他业务容器、镜像、网络或数据卷。
type SelfUninstallRuntime interface {
	ResolveSelfUninstall(ctx context.Context) (SelfUninstallTarget, error)
	ExecuteSelfUninstall(ctx context.Context, target SelfUninstallTarget) error
}

// ResolveSelfUninstall 复用 detectSelfContainerID 精准识别当前进程所在的容器，
// 拒绝按镜像名猜测，避免误删宿主机上其他容器。
func (e *engine) ResolveSelfUninstall(ctx context.Context) (SelfUninstallTarget, error) {
	id, err := e.detectSelfContainerID(ctx)
	if err != nil {
		return SelfUninstallTarget{}, err
	}
	var raw struct {
		ID   string `json:"Id"`
		Name string `json:"Name"`
	}
	if err := e.client.getJSON(ctx, pathContainerPrefix+url.PathEscape(id)+"/json", &raw); err != nil {
		return SelfUninstallTarget{}, fmt.Errorf("读取当前 Agent 容器信息失败: %w", err)
	}
	if strings.TrimSpace(raw.ID) == "" {
		return SelfUninstallTarget{}, errors.New("容器引擎未返回当前 Agent 的完整容器 ID")
	}
	return SelfUninstallTarget{
		ContainerID: raw.ID,
		Name:        strings.TrimPrefix(strings.TrimSpace(raw.Name), "/"),
	}, nil
}

// ExecuteSelfUninstall 强制停止并移除 Agent 自身容器（保留数据卷，不触碰其他容器）。
// 容器对象被彻底移除后，即使原 Compose 配置了 restart: unless-stopped 也不会再被拉起。
func (e *engine) ExecuteSelfUninstall(ctx context.Context, target SelfUninstallTarget) error {
	if strings.TrimSpace(target.ContainerID) == "" {
		return errors.New("缺少待卸载的容器 ID")
	}
	return e.RemoveContainer(ctx, target.ContainerID, true, false)
}
