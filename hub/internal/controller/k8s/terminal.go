package k8s

import (
	"context"
	"strings"
	"time"

	api "arkade/hub/api/k8s/v1"
	"arkade/hub/internal/audit"
	"arkade/hub/internal/controller"
	"arkade/hub/internal/user"
	"arkade/protocol/envelope"
	"github.com/gogf/gf/v2/net/ghttp"
)

// PodTerminal 打开 Kubernetes Pod 容器交互式 PTY 终端 WebSocket 会话。
// 复用 controller.BrowserTerminalUpgrader 与 TerminalBroker 独立反向隧道，不占用控制通道。
func (c *Controller) PodTerminal(ctx context.Context, req *api.PodTerminalReq) (*api.PodTerminalRes, error) {
	if err := c.access.Require(ctx, req.AgentID, user.PermManage); err != nil {
		return nil, err
	}
	ns, name, verr := requireNSAndName(req.Namespace, req.Name)
	if verr != nil {
		return nil, verr
	}
	cmd, err := controller.ParseTerminalShell(req.Shell)
	if err != nil {
		return nil, err
	}
	cols := controller.ParseTerminalDim(req.Cols, 80, 10, 500)
	rows := controller.ParseTerminalDim(req.Rows, 24, 4, 200)
	container := strings.TrimSpace(req.Container)

	gr := ghttp.RequestFromCtx(ctx)
	if gr == nil {
		return nil, controller.ErrInternal
	}
	if !controller.CheckTerminalSameOrigin(gr.Request) {
		return nil, controller.Failure("forbidden", "拒绝跨站 WebSocket 终端请求")
	}
	if c.deps.TerminalBroker == nil {
		return nil, controller.Failure("internal_error", "终端隧道撮合器未启用")
	}

	c.recordPodTerminalAudit(ctx, req.AgentID, ns+"/"+name, container, cmd[0])

	ticket, err := c.deps.TerminalBroker.Reserve(req.AgentID)
	if err != nil {
		return nil, controller.Failure("internal_error", "创建终端会话票据失败")
	}

	openCtx, openCancel := context.WithTimeout(ctx, 15*time.Second)
	_, cerr := c.deps.Ops.K8sOpenPodTerminal(openCtx, req.AgentID, envelope.K8sPodTerminalOpenPayload{
		Namespace: ns,
		Name:      name,
		Container: container,
		SessionID: ticket.SessionID,
		Token:     ticket.Token,
		Command:   cmd,
		Cols:      cols,
		Rows:      rows,
	})
	openCancel()
	if cerr != nil {
		c.deps.TerminalBroker.Cancel(ticket.SessionID)
		return nil, controller.ConnectionError(cerr)
	}

	browserWS, uerr := controller.BrowserTerminalUpgrader.Upgrade(gr.Response.Writer, gr.Request, nil)
	if uerr != nil {
		c.deps.TerminalBroker.Cancel(ticket.SessionID)
		gr.ExitAll()
		return nil, controller.ErrResponseCommitted
	}
	defer func() { _ = browserWS.Close() }()

	waitCtx, waitCancel := context.WithTimeout(gr.Context(), 15*time.Second)
	agentWS, werr := c.deps.TerminalBroker.Wait(waitCtx, ticket)
	waitCancel()
	if werr != nil {
		controller.WriteTerminalControlFrame(browserWS, envelope.TerminalControlFrame{
			Type:    "error",
			Message: "Agent 终端通道连接超时，请检查集群网络连通性后重试",
		})
		gr.ExitAll()
		return nil, controller.ErrResponseCommitted
	}
	defer func() { _ = agentWS.Close() }()

	sessCtx, sessCancel := context.WithTimeout(gr.Context(), controller.TerminalMaxSessionDuration)
	defer sessCancel()
	controller.BridgeBrowserToAgentWS(sessCtx, browserWS, agentWS)
	gr.ExitAll()
	return nil, controller.ErrResponseCommitted
}

func (c *Controller) recordPodTerminalAudit(ctx context.Context, agentID, target, container, shell string) {
	if c.deps.DB == nil {
		return
	}
	uid, uname := c.currentUserID(ctx)
	agentName := ""
	if rec, err := c.deps.DB.GetAgent(ctx, agentID); err == nil {
		agentName = rec.EffectiveName()
	}
	detail := "shell=" + shell
	if container != "" {
		detail = "container=" + container + " " + detail
	}
	_ = c.deps.DB.WriteAudit(audit.Record{
		UserID:    uid,
		Username:  uname,
		AgentID:   agentID,
		AgentName: agentName,
		Action:    audit.ActionK8sPodTerminal,
		Target:    target,
		Detail:    detail,
		Result:    audit.ResultSuccess,
		CreatedAt: time.Now().UTC(),
	})
}
