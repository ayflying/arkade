package k8s

import (
	"context"
	"strings"

	api "arkade/hub/api/k8s/v1"
	"arkade/hub/internal/controller"
	"arkade/hub/internal/user"
	"arkade/protocol/envelope"
)

func (c *Controller) CordonNode(ctx context.Context, req *api.CordonNodeReq) (*api.ActionRes, error) {
	if err := c.access.Require(ctx, req.AgentID, user.PermManage); err != nil {
		return nil, err
	}
	name := strings.TrimSpace(req.Name)
	if name == "" {
		return nil, controller.Failure("bad_request", "节点名称不能为空")
	}
	var body struct {
		Unschedulable bool `json:"unschedulable"`
	}
	if err := decodeJSON(ctx, &body); err != nil {
		return nil, err
	}
	out, err := c.deps.Ops.K8sCordonNode(ctx, req.AgentID, envelope.K8sNodeCordonPayload{
		Name:          name,
		Unschedulable: body.Unschedulable,
	})
	if err != nil {
		return nil, controller.ConnectionError(err)
	}
	return &api.ActionRes{OK: out.OK, Message: out.Message}, nil
}

func (c *Controller) DrainNode(ctx context.Context, req *api.DrainNodeReq) (*api.DrainNodeRes, error) {
	if err := c.access.Require(ctx, req.AgentID, user.PermManage); err != nil {
		return nil, err
	}
	name := strings.TrimSpace(req.Name)
	if name == "" {
		return nil, controller.Failure("bad_request", "节点名称不能为空")
	}
	var body struct {
		GracePeriodSec int `json:"grace_period_sec"`
	}
	_ = decodeJSON(ctx, &body)
	out, err := c.deps.Ops.K8sDrainNode(ctx, req.AgentID, envelope.K8sNodeDrainPayload{
		Name:           name,
		GracePeriodSec: body.GracePeriodSec,
	})
	if err != nil {
		return nil, controller.ConnectionError(err)
	}
	return &api.DrainNodeRes{
		OK:      out.OK,
		Evicted: out.Evicted,
		Skipped: out.Skipped,
		Message: out.Message,
	}, nil
}

func (c *Controller) DeleteNode(ctx context.Context, req *api.DeleteNodeReq) (*api.ActionRes, error) {
	// 移除集群节点属于高危集群变更，收口为管理员权限。
	if _, err := c.access.Admin(ctx); err != nil {
		return nil, err
	}
	name := strings.TrimSpace(req.Name)
	if name == "" {
		return nil, controller.Failure("bad_request", "节点名称不能为空")
	}
	out, err := c.deps.Ops.K8sDeleteNode(ctx, req.AgentID, envelope.K8sNodeRef{Name: name})
	if err != nil {
		return nil, controller.ConnectionError(err)
	}
	return &api.ActionRes{OK: out.OK, Message: out.Message}, nil
}

func (c *Controller) UpdateNodeLabels(ctx context.Context, req *api.UpdateNodeLabelsReq) (*api.ActionRes, error) {
	if err := c.access.Require(ctx, req.AgentID, user.PermManage); err != nil {
		return nil, err
	}
	name := strings.TrimSpace(req.Name)
	if name == "" {
		return nil, controller.Failure("bad_request", "节点名称不能为空")
	}
	var body struct {
		Labels map[string]*string `json:"labels"`
	}
	if err := decodeJSON(ctx, &body); err != nil {
		return nil, err
	}
	if len(body.Labels) == 0 {
		return nil, controller.Failure("bad_request", "请至少提交一个标签变更")
	}
	out, err := c.deps.Ops.K8sUpdateNodeLabels(ctx, req.AgentID, envelope.K8sNodeLabelsPayload{
		Name:   name,
		Labels: body.Labels,
	})
	if err != nil {
		return nil, controller.ConnectionError(err)
	}
	return &api.ActionRes{OK: out.OK, Message: out.Message}, nil
}
