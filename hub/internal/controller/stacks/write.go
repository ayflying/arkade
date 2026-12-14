package stacks

import (
	api "arkade/hub/api/stacks/v1"
	"arkade/hub/internal/controller"
	comp "arkade/hub/internal/service/compose"
	"arkade/hub/internal/store"
	"arkade/hub/internal/user"
	"arkade/protocol/envelope"
	"context"
	"strings"
	"time"
)

func (c *Controller) Create(ctx context.Context, r *api.CreateReq) (*api.SaveRes, error) {
	if e := c.check(ctx, r.AgentID, "", user.PermManage); e != nil {
		return nil, e
	}
	var p api.CreateInput
	if e := decode(ctx, &p); e != nil {
		return nil, e
	}
	for _, e := range []error{comp.ValidateName(p.Name), comp.ValidateContent(p.Content), comp.ValidateEnv(p.EnvContent)} {
		if e != nil {
			return nil, controller.PublicFailure("bad_request", e.Error())
		}
	}
	envContent := p.EnvContent
	if p.Profiles != nil {
		var perr error
		envContent, perr = comp.ApplyProfilesToEnv(envContent, *p.Profiles)
		if perr != nil {
			return nil, controller.PublicFailure("bad_request", perr.Error())
		}
	}
	now := time.Now().UTC()
	rec := store.ComposeStack{ID: randomID(), AgentID: r.AgentID, Name: p.Name, Content: p.Content, EnvContent: envContent, ConfigHash: comp.ProjectHash(p.Content, envContent), Version: 1, CreatedAt: now, UpdatedAt: now}
	if e := c.d.DB.CreateComposeStack(ctx, rec); e != nil {
		return nil, c.storeError(e, "创建编排失败")
	}
	res, ok, hint := comp.DispatchUp(ctx, c.d.DB, c.d.Ops, c.d.Log, r.AgentID, rec)
	c.d.Log.Info("创建编排", "agent", r.AgentID, "name", rec.Name, "hash", rec.ConfigHash, "下发成功", ok)
	errText := ""
	if !ok {
		errText = hint
	}
	return &api.SaveRes{Stack: comp.StackViewOf(rec, nil), SyncOK: ok, SyncHint: hint, Error: errText, Result: comp.SyncResult(res, ok)}, nil
}
func (c *Controller) Update(ctx context.Context, r *api.UpdateReq) (*api.SaveRes, error) {
	if e := c.check(ctx, r.AgentID, r.Name, user.PermManage); e != nil {
		return nil, e
	}
	var p api.UpdateInput
	if e := decode(ctx, &p); e != nil {
		return nil, e
	}
	if p.Version <= 0 {
		return nil, controller.PublicFailure("bad_request", "必须提供 version（乐观锁版本号）")
	}
	if e := comp.ValidateContent(p.Content); e != nil {
		return nil, controller.PublicFailure("bad_request", e.Error())
	}
	old, e := c.d.DB.GetComposeStack(ctx, r.AgentID, r.Name)
	if e != nil {
		return nil, c.storeError(e, "编排不存在")
	}
	env := old.EnvContent
	if p.EnvContent != nil {
		env = *p.EnvContent
	}
	if e := comp.ValidateEnv(env); e != nil {
		return nil, controller.PublicFailure("bad_request", e.Error())
	}
	if p.Profiles != nil {
		var perr error
		env, perr = comp.ApplyProfilesToEnv(env, *p.Profiles)
		if perr != nil {
			return nil, controller.PublicFailure("bad_request", perr.Error())
		}
	}
	rec, ok, e := c.d.DB.UpdateComposeProject(ctx, r.AgentID, r.Name, p.Content, env, comp.ProjectHash(p.Content, env), p.Version, time.Now().UTC())
	if e != nil {
		return nil, c.storeError(e, "编排不存在")
	}
	if !ok {
		return nil, c.versionConflictError(ctx, r.AgentID, r.Name, p.Version)
	}
	res, sync, hint := comp.DispatchUp(ctx, c.d.DB, c.d.Ops, c.d.Log, r.AgentID, rec)
	c.d.Log.Info("更新编排", "agent", r.AgentID, "name", r.Name, "version", rec.Version, "下发成功", sync)
	errText := ""
	if !sync {
		errText = hint
	}
	return &api.SaveRes{Stack: comp.StackViewOf(rec, nil), SyncOK: sync, SyncHint: hint, Error: errText, Result: comp.SyncResult(res, sync)}, nil
}
func (c *Controller) Delete(ctx context.Context, r *api.DeleteReq) (*api.DeleteRes, error) {
	if e := c.check(ctx, r.AgentID, r.Name, user.PermManage); e != nil {
		return nil, e
	}
	rec, e := c.d.DB.GetComposeStack(ctx, r.AgentID, r.Name)
	if e != nil {
		return nil, c.storeError(e, "编排不存在")
	}
	remove := false
	switch strings.TrimSpace(strings.ToLower(r.RemoveVolumes)) {
	case "", "0", "false", "f", "no", "n":
	case "1", "true", "t", "yes", "y":
		remove = true
	default:
		return nil, controller.Failure("bad_request", "remove_volumes必须是true或false")
	}
	res, ce := c.d.Ops.ComposeRemove(ctx, r.AgentID, envelope.ComposeOpPayload{Name: r.Name, RemoveVolumes: remove})
	if ce != nil {
		return nil, controller.Failure(ce.Code, "删除未完成，编排记录已保留："+ce.Message)
	}
	if e := c.d.DB.DeleteComposeStack(ctx, r.AgentID, r.Name); e != nil {
		return nil, c.storeError(e, "编排不存在")
	}
	// 编排删了，它下面容器留下的资源历史与告警记录也一起清掉；失败只记日志，
	// 因为这些行没有入口能查到，最坏情况就是多占几天磁盘直到保留期到期。
	if e := c.d.DB.PurgeMonitorProjectData(ctx, r.AgentID, r.Name); e != nil {
		c.d.Log.Error("删除编排后清理监控数据失败，将在保留期到期后自动清理", "agent", r.AgentID, "name", r.Name, "err", e)
	}
	c.d.Log.Info("删除编排", "agent", r.AgentID, "name", r.Name, "下发成功", true)
	return &api.DeleteRes{Name: r.Name, SyncOK: true, SyncHint: "", Result: comp.SyncResult(res, true), ConfigHash: rec.ConfigHash}, nil
}

