package stackmigrate

// enhance.go 提供跨服务器迁移的三项 P2-4 增强能力：
//   1. Dry-run 迁移预检（Preflight）：在真正传输前检查源/目标架构差异、磁盘剩余空间、
//      目标同名编排/卷冲突、端口冲突及未迁移的宿主机绑定目录；
//   2. 可选停源一致性（SourceStopBackend）：当用户显式勾选时在卷导出前停止源端容器；
//   3. 失败残留一键清理（CleanupResidual）：仅允许清理失败任务在目标端确认写入的归属编排与命名卷，
//      绝不触碰目标节点已有项目、源端数据或非本次任务创建的资源。

import (
	"context"
	"errors"
	"fmt"
	"sort"
	"strconv"
	"strings"

	"gopkg.in/yaml.v3"
)

const minRecommendedFreeDiskBytes uint64 = 1 << 30 // 1 GiB

// PreflightBackend 是可选的迁移预检扩展接口。
type PreflightBackend interface {
	RuntimePlatform(agentID string) (osName, arch string)
	TargetDiskFreeBytes(agentID string) (freeBytes uint64, known bool)
	ListTargetVolumes(ctx context.Context, agentID string) ([]string, error)
	ListTargetPublishedPorts(ctx context.Context, agentID string) ([]int, error)
}

// SourceStopBackend 是可选的源端停服接口（用于数据库卷迁移一致性）。
type SourceStopBackend interface {
	StopStack(ctx context.Context, agentID, stackName string) error
}

// CleanupBackend 是可选的失败残留清理接口。
type CleanupBackend interface {
	CleanupTargetCompose(ctx context.Context, targetAgentID, stackName string) error
	CleanupTargetVolume(ctx context.Context, targetAgentID, volumeName string) error
}

// PreflightRequest 描述一次迁移预检的输入参数。
type PreflightRequest struct {
	StackName      string
	Source         string
	Target         string
	IncludeVolumes bool
	StartAfter     bool
	OwnerID        string
}

// PreflightIssue 描述一条预检阻断项或风险警告。
type PreflightIssue struct {
	Code    string `json:"code"`
	Message string `json:"message"`
}

// PreflightReport 是迁移预检的结构化报告。
type PreflightReport struct {
	Ready           bool             `json:"ready"`
	Blockers        []PreflightIssue `json:"blockers"`
	Warnings        []PreflightIssue `json:"warnings"`
	SourceOS        string           `json:"source_os,omitempty"`
	SourceArch      string           `json:"source_arch,omitempty"`
	TargetOS        string           `json:"target_os,omitempty"`
	TargetArch      string           `json:"target_arch,omitempty"`
	TargetFreeBytes uint64           `json:"target_free_bytes,omitempty"`
	TargetDiskKnown bool             `json:"target_disk_known"`
	ImageCount      int              `json:"image_count"`
	Volumes         []string         `json:"volumes"`
	BindDirs        int              `json:"bind_dirs"`
	ExternalVolumes []string         `json:"external_volumes"`
	PublishedPorts  []int            `json:"published_ports"`
}

// CleanupResult 描述一次失败残留一键清理的执行结果。
type CleanupResult struct {
	TaskID         string   `json:"task_id"`
	TargetAgentID  string   `json:"target_agent_id"`
	ComposeRemoved bool     `json:"compose_removed"`
	VolumesRemoved []string `json:"volumes_removed"`
	Warnings       []string `json:"warnings,omitempty"`
}

func cloneResidual(r Residual) Residual {
	if len(r.RestoredVolumeNames) > 0 {
		r.RestoredVolumeNames = append([]string(nil), r.RestoredVolumeNames...)
	}
	return r
}

