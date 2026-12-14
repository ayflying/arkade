package stacks

import (
	api "arkade/hub/api/stacks/v1"
	"arkade/hub/internal/controller"
	comp "arkade/hub/internal/service/compose"
	"arkade/hub/internal/user"
	"context"
	"strings"
	"time"
)

// GetEnv 返回已纳管编排的环境变量名列表与当前版本号，绝不返回任何变量值。
func (c *Controller) GetEnv(ctx context.Context, r *api.GetEnvReq) (*api.GetEnvRes, error) {
	if err := c.check(ctx, r.AgentID, r.Name, user.PermView); err != nil {
		return nil, err
	}
	rec, err := c.d.DB.GetComposeStack(ctx, r.AgentID, r.Name)
	if err != nil {
		return nil, c.storeError(err, "编排不存在")
	}
	if c.d.Ops != nil && comp.CanAutoSyncLive(rec) {
		rec, _ = comp.SyncLiveFromAgent(ctx, c.d.DB, c.d.Ops, c.d.Log, r.AgentID, rec)
	}
	keys, err := comp.ListEnvKeys(rec.EnvContent)
	if err != nil {
		return nil, controller.Failure("bad_request", err.Error())
	}
	secret(ctx)
	return &api.GetEnvRes{
		Version: rec.Version,
		HasEnv:  strings.TrimSpace(rec.EnvContent) != "",
		Keys:    keys,
	}, nil
}

// PatchEnv 按键新增、修改或删除已纳管编排的 .env 环境变量；只保存，不部署，不返回值。
func (c *Controller) PatchEnv(ctx context.Context, r *api.PatchEnvReq) (*api.PatchEnvRes, error) {
	if err := c.check(ctx, r.AgentID, r.Name, user.PermManage); err != nil {
		return nil, err
	}
	var p api.PatchEnvInput
	if err := decode(ctx, &p); err != nil {
		return nil, controller.Failure("bad_request", "环境变量更新请求格式无效")
	}
	totalOps := len(p.Updates) + len(p.Deletes)
	if p.Version <= 0 || totalOps == 0 || totalOps > 128 {
		return nil, controller.PublicFailure("bad_request", "必须提供当前版本及 1 至 128 个待更新或删除的变量")
	}
	old, err := c.d.DB.GetComposeStack(ctx, r.AgentID, r.Name)
	if err != nil {
		return nil, c.storeError(err, "编排不存在")
	}
	if old.Version != p.Version {
		return nil, c.versionConflictError(ctx, r.AgentID, r.Name, p.Version)
	}
	env, changed, deleted, err := comp.PatchEnv(old.EnvContent, p.Updates, p.Deletes)
	if err != nil {
		return nil, controller.PublicFailure("bad_request", err.Error())
	}
	if err := comp.ValidateEnv(env); err != nil {
		return nil, controller.PublicFailure("bad_request", err.Error())
	}
	if changed == nil {
		changed = []string{}
	}
	if deleted == nil {
		deleted = []string{}
	}
	if len(changed) == 0 && len(deleted) == 0 {
		return &api.PatchEnvRes{Version: old.Version, ChangedKeys: changed, DeletedKeys: deleted}, nil
	}
	// 只保存 Hub 记录；部署时再通过现有流程下发完整配置。
	rec, ok, err := c.d.DB.UpdateComposeProject(ctx, r.AgentID, r.Name, old.Content, env, comp.ProjectHash(old.Content, env), p.Version, time.Now().UTC())
	if err != nil {
		return nil, controller.Failure("internal", "保存环境变量失败")
	}
	if !ok {
		return nil, c.versionConflictError(ctx, r.AgentID, r.Name, p.Version)
	}
	return &api.PatchEnvRes{Version: rec.Version, ChangedKeys: changed, DeletedKeys: deleted}, nil
}

// ReplaceEnv 整份替换已纳管编排的 .env 文本（空字符串表示清空），不动 Compose YAML；只保存，不部署，不返回值。
func (c *Controller) ReplaceEnv(ctx context.Context, r *api.ReplaceEnvReq) (*api.ReplaceEnvRes, error) {
	if err := c.check(ctx, r.AgentID, r.Name, user.PermManage); err != nil {
		return nil, err
	}
	var p api.ReplaceEnvInput
	if err := decode(ctx, &p); err != nil {
		return nil, controller.Failure("bad_request", "环境变量替换请求格式无效")
	}
	if p.Version <= 0 || p.EnvContent == nil {
		return nil, controller.PublicFailure("bad_request", "必须提供当前版本及 env_content（传空字符串表示清空 .env）")
	}
	env := *p.EnvContent
	keys, err := comp.ListEnvKeys(env)
	if err != nil {
		return nil, controller.PublicFailure("bad_request", err.Error())
	}
	old, err := c.d.DB.GetComposeStack(ctx, r.AgentID, r.Name)
	if err != nil {
		return nil, c.storeError(err, "编排不存在")
	}
	if old.Version != p.Version {
		return nil, c.versionConflictError(ctx, r.AgentID, r.Name, p.Version)
	}
	hasEnv := strings.TrimSpace(env) != ""
	if old.EnvContent == env {
		return &api.ReplaceEnvRes{Version: old.Version, HasEnv: hasEnv, Keys: keys}, nil
	}
	rec, ok, err := c.d.DB.UpdateComposeProject(ctx, r.AgentID, r.Name, old.Content, env, comp.ProjectHash(old.Content, env), p.Version, time.Now().UTC())
	if err != nil {
		return nil, controller.Failure("internal", "保存环境变量失败")
	}
	if !ok {
		return nil, c.versionConflictError(ctx, r.AgentID, r.Name, p.Version)
	}
	return &api.ReplaceEnvRes{Version: rec.Version, HasEnv: hasEnv, Keys: keys}, nil
}
