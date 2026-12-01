package stacks

// revisions.go 实现编排配置漂移 Diff 对比、显式二选一漂移解决与历史版本回滚控制器。
//
// 安全与并发原则：
//   - 漂移对比与历史版本详情均可能涉及 .env 敏感信息，统一要求 PermManage 且加 Cache-Control: no-store；
//   - 漂移解决绝不做三方自动合并，强制用户显式选择 adopt_live 或 push_hub，并用 CAS 版本锁防并发覆盖；
//   - 回滚只产生新的递增版本并追加 revision 记录，不破坏已有历史时间轴。

import (
	"context"
	"fmt"
	"strconv"
	"strings"
	"time"

	api "arkade/hub/api/stacks/v1"
	"arkade/hub/internal/controller"
	comp "arkade/hub/internal/service/compose"
	"arkade/hub/internal/store"
	"arkade/hub/internal/user"
	"arkade/protocol/envelope"
)

func parsePositiveVersion(raw string) (int64, error) {
	v, err := strconv.ParseInt(strings.TrimSpace(raw), 10, 64)
	if err != nil || v <= 0 {
		return 0, controller.Failure("bad_request", "版本号必须为正整数")
	}
	return v, nil
}

func (c *Controller) currentOperatorID(ctx context.Context) string {
	if c.d.Session == nil {
		return ""
	}
	if u, ok := c.d.Session.CurrentUser(ctx); ok {
		return u.ID
	}
	return ""
}

func toTextDiffView(in comp.TextDiffResult) api.TextDiffView {
	lines := make([]api.DiffLineView, 0, len(in.Lines))
	for _, l := range in.Lines {
		lines = append(lines, api.DiffLineView{
			Kind:    l.Kind,
			OldLine: l.OldLine,
			NewLine: l.NewLine,
			Text:    l.Text,
		})
	}
	return api.TextDiffView{
		Changed:      in.Changed,
		AddedLines:   in.AddedLines,
		RemovedLines: in.RemovedLines,
		Truncated:    in.Truncated,
		Lines:        lines,
	}
}

func toEnvDiffView(in comp.EnvDiffResult) api.EnvDiffView {
	items := make([]api.EnvDiffItemView, 0, len(in.Items))
	for _, it := range in.Items {
		items = append(items, api.EnvDiffItemView{
			Key:        it.Key,
			Status:     it.Status,
			OldPreview: it.OldPreview,
			NewPreview: it.NewPreview,
		})
	}
	return api.EnvDiffView{Changed: in.Changed, Items: items}
}

// DriftDiff 拉取 Agent 工作区实时配置，并与 Hub 记录生成行级 Diff 与 .env 键级差异。
func (c *Controller) DriftDiff(ctx context.Context, r *api.DriftDiffReq) (*api.DriftDiffRes, error) {
	if err := c.check(ctx, r.AgentID, r.Name, user.PermManage); err != nil {
		return nil, err
	}
	secret(ctx)

	rec, err := c.d.DB.GetComposeStack(ctx, r.AgentID, r.Name)
	if err != nil {
		return nil, c.storeError(err, "编排不存在")
	}
	live, ce := c.d.Ops.ComposeConfigRead(ctx, r.AgentID, envelope.ComposeConfigReadPayload{Name: r.Name})
	if ce != nil {
		return nil, controller.ConnectionError(ce)
	}

	inSync := live.Exists && live.ConfigHash == rec.ConfigHash
	return &api.DriftDiffRes{
		Name:          r.Name,
		InSync:        inSync,
		LiveExists:    live.Exists,
		HubVersion:    rec.Version,
		HubHash:       rec.ConfigHash,
		LiveHash:      live.ConfigHash,
		HubHasEnv:     strings.TrimSpace(rec.EnvContent) != "",
		LiveHasEnv:    live.HasEnv,
		LiveUpdatedAt: live.UpdatedAt,
		ComposeDiff:   toTextDiffView(comp.ComputeTextDiff(rec.Content, live.Content)),
		EnvDiff:       toEnvDiffView(comp.ComputeEnvDiff(rec.EnvContent, live.EnvContent)),
	}, nil
}