// Preflight 执行只读的迁移前检查（不写目标端、不启停容器）。
func (m *Manager) Preflight(ctx context.Context, req PreflightRequest) (PreflightReport, error) {
	ctx = WithOwner(ctx, req.OwnerID)
	report := PreflightReport{
		Ready:           true,
		Blockers:        []PreflightIssue{},
		Warnings:        []PreflightIssue{},
		Volumes:         []string{},
		ExternalVolumes: []string{},
		PublishedPorts:  []int{},
	}
	addBlocker := func(code, msg string) {
		report.Ready = false
		report.Blockers = append(report.Blockers, PreflightIssue{Code: code, Message: msg})
	}
	addWarning := func(code, msg string) {
		report.Warnings = append(report.Warnings, PreflightIssue{Code: code, Message: msg})
	}

	opts := Options{
		StackName:      req.StackName,
		Source:         req.Source,
		Target:         req.Target,
		IncludeVolumes: req.IncludeVolumes,
		StartAfter:     req.StartAfter,
		OwnerID:        req.OwnerID,
	}

	if err := m.permissions(ctx, opts); err != nil {
		addBlocker("access_or_online", err.Error())
		return report, nil
	}
	if err := m.targetAbsent(ctx, opts); err != nil {
		addBlocker("target_stack_exists", err.Error())
	}
	if err := m.sourceIdle(ctx, opts); err != nil {
		addBlocker("source_busy", err.Error())
	}

	cfg, _, _, err := m.backend.ReadCompose(ctx, req.Source, req.StackName)
	if err != nil {
		addBlocker("read_compose_failed", fmt.Sprintf("读取源端编排配置失败：%v", err))
		return report, nil
	}

	images, err := m.backend.ImagesOf(ctx, req.Source, req.StackName)
	if err != nil {
		addBlocker("plan_images_failed", fmt.Sprintf("解析源端镜像清单失败：%v", err))
	} else {
		report.ImageCount = len(unique(images))
	}

	volPlan, err := m.backend.VolumesOf(ctx, req.Source, req.StackName)
	if err != nil {
		addBlocker("plan_volumes_failed", fmt.Sprintf("解析源端数据卷计划失败：%v", err))
	} else {
		report.Volumes = append([]string(nil), volPlan.Volumes...)
		report.ExternalVolumes = append([]string(nil), volPlan.External...)
		report.BindDirs = volPlan.BindDirs
		if volPlan.BindDirs > 0 {
			addWarning("bind_mounts_not_migrated", fmt.Sprintf("检测到 %d 处宿主机路径绑定挂载，跨服务器迁移不会搬运宿主机本地目录", volPlan.BindDirs))
		}
		if len(volPlan.External) > 0 && req.IncludeVolumes {
			addWarning("external_volumes", fmt.Sprintf("包含 %d 个外部卷（%s），请确认目标服务器卷命名与数据归属", len(volPlan.External), strings.Join(volPlan.External, "、")))
		}
		if len(volPlan.Volumes) > 0 && !req.IncludeVolumes {
			addWarning("volumes_skipped", fmt.Sprintf("源编排有 %d 个命名卷但未勾选「同时迁移数据卷」，目标端启动后卷将为空", len(volPlan.Volumes)))
		}
	}

	sourcePorts := extractPublishedHostPorts(cfg)
	report.PublishedPorts = sourcePorts

	if pb, ok := m.backend.(PreflightBackend); ok {
		srcOS, srcArch := pb.RuntimePlatform(req.Source)
		dstOS, dstArch := pb.RuntimePlatform(req.Target)
		report.SourceOS, report.SourceArch = srcOS, srcArch
		report.TargetOS, report.TargetArch = dstOS, dstArch
		if srcArch != "" && dstArch != "" && srcArch != dstArch {
			addWarning("arch_mismatch", fmt.Sprintf("源服务器架构（%s/%s）与目标服务器架构（%s/%s）不一致，直接导出的单架构镜像在目标端可能无法运行", srcOS, srcArch, dstOS, dstArch))
		}

		if freeBytes, known := pb.TargetDiskFreeBytes(req.Target); known {
			report.TargetDiskKnown = true
			report.TargetFreeBytes = freeBytes
			if freeBytes < minRecommendedFreeDiskBytes {
				addWarning("low_disk", fmt.Sprintf("目标服务器磁盘剩余空间不足 1 GiB（约 %.1f MiB），镜像或数据卷传输可能中途失败", float64(freeBytes)/(1<<20)))
			}
		}

		if req.IncludeVolumes && len(report.Volumes) > 0 {
			if targetVols, verr := pb.ListTargetVolumes(ctx, req.Target); verr == nil {
				existing := make(map[string]struct{}, len(targetVols))
				for _, v := range targetVols {
					existing[v] = struct{}{}
				}
				var conflicts []string
				for _, v := range report.Volumes {
					if _, hit := existing[v]; hit {
						conflicts = append(conflicts, v)
					}
				}
				if len(conflicts) > 0 {
					sort.Strings(conflicts)
					addBlocker("target_volume_exists", fmt.Sprintf("目标服务器已存在同名数据卷（%s），为避免覆盖已有数据已阻断迁移", strings.Join(conflicts, "、")))
				}
			}
		}

		if len(sourcePorts) > 0 {
			if usedPorts, perr := pb.ListTargetPublishedPorts(ctx, req.Target); perr == nil {
				used := make(map[int]struct{}, len(usedPorts))
				for _, p := range usedPorts {
					used[p] = struct{}{}
				}
				var conflicts []string
				for _, p := range sourcePorts {
					if _, hit := used[p]; hit {
						conflicts = append(conflicts, strconv.Itoa(p))
					}
				}
				if len(conflicts) > 0 {
					addWarning("port_conflict", fmt.Sprintf("目标服务器已有运行中容器占用端口 %s，启动迁移后的编排可能因端口冲突失败", strings.Join(conflicts, "、")))
				}
			}
		}
	}

	return report, nil
}

