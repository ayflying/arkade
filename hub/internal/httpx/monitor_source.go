package httpx

import (
	"arkade/hub/internal/agentlink"
	"arkade/hub/internal/monitor"
	"arkade/hub/internal/store"
	"arkade/protocol/envelope"
	"context"
	"encoding/json"
	"github.com/gogf/gf/v2/errors/gerror"
)

type monitorSource struct {
	db       *store.DB
	registry *agentlink.Registry
}

func (s *monitorSource) Agents(ctx context.Context) ([]monitor.Agent, error) {
	records, err := s.db.ListAgents(ctx)
	if err != nil {
		return nil, err
	}
	// 一次查出所有服务器的已接管项目，避免按服务器逐个查询。
	adopted, err := s.db.ListAdoptedComposeProjects(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]monitor.Agent, 0, len(records))
	for _, rec := range records {
		// 配置主动关闭的内置本机不是Agent失联，不产生离线告警。
		if rec.Disabled || rec.Status == store.StatusPending || (s.registry.IsReservedLocal(rec.ID) && !s.registry.IsLocal(rec.ID)) {
			continue
		}
		online := s.registry.IsOnline(rec.ID)
		projects := adopted[rec.ID]
		if projects == nil {
			// 空切片与 nil 在协议里含义不同：nil 是"不限定范围"。
			projects = []string{}
		}
		var hostMetrics *envelope.HostMetrics
		if online {
			if h := s.registry.Health(rec.ID); h != nil {
				hostMetrics = h.HostMetrics
			}
		}
		out = append(out, monitor.Agent{ID: rec.ID, Name: rec.EffectiveName(), Online: online, LastSeen: rec.LastSeen, Projects: projects, HostMetrics: hostMetrics})
	}
	return out, nil
}
func (s *monitorSource) Snapshot(ctx context.Context, id string, projects []string) (envelope.MonitorSnapshot, error) {
	// Kubernetes / K3s Agent 不提供 Docker 容器监控快照接口，返回空快照避免误报采集失败。
	if s.db != nil {
		if rec, err := s.db.GetAgent(ctx, id); err == nil && rec.Runtime == string(envelope.RuntimeKubernetes) {
			return envelope.MonitorSnapshot{Complete: true}, nil
		}
	}
	payload := envelope.MonitorSnapshotPayload{}
	if projects != nil {
		// 只采集已接管编排项目的容器；旧 Agent 忽略 scope，仍按全量返回，
		// Hub 会按容器上报的 project 字段过滤历史，不会写错归属。
		payload.Scope = &envelope.MonitorScope{Projects: projects}
	}
	raw, err := s.registry.Call(ctx, id, envelope.MethodContainerMonitorSnapshot, payload)
	if err != nil {
		return envelope.MonitorSnapshot{}, gerror.New("监控采集失败：Agent离线、版本不支持或运行时不可用")
	}
	var snapshot envelope.MonitorSnapshot
	if json.Unmarshal(raw, &snapshot) != nil {
		return snapshot, gerror.New("监控快照格式无效")
	}
	return snapshot, nil
}
