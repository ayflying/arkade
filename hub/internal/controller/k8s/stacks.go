package k8s

import (
	"context"
	"errors"
	"strings"

	api "arkade/hub/api/k8s/v1"
	"arkade/hub/internal/controller"
	"arkade/hub/internal/store"
	"arkade/hub/internal/user"
	"arkade/protocol/envelope"
)

func toStackView(rec store.K8sStackRecord, withContent bool) api.K8sStackView {
	v := api.K8sStackView{
		AgentID:        rec.AgentID,
		Name:           rec.Name,
		Namespace:      rec.Namespace,
		Version:        rec.Version,
		ActiveRevision: rec.ActiveRevision,
		LastStatus:     rec.LastStatus,
		LastError:      rec.LastError,
		AppliedAt:      rec.AppliedAt,
		CreatedAt:      rec.CreatedAt,
		UpdatedAt:      rec.UpdatedAt,
	}
	if withContent {
		v.Content = rec.Content
		v.EnvContent = rec.EnvContent
	}
	return v
}

func (c *Controller) ListStacks(ctx context.Context, req *api.ListStacksReq) (*api.ListStacksRes, error) {
	if err := c.access.Require(ctx, req.AgentID, user.PermView); err != nil {
		return nil, err
	}
	records, err := c.deps.DB.ListK8sStacks(ctx, req.AgentID)
	if err != nil {
		return nil, (&controller.Error{Status: 500, Code: "internal", Message: "查询 K8s 编排列表失败"}).WithErr(err)
	}
	out := make([]api.K8sStackView, 0, len(records))
	for _, rec := range records {
		out = append(out, toStackView(rec, false))
	}
	return &api.ListStacksRes{AgentID: req.AgentID, Stacks: out}, nil
}

func (c *Controller) StackDetail(ctx context.Context, req *api.StackDetailReq) (*api.StackDetailRes, error) {
	if err := c.access.Require(ctx, req.AgentID, user.PermView); err != nil {
		return nil, err
	}
	rec, err := c.deps.DB.GetK8sStack(ctx, req.AgentID, strings.TrimSpace(req.Name))
	if err != nil {
		return nil, mapStackStoreErr(err)
	}
	res := &api.StackDetailRes{
		Stack:     toStackView(rec, true),
		Resources: []envelope.K8sAppliedResource{},
		Workloads: []envelope.K8sWorkloadSummary{},
		Pods:      []envelope.K8sPodSummary{},
	}
	// 实时拉取集群内带 arkade.io/stack=<name> 标签的资源；离线或失败时不阻断查看配置。
	if live, cerr := c.deps.Ops.K8sStackResources(ctx, req.AgentID, envelope.K8sStackQuery{
		StackName: rec.Name,
	}); cerr == nil {
		if live.Resources != nil {
			res.Resources = live.Resources
		}
		if live.Workloads != nil {
			res.Workloads = live.Workloads
		}
		if live.Pods != nil {
			res.Pods = live.Pods
		}
	}
	return res, nil
}

func (c *Controller) CreateStack(ctx context.Context, req *api.CreateStackReq) (*api.StackMutationRes, error) {
	if err := c.access.Require(ctx, req.AgentID, user.PermManage); err != nil {
		return nil, err
	}
	var body struct {
		Name       string `json:"name"`
		Namespace  string `json:"namespace"`
		Content    string `json:"content"`
		EnvContent string `json:"env_content"`
		Apply      bool   `json:"apply"`
		Note       string `json:"note"`
	}
	if err := decodeJSON(ctx, &body); err != nil {
		return nil, err
	}
	name := strings.TrimSpace(body.Name)
	if !stackNamePattern.MatchString(name) {
		return nil, controller.Failure("bad_request", "编排名称必须以小写字母或数字开头，仅允许小写字母、数字、-、_，最多 64 字符")
	}
	content := strings.TrimSpace(body.Content)
	if content == "" || len(content) > 1<<20 {
		return nil, controller.Failure("bad_request", "YAML 内容不能为空且不能超过 1 MiB")
	}
	if len(body.EnvContent) > 1<<20 {
		return nil, controller.Failure("bad_request", ".env 内容不能超过 1 MiB")
	}
	ns := strings.TrimSpace(body.Namespace)
	if ns == "" {
		ns = "default"
	}
	uid, _ := c.currentUserID(ctx)
	rec, err := c.deps.DB.CreateK8sStack(ctx, store.K8sStackRecord{
		AgentID:    req.AgentID,
		Name:       name,
		Namespace:  ns,
		Content:    body.Content,
		EnvContent: body.EnvContent,
	}, uid, strings.TrimSpace(body.Note))
	if err != nil {
		return nil, mapStackStoreErr(err)
	}
	var applied []envelope.K8sAppliedResource
	if body.Apply {
		applied, err = c.applyStackRecord(ctx, rec)
		if err != nil {
			return nil, err
		}
		rec, _ = c.deps.DB.GetK8sStack(ctx, req.AgentID, name)
	}
	return &api.StackMutationRes{Stack: toStackView(rec, true), Applied: applied}, nil
}