// CleanupResidual 清理指定失败迁移任务在目标端留下的归属残留（仅编排与本次恢复的命名卷）。
func (m *Manager) CleanupResidual(ctx context.Context, taskID, ownerID string, isAdmin bool) (CleanupResult, error) {
	m.mu.Lock()
	m.sweepLocked()
	t, ok := m.tasks[taskID]
	m.mu.Unlock()
	if !ok {
		return CleanupResult{}, ErrTaskNotFound
	}

	t.mu.Lock()
	status := t.status
	taskOwner := t.OwnerID
	target := t.Target
	stackName := t.Name
	res := cloneResidual(t.residual)
	t.mu.Unlock()

	if taskOwner != "" && taskOwner != ownerID && !isAdmin {
		return CleanupResult{}, ErrTaskNotFound
	}
	if status != StatusFailed {
		return CleanupResult{}, errors.New("仅允许清理已失败的迁移任务残留")
	}
	if res.CleanedUp {
		return CleanupResult{}, errors.New("该任务的失败残留已清理过")
	}
	if !res.ComposeWritten && len(res.RestoredVolumeNames) == 0 {
		return CleanupResult{}, errors.New("该失败任务没有可自动清理的目标端编排或数据卷残留")
	}

	cleaner, ok := m.backend.(CleanupBackend)
	if !ok {
		return CleanupResult{}, errors.New("当前迁移后端未启用残留清理能力")
	}

	ctx = WithOwner(ctx, ownerID)
	out := CleanupResult{
		TaskID:         taskID,
		TargetAgentID:  target,
		VolumesRemoved: []string{},
	}

	if res.ComposeWritten {
		if err := cleaner.CleanupTargetCompose(ctx, target, stackName); err != nil {
			out.Warnings = append(out.Warnings, fmt.Sprintf("清理目标编排 %s 失败：%v", stackName, err))
		} else {
			out.ComposeRemoved = true
		}
	}

	for _, vol := range res.RestoredVolumeNames {
		if err := cleaner.CleanupTargetVolume(ctx, target, vol); err != nil {
			out.Warnings = append(out.Warnings, fmt.Sprintf("清理目标数据卷 %s 失败：%v", vol, err))
		} else {
			out.VolumesRemoved = append(out.VolumesRemoved, vol)
		}
	}

	if !out.ComposeRemoved && len(out.VolumesRemoved) == 0 && len(out.Warnings) > 0 {
		return out, errors.New(strings.Join(out.Warnings, "；"))
	}

	t.mu.Lock()
	t.residual.CleanedUp = true
	if out.ComposeRemoved {
		t.residual.ComposeWritten = false
		t.residual.Started = false
	}
	if len(out.VolumesRemoved) > 0 {
		removedSet := make(map[string]struct{}, len(out.VolumesRemoved))
		for _, v := range out.VolumesRemoved {
			removedSet[v] = struct{}{}
		}
		kept := make([]string, 0, len(t.residual.RestoredVolumeNames))
		for _, v := range t.residual.RestoredVolumeNames {
			if _, ok := removedSet[v]; !ok {
				kept = append(kept, v)
			}
		}
		t.residual.RestoredVolumeNames = kept
		t.residual.VolumesRestored = len(kept)
	}
	t.mu.Unlock()
	t.appendEvent(StreamStage, fmt.Sprintf("已执行失败残留清理：移除编排=%v，移除数据卷=%d 个", out.ComposeRemoved, len(out.VolumesRemoved)))

	return out, nil
}

