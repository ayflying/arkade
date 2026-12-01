package registries

// controller.go 暴露管理员专属的镜像仓库统一授权管理接口。
// 所有响应均加 Cache-Control: no-store，密码永不回显。

import (
	"context"
	"errors"

	api "arkade/hub/api/registries/v1"
	"arkade/hub/internal/controller"
	"arkade/hub/internal/httpwire"
	svc "arkade/hub/internal/service/registry"
	"arkade/hub/internal/store"

	"github.com/gogf/gf/v2/net/ghttp"
)

type Controller struct {
	service *svc.Service
	access  controller.Access
}

func New(service *svc.Service, access controller.Access) *Controller {
	return &Controller{service: service, access: access}
}

func (c *Controller) admin(ctx context.Context) error {
	_, err := c.access.Admin(ctx)
	if r := ghttp.RequestFromCtx(ctx); r != nil {
		r.Response.Header().Set("Cache-Control", "no-store")
	}
	return err
}

func mapServiceError(err error) error {
	if err == nil {
		return nil
	}
	var se *svc.Error
	if errors.As(err, &se) {
		return controller.Failure(se.Code, se.Message)
	}
	switch {
	case errors.Is(err, store.ErrNotFound):
		return controller.Failure("not_found", "镜像仓库不存在")
	case errors.Is(err, store.ErrConflict):
		return controller.Failure("conflict", "镜像仓库已被其他人修改，请刷新后重试")
	case errors.Is(err, store.ErrDuplicate):
		return controller.Failure("conflict", "已存在同名的镜像仓库配置")
	default:
		return controller.ErrInternal
	}
}

func (c *Controller) List(ctx context.Context, _ *api.ListReq) (*api.ListRes, error) {
	if err := c.admin(ctx); err != nil {
		return nil, err
	}
	items, err := c.service.List(ctx)
	if err != nil {
		return nil, controller.ErrInternal
	}
	return &api.ListRes{Registries: items}, nil
}

func (c *Controller) Create(ctx context.Context, _ *api.CreateReq) (*api.SaveRes, error) {
	if err := c.admin(ctx); err != nil {
		return nil, err
	}
	var body api.SaveBody
	if httpwire.DecodeJSON(httpwire.RestoreRawBody(ctx), &body) != nil {
		return nil, controller.Failure("bad_request", "请求体格式无效")
	}
	item, err := c.service.Save(ctx, "", toInput(body), 0)
	if err != nil {
		return nil, mapServiceError(err)
	}
	return &api.SaveRes{Registry: item}, nil
}

func (c *Controller) Update(ctx context.Context, req *api.UpdateReq) (*api.SaveRes, error) {
	if err := c.admin(ctx); err != nil {
		return nil, err
	}
	var body api.SaveBody
	if httpwire.DecodeJSON(httpwire.RestoreRawBody(ctx), &body) != nil {
		return nil, controller.Failure("bad_request", "请求体格式无效")
	}
	item, err := c.service.Save(ctx, req.RegistryID, toInput(body), body.Version)
	if err != nil {
		return nil, mapServiceError(err)
	}
	return &api.SaveRes{Registry: item}, nil
}

func (c *Controller) Delete(ctx context.Context, req *api.DeleteReq) (*api.DeleteRes, error) {
	if err := c.admin(ctx); err != nil {
		return nil, err
	}
	if err := c.service.Delete(ctx, req.RegistryID); err != nil {
		return nil, mapServiceError(err)
	}
	return &api.DeleteRes{Deleted: true}, nil
}

func toInput(b api.SaveBody) svc.Input {
	return svc.Input{
		Name:          b.Name,
		Kind:          b.Kind,
		ServerAddress: b.ServerAddress,
		Username:      b.Username,
		Password:      b.Password,
		ClearPassword: b.ClearPassword,
		RewritePrefix: b.RewritePrefix,
		RewriteTarget: b.RewriteTarget,
		Enabled:       b.Enabled,
	}
}
