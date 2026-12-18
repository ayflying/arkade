package k8s

import (
	"context"
	"errors"
	"strings"
	"time"

	api "arkade/hub/api/k8s/v1"
	"arkade/hub/internal/controller"
	"arkade/hub/internal/store"
	"arkade/hub/internal/user"
	"arkade/protocol/envelope"
)

func (c *Controller) AdoptCandidates(ctx context.Context, req *api.AdoptCandidatesReq) (*api.AdoptCandidatesRes, error) {
	if err := c.access.Require(ctx, req.AgentID, user.PermView); err != nil {
		return nil, err
	}
	out, err := c.deps.Ops.K8sAdoptCandidates(ctx, req.AgentID, strings.TrimSpace(req.Namespace))
	if err != nil {
		return nil, controller.ConnectionError(err)
	}
	items := out.Items
	if items == nil {
		items = []envelope.K8sAdoptCandidate{}
	}
	return &api.AdoptCandidatesRes{AgentID: req.AgentID, Items: items}, nil
}

func (c *Controller) AdoptPreview(ctx context.Context, req *api.AdoptPreviewReq) (*api.AdoptPreviewRes, error) {
	if err := c.access.Require(ctx, req.AgentID, user.PermManage); err != nil {
		return nil, err
	}
	var body struct {
		Namespace string                    `json:"namespace"`
		Resources []envelope.K8sResourceRef `json:"resources"`
	}
	if err := decodeJSON(ctx, &body); err != nil {
		return nil, err
	}
	if len(body.Resources) == 0 {
		return nil, controller.Failure("bad_request", "请至少选择一个要接管的资源")
	}
	if len(body.Resources) > 100 {
		return nil, controller.Failure("bad_request", "单次接管资源数量不能超过 100 个")
	}
	out, err := c.deps.Ops.K8sAdoptPreview(ctx, req.AgentID, envelope.K8sAdoptExportPayload{
		Namespace: strings.TrimSpace(body.Namespace),
		Resources: body.Resources,
	})
	if err != nil {
		return nil, controller.ConnectionError(err)
	}
	return &api.AdoptPreviewRes{YAML: out.YAML, Count: out.Count}, nil
}

// AdoptStack 将集群内已运行的 K8s 资源无感纳管为 Arkade 应用编排：
// 1. 先检查编排名不重复；
// 2. 向集群内勾选对象补打 metadata.labels["arkade.io/stack"] 标签（不修改 Pod 模板，零重启零停服）；
// 3. 在 Hub 持久化为 v1 已部署编排及第 1 版历史快照。
func (c *Controller) AdoptStack(ctx context.Context, req *api.AdoptStackReq) (*api.StackMutationRes, error) {
	if err := c.access.Require(ctx, req.AgentID, user.PermManage); err != nil {
		return nil, err
	}
	var body struct {
		Name       string                    `json:"name"`
		Namespace  string                    `json:"namespace"`
		Content    string                    `json:"content"`
		EnvContent string                    `json:"env_content"`
		Note       string                    `json:"note"`
		Resources  []envelope.K8sResourceRef `json:"resources"`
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
	if len(body.Resources) == 0 {
		return nil, controller.Failure("bad_request", "请至少选择一个要接管的资源")
	}
	if len(body.Resources) > 100 {
		return nil, controller.Failure("bad_request", "单次接管资源数量不能超过 100 个")
	}

	// 先查重，避免集群先打了标签但入库撞名。
	if _, err := c.deps.DB.GetK8sStack(ctx, req.AgentID, name); err == nil {
		return nil, &controller.Error{Status: 409, Code: "conflict", Message: "编排名称已存在，请换一个名称"}
	} else if !errors.Is(err, store.ErrNotFound) {
		return nil, mapStackStoreErr(err)
	}

	ns := strings.TrimSpace(body.Namespace)
	if ns == "" {
		ns = strings.TrimSpace(body.Resources[0].Namespace)
	}
	if ns == "" {
		ns = "default"
	}

	labeled, cerr := c.deps.Ops.K8sAdoptLabel(ctx, req.AgentID, envelope.K8sAdoptLabelPayload{
		StackName: name,
		Namespace: ns,
		Resources: body.Resources,
	})
	if cerr != nil {
		return nil, controller.ConnectionError(cerr)
	}

	note := strings.TrimSpace(body.Note)
	if note == "" {
		note = "从集群已有资源无感接管"
	}
	uid, _ := c.currentUserID(ctx)
	rec, err := c.deps.DB.CreateK8sStack(ctx, store.K8sStackRecord{
		AgentID:    req.AgentID,
		Name:       name,
		Namespace:  ns,
		Content:    body.Content,
		EnvContent: body.EnvContent,
		LastStatus: "applied",
		AppliedAt:  time.Now().UTC().Unix(),
	}, uid, note)
	if err != nil {
		return nil, mapStackStoreErr(err)
	}
	return &api.StackMutationRes{
		Stack:   toStackView(rec, true),
		Applied: labeled.Applied,
	}, nil
}