// extractPublishedHostPorts 从 compose.yml 中提取所有声明的宿主机静态发布端口（去重升序）。
func extractPublishedHostPorts(composeYAML string) []int {
	var doc struct {
		Services map[string]struct {
			Ports []any `yaml:"ports"`
		} `yaml:"services"`
	}
	if err := yaml.Unmarshal([]byte(composeYAML), &doc); err != nil {
		return nil
	}
	seen := make(map[int]struct{})
	for _, svc := range doc.Services {
		for _, raw := range svc.Ports {
			switch v := raw.(type) {
			case string:
				if p := parseShortPortSpec(v); p > 0 {
					seen[p] = struct{}{}
				}
			case map[string]any:
				if pub, ok := v["published"]; ok {
					if p := parsePortInt(pub); p > 0 {
						seen[p] = struct{}{}
					}
				}
			}
		}
	}
	ports := make([]int, 0, len(seen))
	for p := range seen {
		ports = append(ports, p)
	}
	sort.Ints(ports)
	return ports
}

func parseShortPortSpec(spec string) int {
	spec = strings.TrimSpace(spec)
	if idx := strings.IndexByte(spec, '/'); idx >= 0 {
		spec = spec[:idx]
	}
	// 短语法可能是 "8080:80"、"127.0.0.1:8080:80"、"[::1]:8080:80" 或单容器端口 "80"（未指定宿主端口）。
	lastColon := strings.LastIndexByte(spec, ':')
	if lastColon <= 0 {
		return 0
	}
	hostPart := spec[:lastColon]
	if idx := strings.LastIndexByte(hostPart, ':'); idx >= 0 {
		hostPart = hostPart[idx+1:]
	}
	hostPart = strings.TrimSpace(hostPart)
	if strings.Contains(hostPart, "-") || strings.Contains(hostPart, "$") {
		return 0
	}
	p, err := strconv.Atoi(hostPart)
	if err != nil || p <= 0 || p > 65535 {
		return 0
	}
	return p
}

func parsePortInt(raw any) int {
	switch v := raw.(type) {
	case int:
		if v > 0 && v <= 65535 {
			return v
		}
	case int64:
		if v > 0 && v <= 65535 {
			return int(v)
		}
	case string:
		p, err := strconv.Atoi(strings.TrimSpace(v))
		if err == nil && p > 0 && p <= 65535 {
			return p
		}
	}
	return 0
}
