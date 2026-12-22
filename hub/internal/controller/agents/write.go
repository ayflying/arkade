package agents

import (
	api "arkade/hub/api/agents/v1"
	"arkade/hub/internal/controller"
	service "arkade/hub/internal/service/agents"
	"arkade/hub/internal/store"
	"arkade/protocol/envelope"
	"context"
	"encoding/json"
	"errors"
	"strings"
	"time"
)

func (c *Controller) Patch(ctx context.Context, req *api.PatchReq) (*api.PatchRes, error) {
	if err := c.requireAdmin(ctx); err != nil {
		return nil, err
	}
	var err error
	req, err = patchBody(ctx, req)
	if err != nil {
		return nil, err
	}
	fields := store.AgentAdminFields{}
	if req.DirectAddress != nil {
		v, err := service.NormalizeDirectAddress(*req.DirectAddress)
		if err != nil {
			return nil, badRequest(err.Error())
		}
		fields.DirectAddress = &v
	}
	if req.DisplayName != nil {
		v := strings.TrimSpace(*req.DisplayName)
		if v == "" {
			return nil, badRequest("服务器名称不能为空")
		}
		if len([]rune(v)) > 64 {
			return nil, badRequest("显示名不能超过 64 个字符")
		}
		fields.DisplayName = &v
	}
	if req.Note != nil {
		v := strings.TrimSpace(*req.Note)
		if len([]rune(v)) > 500 {
			return nil, badRequest("备注不能超过 500 个字符")
		}
		fields.Note = &v
	}
	if req.Labels != nil {
		if msg := service.ValidateLabels(*req.Labels); msg != "" {
			return nil, badRequest(msg)
		}
		fields.Labels = req.Labels
	}
	rec, err := c.d.DB.UpdateAgentAdmin(ctx, req.AgentID, fields, time.Now().Unix())
	if err != nil {
		if errors.Is(err, store.ErrAgentNameTaken) {
			return nil, &controller.Error{Status: 409, Code: "conflict", Message: "已存在同名的服务器，请换一个名称"}
		}
		return nil, c.storeError(err, "服务器不存在")
	}
	return &api.PatchRes{Agent: c.mutationView(rec)}, nil
}

const (
	DeleteAgentCloseReason = "该服务器记录已被管理员移除，连接已断开；如需继续纳管请重新接入"
	selfUninstallCallWait  = 8 * time.Second
)

func (c *Controller) Delete(ctx context.Context, req *api.DeleteReq) (*api.DeleteRes, error) {
	if err := c.requireAdmin(ctx); err != nil {
		return nil, err
	}
	if err := c.rejectReservedLocal(req.AgentID); err != nil {
		return nil, err
	}
	if _, err := c.d.DB.GetAgent(ctx, req.AgentID); err != nil {
		return nil, c.storeError(err, "服务器不存在")
	}
	before, err := c.d.DB.CountComposeStacks(ctx, req.AgentID)
	if err != nil {
		return nil, c.storeError(err, "统计编排数量失败")
	}

	// 服务器在线时，先通知 Agent 自动卸载自身容器或 K8s 工作负载（仅清理 Agent 自身，
	// 绝不触碰任何业务容器、镜像或数据卷）。卸载失败不阻断删库流程。
	wasOnline := c.d.Registry.IsOnline(req.AgentID)
	var uninstalled bool
	var uninstallMsg string
	if wasOnline {
		uninstalled, uninstallMsg = c.tryUninstallAgent(ctx, req.AgentID)
	}

	err = c.revoke(ctx, func() error {
		if err := c.rejectReservedLocal(req.AgentID); err != nil {
			return err
		}
		if err := c.d.DB.DeleteAgent(ctx, req.AgentID); err != nil {
			return err
		}
		if err := c.d.DB.DeleteAgentToken(ctx, req.AgentID); err != nil {
			c.d.Log.Error("删除服务器后清理接入凭据失败，该凭据可能仍然可用", "agent_id", req.AgentID, "err", err)
		}
		// 资源历史、告警事件与投递记录跟着服务器一起消失：服务器都没了，
		// 这些行既没有入口能查到，也没人再会去看。
		// 失败不阻断删除，残留会在各自保留期到期后被后台清理。
		if err := c.d.DB.PurgeMonitorAgentData(ctx, req.AgentID); err != nil {
			c.d.Log.Error("删除服务器后清理监控数据失败，将在保留期到期后自动清理", "agent_id", req.AgentID, "err", err)
		}
		c.d.Registry.CloseFatal(req.AgentID, DeleteAgentCloseReason)
		return nil
	})
	if err != nil {
		return nil, c.revocationError(err, "服务器不存在")
	}

	msg := buildDeleteMessage(wasOnline, uninstalled, uninstallMsg)
	return &api.DeleteRes{
		Deleted:          true,
		AgentID:          req.AgentID,
		OrphanStacks:     before,
		Uninstalled:      uninstalled,
		UninstallMessage: uninstallMsg,
		Message:          msg,
	}, nil
}