// DriftResolve 显式解决配置漂移：adopt_live（以线上为准同步到 Hub）或 push_hub（以 Hub 为准下发覆盖服务器）。
func (c *Controller) DriftResolve(ctx context.Context, r *api.DriftResolveReq) (*api.DriftResolveRes, error) {
	if err := c.check(ctx, r.AgentID, r.Name, user.PermManage); err != nil {
		return nil, err
	}
	var p api.DriftResolveInput
	if err := decode(ctx, &p); err != nil {
		return nil, err
	}
	if p.Version <= 0 {
		return nil, controller.Failure("bad_request", "必须提供当前 version（乐观锁版本号）")
	}

	rec, err := c.d.DB.GetComposeStack(ctx, r.AgentID, r.Name)
	if err != nil {
		return nil, c.storeError(err, "编排不存在")
	}
	if rec.Version != p.Version {
		return nil, controller.Failure("conflict", "编排版本已变化，请刷新后再解决漂移")
	}

	switch strings.TrimSpace(p.Strategy) {
	case "adopt_live":
		live, ce := c.d.Ops.ComposeConfigRead(ctx, r.AgentID, envelope.ComposeConfigReadPayload{Name: r.Name})
		if ce != nil {
			return nil, controller.ConnectionError(ce)
		}
		if !live.Exists || strings.TrimSpace(live.Content) == "" {
			return nil, controller.Failure("bad_request", "服务器上不存在可采纳的 compose.yml 文件")
		}
		if err := comp.ValidateContent(live.Content); err != nil {
			return nil, controller.Failure("bad_request", "服务器上的 compose.yml 校验失败: "+err.Error())
		}
		if err := comp.ValidateEnv(live.EnvContent); err != nil {
			return nil, controller.Failure("bad_request", "服务器上的 .env 校验失败: "+err.Error())
		}
		hash := comp.ProjectHash(live.Content, live.EnvContent)
		updated, ok, uerr := c.d.DB.UpdateComposeProject(ctx, r.AgentID, r.Name, live.Content, live.EnvContent, hash, p.Version, time.Now().UTC())
		if uerr != nil {
			return nil, c.storeError(uerr, "编排不存在")
		}
		if !ok {
			return nil, controller.Failure("conflict", "编排已被他人修改，请刷新后重试")
		}
		_ = c.d.DB.MarkComposeStackSynced(ctx, r.AgentID, r.Name)
		_ = c.d.DB.RecordComposeRevision(ctx, store.ComposeStackRevision{
			AgentID:    r.AgentID,
			StackName:  r.Name,
			Version:    updated.Version,
			Content:    updated.Content,
			EnvContent: updated.EnvContent,
			ConfigHash: updated.ConfigHash,
			Source:     "drift_adopt",
			OperatorID: c.currentOperatorID(ctx),
			Note:       "以服务器线上文件为准同步到 Hub",
			CreatedAt:  updated.UpdatedAt,
		}, store.DefaultMaxStackRevisions)
		c.d.Log.Info("解决配置漂移（采纳线上）", "agent", r.AgentID, "name", r.Name, "version", updated.Version)
		return &api.DriftResolveRes{
			Name:       r.Name,
			Strategy:   "adopt_live",
			Version:    updated.Version,
			ConfigHash: updated.ConfigHash,
			SyncOK:     true,
		}, nil

	case "push_hub":
		var regAuths []envelope.RegistryAuth
		if c.d.ResolveRegistries != nil {
			auths, rerr := c.d.ResolveRegistries(ctx, r.AgentID, rec.Name, rec.Content, rec.EnvContent)
			if rerr != nil {
				return nil, controller.Failure("internal", "解析镜像仓库授权凭据失败")
			}
			regAuths = auths
		}
		_, ce := c.d.Ops.ComposeUp(ctx, r.AgentID, envelope.ComposeSpecPayload{
			Name:          rec.Name,
			Content:       rec.Content,
			EnvContent:    rec.EnvContent,
			ContentHash:   rec.ConfigHash,
			RegistryAuths: regAuths,
		})
		if ce != nil {
			return nil, controller.ConnectionError(ce)
		}
		_ = c.d.DB.MarkComposeStackSynced(ctx, r.AgentID, r.Name)
		c.d.Log.Info("解决配置漂移（下发 Hub 覆盖）", "agent", r.AgentID, "name", r.Name, "version", rec.Version)
		return &api.DriftResolveRes{
			Name:       r.Name,
			Strategy:   "push_hub",
			Version:    rec.Version,
			ConfigHash: rec.ConfigHash,
			SyncOK:     true,
		}, nil

	default:
		return nil, controller.Failure("bad_request", "strategy 必须为 adopt_live 或 push_hub")
	}
}

