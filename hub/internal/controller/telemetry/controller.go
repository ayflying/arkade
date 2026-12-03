package telemetry

import (
	"context"
	"errors"

	"github.com/gogf/gf/v2/net/ghttp"

	api "arkade/hub/api/telemetry/v1"
	"arkade/hub/internal/controller"
	"arkade/hub/internal/httpwire"
	"arkade/hub/internal/store"
	svc "arkade/hub/internal/telemetry"
)

// Controller 提供管理员读写 OpenTelemetry（OTLP/HTTP）上报配置的接口。
type Controller struct {
	service *svc.Service
	access  controller.Access
}

// New 构造可观测性配置控制器。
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

func mapped(err error) error {
	if err == nil {
		return nil
	}
	if errors.Is(err, store.ErrConflict) {
		return controller.Failure("conflict", "可观测性配置已被他人修改，请刷新后重试")
	}
	return controller.Failure("bad_request", err.Error())
}

// Config 读取当前可观测性上报配置（不含明文鉴权头）。
func (c *Controller) Config(ctx context.Context, _ *api.ConfigReq) (*api.ConfigRes, error) {
	if err := c.admin(ctx); err != nil {
		return nil, err
	}
	view, err := c.service.Get(ctx)
	if err != nil {
		return nil, controller.ErrInternal
	}
	return &view, nil
}

// Update 保存并立即热生效可观测性上报配置。
func (c *Controller) Update(ctx context.Context, _ *api.UpdateReq) (*api.UpdateRes, error) {
	if err := c.admin(ctx); err != nil {
		return nil, err
	}
	var input svc.UpdateInput
	if httpwire.DecodeJSON(httpwire.RestoreRawBody(ctx), &input) != nil {
		return nil, controller.Failure("bad_request", "可观测性配置请求格式无效")
	}
	view, err := c.service.Update(ctx, input)
	if err != nil {
		return nil, mapped(err)
	}
	return &view, nil
}