func (c *Controller) tryUninstallAgent(ctx context.Context, agentID string) (bool, string) {
	callCtx, cancel := context.WithTimeout(ctx, selfUninstallCallWait)
	defer cancel()
	raw, cerr := c.d.Registry.Call(callCtx, agentID, envelope.MethodSelfUninstall, envelope.SelfUninstallPayload{
		Reason: DeleteAgentCloseReason,
	})
	if cerr != nil {
		c.d.Log.Warn("删除服务器前自动卸载 Agent 未完成，将继续移除 Hub 记录", "agent_id", agentID, "code", cerr.Code, "err", cerr.Message)
		return false, cerr.Message
	}
	var res envelope.SelfUninstallResult
	if err := json.Unmarshal(raw, &res); err != nil {
		c.d.Log.Warn("解析 Agent 自动卸载回执失败，将继续移除 Hub 记录", "agent_id", agentID, "err", err)
		return false, "解析 Agent 卸载回执失败"
	}
	if !res.Accepted {
		msg := strings.TrimSpace(res.Message)
		if msg == "" {
			msg = "Agent 未接受自动卸载请求"
		}
		return false, msg
	}
	msg := strings.TrimSpace(res.Message)
	if msg == "" {
		msg = "已触发自动卸载 Agent"
	}
	return true, msg
}

func buildDeleteMessage(wasOnline, uninstalled bool, uninstallMsg string) string {
	const preservedSuffix = "；机器上的业务容器未受影响，原有的编排配置仍保留在服务端，重新接入该服务器后可继续使用"
	switch {
	case wasOnline && uninstalled:
		return "服务器记录已删除，并已自动卸载该服务器上的 Arkade Agent" + preservedSuffix
	case wasOnline:
		detail := strings.TrimSpace(uninstallMsg)
		if detail == "" {
			detail = "Agent 暂不支持自动卸载"
		}
		return "服务器记录已删除，但未能自动卸载 Agent（" + detail + "），请按需手动清理" + preservedSuffix
	default:
		return "服务器记录已删除（当前离线，未自动卸载 Agent；旧 Agent 再次启动连接将因凭据失效直接报异常并停止重试）" + preservedSuffix
	}
}
func (c *Controller) Disable(ctx context.Context, req *api.DisableReq) (*api.DisableRes, error) {
	view, err := c.setDisabled(ctx, req.AgentID, true)
	if err != nil {
		return nil, err
	}
	return &api.DisableRes{Agent: view}, nil
}
func (c *Controller) Enable(ctx context.Context, req *api.EnableReq) (*api.EnableRes, error) {
	view, err := c.setDisabled(ctx, req.AgentID, false)
	if err != nil {
		return nil, err
	}
	return &api.EnableRes{Agent: view}, nil
}
func (c *Controller) setDisabled(ctx context.Context, id string, disabled bool) (api.AgentView, error) {
	if err := c.requireAdmin(ctx); err != nil {
		return api.AgentView{}, err
	}
	if err := c.rejectReservedLocal(id); err != nil {
		return api.AgentView{}, err
	}
	err := c.revoke(ctx, func() error {
		if err := c.rejectReservedLocal(id); err != nil {
			return err
		}
		if err := c.d.DB.SetAgentDisabled(ctx, id, disabled, time.Now().Unix()); err != nil {
			return err
		}
		if disabled {
			c.d.Registry.Close(id, "该服务器已被管理员禁用，连接已断开")
		}
		return nil
	})
	if err != nil {
		return api.AgentView{}, c.revocationError(err, "服务器不存在")
	}
	rec, err := c.d.DB.GetAgent(ctx, id)
	if err != nil {
		return api.AgentView{}, c.storeError(err, "服务器不存在")
	}
	return c.mutationView(rec), nil
}
