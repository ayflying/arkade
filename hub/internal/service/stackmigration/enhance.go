package stackmigration

// enhance.go 为真实迁移后端实现 P2-4 的三个可选扩展接口：
//   - stackmigrate.PreflightBackend（平台架构、磁盘剩余、目标卷与占用端口查询）
//   - stackmigrate.SourceStopBackend（卷迁移前停止源编排）
//   - stackmigrate.CleanupBackend（失败残留一键清理：仅删除目标端指定编排与本次恢复的卷）

import (
	"context"
	"errors"
	"fmt"
	"sort"

	"arkade/hub/internal/agentlink"
	"arkade/hub/internal/stackmigrate"
	"arkade/hub/internal/store"
	"arkade/protocol/envelope"
)

type platformRegistry interface {
	Platform(agentID string) (osName, arch string)
	Health(agentID string) *agentlink.AgentHealth
}

type enhancedOps interface {
	ListVolumes(context.Context, string) (envelope.VolumeListResult, *agentlink.ConnError)
	ListContainers(context.Context, string) (envelope.ContainerListResult, *agentlink.ConnError)
	ComposeStop(context.Context, string, envelope.ComposeOpPayload) (envelope.ComposeOpResult, *agentlink.ConnError)
	ComposeRemove(context.Context, string, envelope.ComposeOpPayload) (envelope.ComposeOpResult, *agentlink.ConnError)
	RemoveVolume(context.Context, string, envelope.VolumeRemovePayload) *agentlink.ConnError
}

var (
	_ stackmigrate.PreflightBackend  = (*Backend)(nil)
	_ stackmigrate.SourceStopBackend = (*Backend)(nil)
	_ stackmigrate.CleanupBackend    = (*Backend)(nil)
)

// RuntimePlatform 返回在线节点的 OS 与 CPU 架构（如 linux / amd64）。
func (b *Backend) RuntimePlatform(agentID string) (string, string) {
	if pr, ok := b.deps.Registry.(platformRegistry); ok {
		return pr.Platform(agentID)
	}
	return "", ""
}

// TargetDiskFreeBytes 返回目标节点最新心跳上报的磁盘剩余字节数。
func (b *Backend) TargetDiskFreeBytes(agentID string) (uint64, bool) {
	pr, ok := b.deps.Registry.(platformRegistry)
	if !ok {
		return 0, false
	}
	h := pr.Health(agentID)
	if h == nil || h.HostMetrics == nil || h.HostMetrics.Disk == nil {
		return 0, false
	}
	d := h.HostMetrics.Disk
	if d.TotalBytes == 0 || d.UsedBytes > d.TotalBytes {
		return 0, false
	}
	return d.TotalBytes - d.UsedBytes, true
}

// ListTargetVolumes 列出目标服务器现有的数据卷名。
func (b *Backend) ListTargetVolumes(ctx context.Context, agentID string) ([]string, error) {
	eo, ok := b.deps.Ops.(enhancedOps)
	if !ok {
		return nil, nil
	}
	res, ce := eo.ListVolumes(ctx, agentID)
	if ce != nil {
		return nil, ce
	}
	names := make([]string, 0, len(res.Volumes))
	for _, v := range res.Volumes {
		if v.Name != "" {
			names = append(names, v.Name)
		}
	}
	sort.Strings(names)
	return names, nil
}

// ListTargetPublishedPorts 列出目标服务器当前运行中容器已占用的宿主机端口。
func (b *Backend) ListTargetPublishedPorts(ctx context.Context, agentID string) ([]int, error) {
	eo, ok := b.deps.Ops.(enhancedOps)
	if !ok {
		return nil, nil
	}
	res, ce := eo.ListContainers(ctx, agentID)
	if ce != nil {
		return nil, ce
	}
	seen := make(map[int]struct{})
	for _, c := range res.Containers {
		if c.State != "running" {
			continue
		}
		for _, p := range c.PublishedPorts {
			if p.HostPort > 0 {
				seen[int(p.HostPort)] = struct{}{}
			}
		}
	}
	out := make([]int, 0, len(seen))
	for p := range seen {
		out = append(out, p)
	}
	sort.Ints(out)
	return out, nil
}

// StopStack 停止指定服务器上的编排容器（用于卷迁移前一致性保护）。
func (b *Backend) StopStack(ctx context.Context, agentID, stackName string) error {
	eo, ok := b.deps.Ops.(enhancedOps)
	if !ok {
		return errors.New("当前连接层不支持停止编排")
	}
	_, ce := eo.ComposeStop(ctx, agentID, envelope.ComposeOpPayload{Name: stackName})
	if ce != nil {
		return ce
	}
	return nil
}

// CleanupTargetCompose 清理失败迁移在目标端写入的编排文件与 Hub 记录（不删其它卷）。
func (b *Backend) CleanupTargetCompose(ctx context.Context, targetAgentID, stackName string) error {
	eo, ok := b.deps.Ops.(enhancedOps)
	if !ok {
		return errors.New("当前连接层不支持清理编排")
	}
	_, ce := eo.ComposeRemove(ctx, targetAgentID, envelope.ComposeOpPayload{Name: stackName, RemoveVolumes: false})
	if ce != nil {
		return fmt.Errorf("移除目标服务器编排失败: %s", ce.Message)
	}
	if b.deps.DB != nil {
		if err := b.deps.DB.DeleteComposeStack(ctx, targetAgentID, stackName); err != nil && !errors.Is(err, store.ErrNotFound) {
			return fmt.Errorf("删除目标端 Hub 编排记录失败: %w", err)
		}
	}
	return nil
}

// CleanupTargetVolume 清理失败迁移在目标端恢复的单个具名数据卷。
func (b *Backend) CleanupTargetVolume(ctx context.Context, targetAgentID, volumeName string) error {
	eo, ok := b.deps.Ops.(enhancedOps)
	if !ok {
		return errors.New("当前连接层不支持清理数据卷")
	}
	if ce := eo.RemoveVolume(ctx, targetAgentID, envelope.VolumeRemovePayload{Name: volumeName}); ce != nil {
		return fmt.Errorf("移除数据卷失败: %s", ce.Message)
	}
	return nil
}