func (c *Controller) UpdateStack(ctx context.Context, req *api.UpdateStackReq) (*api.StackMutationRes, error) {
	if err := c.access.Require(ctx, req.AgentID, user.PermManage); err != nil {
		return nil, err
	}
	var body struct {
		Namespace  string `json:"namespace"`
		Content    string `json:"content"`
		EnvContent string `json:"env_content"`
		Version    int64  `json:"version"`
		Apply      bool   `json:"apply"`
		Note       string `json:"note"`
	}
	if err := decodeJSON(ctx, &body); err != nil {
		return nil, err
	}
	name := strings.TrimSpace(req.Name)
	content := strings.TrimSpace(body.Content)
	if name == "" || content == "" || len(content) > 1<<20 {
		return nil, controller.Failure("bad_request", "编排名称与 YAML 内容不能为空且不超过 1 MiB")
	}
	if len(body.EnvContent) > 1<<20 {
		return nil, controller.Failure("bad_request", ".env 内容不能超过 1 MiB")
	}
	if body.Version <= 0 {
		return nil, controller.Failure("bad_request", "必须提供当前 version 进行乐观锁校验")
	}
	uid, _ := c.currentUserID(ctx)
	rec, err := c.deps.DB.UpdateK8sStack(ctx, req.AgentID, name, body.Namespace, body.Content, body.EnvContent, body.Version, "update", uid, strings.TrimSpace(body.Note))
	if err != nil {
		return nil, mapStackStoreErr(err)
	}
	var applied []envelope.K8sAppliedResource
	if body.Apply {
		applied, err = c.applyStackRecord(ctx, rec)
		if err != nil {
			return nil, err
		}
		rec, _ = c.deps.DB.GetK8sStack(ctx, req.AgentID, name)
	}
	return &api.StackMutationRes{Stack: toStackView(rec, true), Applied: applied}, nil
}

func (c *Controller) ApplyStack(ctx context.Context, req *api.ApplyStackReq) (*api.StackMutationRes, error) {
	if err := c.access.Require(ctx, req.AgentID, user.PermManage); err != nil {
		return nil, err
	}
	rec, err := c.deps.DB.GetK8sStack(ctx, req.AgentID, strings.TrimSpace(req.Name))
	if err != nil {
		return nil, mapStackStoreErr(err)
	}
	applied, aerr := c.applyStackRecord(ctx, rec)
	if aerr != nil {
		return nil, aerr
	}
	rec, _ = c.deps.DB.GetK8sStack(ctx, req.AgentID, rec.Name)
	return &api.StackMutationRes{Stack: toStackView(rec, true), Applied: applied}, nil
}

func (c *Controller) ListStackRevisions(ctx context.Context, req *api.ListStackRevisionsReq) (*api.ListStackRevisionsRes, error) {
	if err := c.access.Require(ctx, req.AgentID, user.PermView); err != nil {
		return nil, err
	}
	revs, err := c.deps.DB.ListK8sStackRevisions(ctx, req.AgentID, strings.TrimSpace(req.Name), store.DefaultMaxStackRevisions)
	if err != nil {
		return nil, (&controller.Error{Status: 500, Code: "internal", Message: "查询历史版本失败"}).WithErr(err)
	}
	out := make([]api.K8sStackRevisionView, 0, len(revs))
	for _, r := range revs {
		out = append(out, api.K8sStackRevisionView{
			ID:         r.ID,
			Version:    r.Version,
			Namespace:  r.Namespace,
			Content:    r.Content,
			EnvContent: r.EnvContent,
			Source:     r.Source,
			OperatorID: r.OperatorID,
			Note:       r.Note,
			CreatedAt:  r.CreatedAt,
		})
	}
	return &api.ListStackRevisionsRes{Revisions: out}, nil
}

