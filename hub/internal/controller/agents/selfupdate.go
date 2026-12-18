package agents

// selfupdate.go：更新某台服务器上的 Arkade 组件镜像。
//
// ============================ 这个接口只受理，不等待 ============================
//
// 更新会把目标容器重建掉，因此同步等不到结果——尤其当目标是「本机」时，
// 重建的正是 Hub 自己，当前这个 HTTP 请求的应答根本发不出去。
//
// 所以这里只做三件事：校验权限、确认在线、把请求派发下去。
// 成败由前端"它是否带着新版本重新上线"来判断，而不是由这个接口返回。

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net/http"
	"time"

	api "arkade/hub/api/agents/v1"
	"arkade/hub/internal/controller"
	"arkade/hub/internal/httpwire"
	"arkade/protocol/envelope"
)

// SelfUpdate 让某台服务器更新自己所在容器的镜像。
//
// 只允许管理员：这个操作会重启目标机器上的 Arkade 组件，
// 普通查看者不应能触发。
func (c *Controller) SelfUpdate(ctx context.Context, req *api.SelfUpdateReq) (*api.SelfUpdateRes, error) {
	if err := c.requireAdmin(ctx); err != nil {
		return nil, err
	}
	rec, err := c.d.DB.GetAgent(ctx, req.AgentID)
	if err != nil {
		return nil, c.storeError(err, "服务器不存在")
	}
	if rec.Disabled {
		return nil, badRequest("该服务器已被禁用，请先启用后再更新")
	}
	// 离线服务器直接拒绝：请求会落到 Registry.Call 的 agent_offline。
	// 在这里先判一次是为了给出更准确的话术（"恢复在线后再试"），
	// 而不是让用户看到底层错误码。
	if !c.d.Registry.IsOnline(req.AgentID) {
		return nil, &controller.Error{
			Status:  http.StatusConflict,
			Code:    "agent_offline",
			Message: "服务器当前离线，无法执行更新。恢复在线后可以再试",
		}
	}

	force := req.Force
	if rawReq := httpwire.RestoreRawBody(ctx); rawReq != nil && rawReq.Body != nil {
		var body struct {
			Force bool `json:"force"`
		}
		if derr := httpwire.DecodeJSON(rawReq, &body); derr != nil {
			// 允许无请求体（EOF）的普通自更新 POST；仅在传了非法 JSON 时报 400。
			if !errors.Is(derr, io.EOF) {
				return nil, badRequest("请求格式错误: " + derr.Error())
			}
		} else {
			force = body.Force
		}
	}

	requestID := newSelfUpdateRequestID()
	payload := envelope.SelfUpdatePayload{RequestID: requestID, Force: force}
	if c.d.Registry.IsLocal(req.AgentID) && rec.Runtime != string(envelope.RuntimeKubernetes) {
		// 先让本机执行器确认自身项目；不能相信浏览器提供的项目名，
		// 也不把 Hub 保存的 .env 发给任何远程 Agent。
		probe, cerr := c.d.Registry.SelfUpdate(ctx, req.AgentID, envelope.SelfUpdatePayload{Probe: true})
		if cerr != nil {
			return nil, controller.ConnectionError(cerr)
		}
		if len(probe.Blockers) > 0 || probe.Project == "" {
			return &api.SelfUpdateRes{Blockers: probe.Blockers, Message: "无法确认本机所属的 Docker Compose 编排"}, nil
		}
		managed, err := c.selfUpdateManagedConfig(ctx, req.AgentID, probe.Project)
		if err != nil {
			return nil, err
		}
		payload.Managed = managed
	}
	out, cerr := c.d.Registry.SelfUpdate(ctx, req.AgentID, payload)
	if cerr != nil && rec.Runtime == string(envelope.RuntimeKubernetes) && cerr.Code == envelope.CodeUnsupported {
		// 旧版 K8s/K3s Agent（0.27.x / 0.28.0）尚未注册 self.update，回退用已有 k8s.workload.restart 触发滚动升级。
		out, cerr = c.selfUpdateLegacyK8sAgent(ctx, req.AgentID)
	}
	if cerr != nil {
		return nil, controller.ConnectionError(cerr)
	}
	if out.Accepted && rec.Runtime == string(envelope.RuntimeKubernetes) {
		c.recordK8sSelfUpdate(req.AgentID, requestID, out.Project, out.Service)
	}

	res := &api.SelfUpdateRes{
		Accepted:               out.Accepted,
		Blockers:               out.Blockers,
		RequestID:              requestID,
		CurrentImage:           out.CurrentImage,
		HelperContainerName:    out.HelperContainerName,
		ActiveHelperName:       out.ActiveHelperName,
		ActiveHelperState:      out.ActiveHelperState,
		ActiveHelperAgeSeconds: out.ActiveHelperAgeSeconds,
		CanForceRetry:          out.CanForceRetry,
		Message:                out.Message,
	}
	if len(out.Blockers) > 0 {
		// 有阻塞原因时不要给出"已提交"的假象。
		res.Accepted = false
		if out.CanForceRetry {
			res.Message = out.Blockers[0]
		} else {
			res.Message = "当前部署方式不支持自更新"
		}
	}
	if v, verr := c.viewByID(ctx, req.AgentID); verr == nil {
		res.Agent = v
	}
	return res, nil
}

// newSelfUpdateRequestID 生成一次更新的幂等键。
//
// 用随机值而不是自增/时间戳：它同时会出现在目标机器上的一次性容器名里，
// 用时间戳会在同一秒内连点时撞名，导致"第二次更新创建容器失败"。
func newSelfUpdateRequestID() string {
	var b [16]byte
	if _, err := rand.Read(b[:]); err != nil {
		// 熵源不可用时退化为纳秒时间戳：这里不需要密码学强度，
		// 只需要"两次点击不撞名"。
		return fmt.Sprintf("t%d", time.Now().UnixNano())
	}
	return hex.EncodeToString(b[:])
}
