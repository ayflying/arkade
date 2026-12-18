package k8s

import (
	"context"
	"strings"

	api "arkade/hub/api/k8s/v1"
	"arkade/hub/internal/controller"
	"arkade/hub/internal/user"
	"arkade/protocol/envelope"
)

func (c *Controller) ScaleWorkload(ctx context.Context, req *api.ScaleWorkloadReq) (*api.ActionRes, error) {
	if err := c.access.Require(ctx, req.AgentID, user.PermOperate); err != nil {
		return nil, err
	}
	ns, name, verr := requireNSAndName(req.Namespace, req.Name)
	if verr != nil {
		return nil, verr
	}
	if req.Replicas < 0 || req.Replicas > 500 {
		return nil, controller.Failure("bad_request", "副本数必须在 0 到 500 之间")
	}
	out, err := c.deps.Ops.K8sScaleWorkload(ctx, req.AgentID, envelope.K8sWorkloadScalePayload{
		Kind: strings.TrimSpace(req.Kind), Namespace: ns, Name: name, Replicas: req.Replicas,
	})
	if err != nil {
		return nil, controller.ConnectionError(err)
	}
	return &api.ActionRes{OK: out.OK, Message: out.Message}, nil
}

func (c *Controller) RestartWorkload(ctx context.Context, req *api.RestartWorkloadReq) (*api.ActionRes, error) {
	if err := c.access.Require(ctx, req.AgentID, user.PermOperate); err != nil {
		return nil, err
	}
	ns, name, verr := requireNSAndName(req.Namespace, req.Name)
	if verr != nil {
		return nil, verr
	}
	out, err := c.deps.Ops.K8sRestartWorkload(ctx, req.AgentID, envelope.K8sWorkloadRef{
		Kind: strings.TrimSpace(req.Kind), Namespace: ns, Name: name,
	})
	if err != nil {
		return nil, controller.ConnectionError(err)
	}
	return &api.ActionRes{OK: out.OK, Message: out.Message}, nil
}

func (c *Controller) SetWorkloadImage(ctx context.Context, req *api.SetWorkloadImageReq) (*api.ActionRes, error) {
	if err := c.access.Require(ctx, req.AgentID, user.PermManage); err != nil {
		return nil, err
	}
	ns, name, verr := requireNSAndName(req.Namespace, req.Name)
	if verr != nil {
		return nil, verr
	}
	image := strings.TrimSpace(req.Image)
	if image == "" {
		return nil, controller.Failure("bad_request", "新镜像地址不能为空")
	}
	out, err := c.deps.Ops.K8sSetWorkloadImage(ctx, req.AgentID, envelope.K8sWorkloadSetImagePayload{
		Kind: strings.TrimSpace(req.Kind), Namespace: ns, Name: name,
		Container: strings.TrimSpace(req.Container), Image: image,
	})
	if err != nil {
		return nil, controller.ConnectionError(err)
	}
	return &api.ActionRes{OK: out.OK, Message: out.Message}, nil
}

func (c *Controller) DeletePod(ctx context.Context, req *api.DeletePodReq) (*api.ActionRes, error) {
	if err := c.access.Require(ctx, req.AgentID, user.PermOperate); err != nil {
		return nil, err
	}
	ns, name, verr := requireNSAndName(req.Namespace, req.Name)
	if verr != nil {
		return nil, verr
	}
	out, err := c.deps.Ops.K8sDeletePod(ctx, req.AgentID, envelope.K8sPodRef{Namespace: ns, Name: name})
	if err != nil {
		return nil, controller.ConnectionError(err)
	}
	return &api.ActionRes{OK: out.OK, Message: out.Message}, nil
}

func (c *Controller) PodExec(ctx context.Context, req *api.PodExecReq) (*api.PodExecRes, error) {
	if err := c.access.Require(ctx, req.AgentID, user.PermManage); err != nil {
		return nil, err
	}
	ns, name, verr := requireNSAndName(req.Namespace, req.Name)
	if verr != nil {
		return nil, verr
	}
	if len(req.Command) == 0 || len(req.Command) > 64 {
		return nil, controller.Failure("bad_request", "命令参数数量必须在 1 到 64 之间")
	}
	out, err := c.deps.Ops.K8sExecPod(ctx, req.AgentID, envelope.K8sPodExecPayload{
		Namespace:  ns,
		Name:       name,
		Container:  strings.TrimSpace(req.Container),
		Command:    req.Command,
		TimeoutSec: req.TimeoutSec,
	})
	if err != nil {
		return nil, controller.ConnectionError(err)
	}
	return &api.PodExecRes{Result: out}, nil
}