// ListRevisions 列出编排最近保存的配置历史版本摘要。
func (c *Controller) ListRevisions(ctx context.Context, r *api.RevisionsReq) (*api.RevisionsRes, error) {
	if err := c.check(ctx, r.AgentID, r.Name, user.PermView); err != nil {
		return nil, err
	}
	rec, err := c.d.DB.GetComposeStack(ctx, r.AgentID, r.Name)
	if err != nil {
		return nil, c.storeError(err, "编排不存在")
	}
	revs, err := c.d.DB.ListComposeRevisions(ctx, r.AgentID, r.Name, store.DefaultMaxStackRevisions)
	if err != nil {
		return nil, c.storeError(err, "查询配置历史版本失败")
	}
	// 兼容存量老编排：若尚未产生任何历史记录，把当前版本补记为初始快照。
	if len(revs) == 0 {
		seed := store.ComposeStackRevision{
			AgentID:    rec.AgentID,
			StackName:  rec.Name,
			Version:    rec.Version,
			Content:    rec.Content,
			EnvContent: rec.EnvContent,
			ConfigHash: rec.ConfigHash,
			Source:     "snapshot",
			Note:       "当前基线版本",
			CreatedAt:  rec.UpdatedAt,
		}
		_ = c.d.DB.RecordComposeRevision(ctx, seed, store.DefaultMaxStackRevisions)
		revs = []store.ComposeStackRevision{seed}
	}

	items := make([]api.RevisionSummaryView, 0, len(revs))
	for _, item := range revs {
		items = append(items, api.RevisionSummaryView{
			Version:    item.Version,
			ConfigHash: item.ConfigHash,
			Source:     item.Source,
			Note:       item.Note,
			HasEnv:     strings.TrimSpace(item.EnvContent) != "",
			CreatedAt:  item.CreatedAt.Unix(),
			IsCurrent:  item.Version == rec.Version,
		})
	}
	return &api.RevisionsRes{
		Name:           r.Name,
		CurrentVersion: rec.Version,
		Revisions:      items,
	}, nil
}

// GetRevision 读取指定历史版本详情，并计算“从当前版本回滚到该历史版本”的 Diff。
func (c *Controller) GetRevision(ctx context.Context, r *api.RevisionDetailReq) (*api.RevisionDetailRes, error) {
	if err := c.check(ctx, r.AgentID, r.Name, user.PermManage); err != nil {
		return nil, err
	}
	secret(ctx)

	targetVer, err := parsePositiveVersion(r.RevisionVersion)
	if err != nil {
		return nil, err
	}
	rec, err := c.d.DB.GetComposeStack(ctx, r.AgentID, r.Name)
	if err != nil {
		return nil, c.storeError(err, "编排不存在")
	}
	rev, err := c.d.DB.GetComposeRevision(ctx, r.AgentID, r.Name, targetVer)
	if err != nil {
		return nil, c.storeError(err, "历史版本不存在")
	}
	return &api.RevisionDetailRes{
		Name:               r.Name,
		Version:            rev.Version,
		CurrentVersion:     rec.Version,
		ConfigHash:         rev.ConfigHash,
		Source:             rev.Source,
		Note:               rev.Note,
		HasEnv:             strings.TrimSpace(rev.EnvContent) != "",
		CreatedAt:          rev.CreatedAt.Unix(),
		Content:            rev.Content,
		ComposeDiffCurrent: toTextDiffView(comp.ComputeTextDiff(rec.Content, rev.Content)),
		EnvDiffCurrent:     toEnvDiffView(comp.ComputeEnvDiff(rec.EnvContent, rev.EnvContent)),
	}, nil
}