func (c *Controller) RollbackStack(ctx context.Context, req *api.RollbackStackReq) (*api.StackMutationRes, error) {
	if err := c.access.Require(ctx, req.AgentID, user.PermManage); err != nil {
		return nil, err
	}
	var body struct {
		Version int64 `json:"version"`
		Apply   bool  `json:"apply"`
	}
	if err := decodeJSON(ctx, &body); err != nil {
		return nil, err
	}
	if body.Version <= 0 {
		return nil, controller.Failure("bad_request", "必须指定要回滚的目标版本号")
	}
	name := strings.TrimSpace(req.Name)
	cur, err := c.deps.DB.GetK8sStack(ctx, req.AgentID, name)
	if err != nil {
		return nil, mapStackStoreErr(err)
	}
	target, err := c.deps.DB.GetK8sStackRevision(ctx, req.AgentID, name, body.Version)
	if err != nil {
		return nil, mapStackStoreErr(err)
	}
	uid, _ := c.currentUserID(ctx)
	updated, err := c.deps.DB.UpdateK8sStack(ctx, req.AgentID, name, target.Namespace, target.Content, target.EnvContent, cur.Version, "rollback", uid, "回滚到历史版本")
	if err != nil {
		return nil, mapStackStoreErr(err)
	}
	var applied []envelope.K8sAppliedResource
	if body.Apply {
		applied, err = c.applyStackRecord(ctx, updated)
		if err != nil {
			return nil, err
		}
		updated, _ = c.deps.DB.GetK8sStack(ctx, req.AgentID, name)
	}
	return &api.StackMutationRes{Stack: toStackView(updated, true), Applied: applied}, nil
}

func (c *Controller) DeleteStack(ctx context.Context, req *api.DeleteStackReq) (*api.DeleteStackRes, error) {
	if err := c.access.Require(ctx, req.AgentID, user.PermManage); err != nil {
		return nil, err
	}
	name := strings.TrimSpace(req.Name)
	rec, err := c.deps.DB.GetK8sStack(ctx, req.AgentID, name)
	if err != nil {
		return nil, mapStackStoreErr(err)
	}
	var deleted []envelope.K8sAppliedResource
	if strings.EqualFold(strings.TrimSpace(req.Purge), "true") {
		res, cerr := c.deps.Ops.K8sStackDelete(ctx, req.AgentID, envelope.K8sStackQuery{
			StackName: rec.Name,
			Namespace: rec.Namespace,
			Content:   rec.Content,
		})
		if cerr != nil {
			return nil, controller.ConnectionError(cerr)
		}
		deleted = res.Deleted
	}
	if derr := c.deps.DB.DeleteK8sStack(ctx, req.AgentID, name); derr != nil {
		return nil, mapStackStoreErr(derr)
	}
	return &api.DeleteStackRes{Deleted: deleted}, nil
}

func (c *Controller) applyStackRecord(ctx context.Context, rec store.K8sStackRecord) ([]envelope.K8sAppliedResource, error) {
	rendered, rerr := renderK8sTemplate(rec.Content, rec.EnvContent)
	if rerr != nil {
		_ = c.deps.DB.RecordK8sStackApplyStatus(ctx, rec.AgentID, rec.Name, "failed", rerr.Error())
		return nil, controller.Failure("bad_request", rerr.Error())
	}
	res, cerr := c.deps.Ops.K8sApply(ctx, rec.AgentID, envelope.K8sApplyPayload{
		StackName: rec.Name,
		Namespace: rec.Namespace,
		Content:   rendered,
	})
	if cerr != nil {
		_ = c.deps.DB.RecordK8sStackApplyStatus(ctx, rec.AgentID, rec.Name, "failed", cerr.Error())
		return nil, controller.ConnectionError(cerr)
	}
	_ = c.deps.DB.RecordK8sStackApplyStatus(ctx, rec.AgentID, rec.Name, "applied", "")
	return res.Applied, nil
}

func mapStackStoreErr(err error) error {
	switch {
	case errors.Is(err, store.ErrNotFound):
		return &controller.Error{Status: 404, Code: "not_found", Message: "K8s 编排不存在"}
	case errors.Is(err, store.ErrConflict):
		return &controller.Error{Status: 409, Code: "conflict", Message: "编排名称已存在或版本已变化，请刷新后重试"}
	default:
		return (&controller.Error{Status: 500, Code: "internal", Message: "K8s 编排数据库操作失败"}).WithErr(err)
	}
}