const unmanageAutoAdoptReason = "已手动解除纳管，后台不再自动重新接管；如需纳管请手动登记或点击重试扫描"

// Unmanage 解除编排纳管：清理 Agent 工作区副本（若在线且支持）、删除 Hub 纳管记录并标记不再自动接管。
// 绝不停止、重启或删除任何运行中的容器、网络与数据卷。
func (c *Controller) Unmanage(ctx context.Context, r *api.UnmanageReq) (*api.UnmanageRes, error) {
	if e := c.check(ctx, r.AgentID, r.Name, user.PermManage); e != nil {
		return nil, e
	}
	if _, e := c.d.DB.GetComposeStack(ctx, r.AgentID, r.Name); e != nil {
		return nil, c.storeError(e, "编排不存在")
	}

	workspaceCleaned := true
	syncHint := ""
	if _, ce := c.d.Ops.ComposeUnmanage(ctx, r.AgentID, envelope.ComposeOpPayload{Name: r.Name}); ce != nil {
		switch ce.Code {
		case envelope.CodeAgentOffline:
			workspaceCleaned = false
			syncHint = "已从 Arkade 移除纳管记录；由于目标服务器当前离线，未能清理 Agent 工作区副本，容器未受影响"
		case envelope.CodeUnsupported:
			workspaceCleaned = false
			syncHint = "已从 Arkade 移除纳管记录；目标 Agent 版本暂不支持自动清理工作区副本，升级 Agent 后可按需处理，容器未受影响"
		default:
			return nil, controller.Failure(ce.Code, "解除纳管未完成，编排记录已保留："+ce.Message)
		}
	}

	if e := c.d.DB.DeleteComposeStack(ctx, r.AgentID, r.Name); e != nil {
		return nil, c.storeError(e, "编排不存在")
	}
	if e := c.d.DB.PurgeMonitorProjectData(ctx, r.AgentID, r.Name); e != nil {
		c.d.Log.Error("解除纳管后清理监控数据失败，将在保留期到期后自动清理", "agent", r.AgentID, "name", r.Name, "err", e)
	}
	if c.d.MarkAutoAdoptSkipped != nil {
		c.d.MarkAutoAdoptSkipped(ctx, r.AgentID, r.Name, unmanageAutoAdoptReason)
	} else {
		_ = c.d.DB.SaveAutoAdoptState(ctx, r.AgentID, r.Name, store.AutoAdoptState{
			Status:        store.AutoAdoptStatusSkipped,
			Reason:        unmanageAutoAdoptReason,
			LastScannedAt: time.Now().UTC(),
		})
	}
	c.d.Log.Info("解除编排纳管", "agent", r.AgentID, "name", r.Name, "workspace_cleaned", workspaceCleaned)
	return &api.UnmanageRes{
		Name:             r.Name,
		Unmanaged:        true,
		WorkspaceCleaned: workspaceCleaned,
		SyncHint:         syncHint,
	}, nil
}