// RollbackRevision 将编排配置回滚到指定历史版本（生成递增新版本，可选立即部署）。
func (c *Controller) RollbackRevision(ctx context.Context, r *api.RevisionRollbackReq) (*api.RevisionRollbackRes, error) {
	if err := c.check(ctx, r.AgentID, r.Name, user.PermManage); err != nil {
		return nil, err
	}
	targetVer, err := parsePositiveVersion(r.RevisionVersion)
	if err != nil {
		return nil, err
	}
	var p api.RevisionRollbackInput
	if err := decode(ctx, &p); err != nil {
		return nil, err
	}
	if p.CurrentVersion <= 0 {
		return nil, controller.Failure("bad_request", "必须提供 current_version（乐观锁版本号）")
	}

	cur, err := c.d.DB.GetComposeStack(ctx, r.AgentID, r.Name)
	if err != nil {
		return nil, c.storeError(err, "编排不存在")
	}
	if cur.Version != p.CurrentVersion {
		return nil, controller.Failure("conflict", "编排版本已变化，请刷新后再回滚")
	}
	rev, err := c.d.DB.GetComposeRevision(ctx, r.AgentID, r.Name, targetVer)
	if err != nil {
		return nil, c.storeError(err, "目标历史版本不存在")
	}

	hash := comp.ProjectHash(rev.Content, rev.EnvContent)
	updated, ok, uerr := c.d.DB.UpdateComposeProject(ctx, r.AgentID, r.Name, rev.Content, rev.EnvContent, hash, p.CurrentVersion, time.Now().UTC())
	if uerr != nil {
		return nil, c.storeError(uerr, "编排不存在")
	}
	if !ok {
		return nil, controller.Failure("conflict", "编排已被他人修改，请刷新后重试")
	}
	_ = c.d.DB.RecordComposeRevision(ctx, store.ComposeStackRevision{
		AgentID:    r.AgentID,
		StackName:  r.Name,
		Version:    updated.Version,
		Content:    updated.Content,
		EnvContent: updated.EnvContent,
		ConfigHash: updated.ConfigHash,
		Source:     "rollback",
		OperatorID: c.currentOperatorID(ctx),
		Note:       fmt.Sprintf("从 v%d 回滚到 v%d", cur.Version, targetVer),
		CreatedAt:  updated.UpdatedAt,
	}, store.DefaultMaxStackRevisions)

	syncOK := false
	syncHint := "已回滚配置到 Hub，请确认后手动部署"
	if p.Deploy {
		var regAuths []envelope.RegistryAuth
		if c.d.ResolveRegistries != nil {
			auths, rerr := c.d.ResolveRegistries(ctx, r.AgentID, updated.Name, updated.Content, updated.EnvContent)
			if rerr == nil {
				regAuths = auths
			}
		}
		_, ce := c.d.Ops.ComposeUp(ctx, r.AgentID, envelope.ComposeSpecPayload{
			Name:          updated.Name,
			Content:       updated.Content,
			EnvContent:    updated.EnvContent,
			ContentHash:   updated.ConfigHash,
			RegistryAuths: regAuths,
		})
		if ce != nil {
			syncHint = "Hub 已回滚到新版本，但下发部署失败：" + ce.Message
		} else {
			syncOK = true
			syncHint = ""
			_ = c.d.DB.MarkComposeStackSynced(ctx, r.AgentID, r.Name)
		}
	}

	c.d.Log.Info("回滚编排配置版本", "agent", r.AgentID, "name", r.Name, "target", targetVer, "new_version", updated.Version, "deploy", p.Deploy, "sync_ok", syncOK)
	return &api.RevisionRollbackRes{
		Name:          r.Name,
		FromVersion:   cur.Version,
		TargetVersion: targetVer,
		NewVersion:    updated.Version,
		ConfigHash:    updated.ConfigHash,
		Deployed:      p.Deploy,
		SyncOK:        syncOK,
		SyncHint:      syncHint,
	}, nil
}
