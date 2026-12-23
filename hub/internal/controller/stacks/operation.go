package stacks

import (
	api "arkade/hub/api/stacks/v1"
	"arkade/hub/internal/controller"
	comp "arkade/hub/internal/service/compose"
	"arkade/hub/internal/store"
	"arkade/hub/internal/user"
	"arkade/protocol/envelope"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"sort"
	"time"
)

func operationPermission(action string, save bool) user.Permission {
	if action == "remove" || save {
		return user.PermManage
	}
	return user.PermOperate
}
func validOperation(s string) bool {
	switch s {
	case "up", "down", "stop", "restart", "pull", "rebuild", "remove", "backup", "deploy":
		return true
	}
	return false
}
func fingerprint(p api.OperationInput) string {
	p.RequestID = ""
	p.Services = append([]string(nil), p.Services...)
	sort.Strings(p.Services)
	if p.Profiles != nil {
		cp := append([]string(nil), (*p.Profiles)...)
		sort.Strings(cp)
		p.Profiles = &cp
	}
	raw, _ := json.Marshal(p)
	sum := sha256.Sum256(raw)
	return hex.EncodeToString(sum[:])
}
func (c *Controller) StartOperation(ctx context.Context, r *api.StartOperationReq) (*api.OperationRes, error) {
	if e := c.check(ctx, r.AgentID, r.Name, user.PermOperate); e != nil {
		return nil, e
	}
	var p api.OperationInput
	if e := decode(ctx, &p); e != nil {
		return nil, e
	}
	if !comp.ValidTaskKey(p.RequestID) || !validOperation(p.Action) {
		return nil, controller.PublicFailure("bad_request", "操作或请求标识不合法")
	}
	save := p.Content != nil || p.EnvContent != nil || p.Create
	if e := c.access.Require(ctx, r.AgentID, operationPermission(p.Action, save)); e != nil {
		return nil, e
	}
	if p.RemoveVolumes && p.Action != "remove" && p.Action != "down" || p.IncludeVolumes && p.Action != "backup" || len(p.Services) > 0 && p.Action != "stop" && p.Action != "restart" {
		return nil, controller.PublicFailure("bad_request", "操作参数与所选动作不匹配")
	}
	var runProfiles []string
	if p.Profiles != nil {
		if p.Action == "backup" {
			return nil, controller.PublicFailure("bad_request", "备份操作不支持指定 profiles")
		}
		var perr error
		runProfiles, perr = comp.NormalizeProfiles(*p.Profiles)
		if perr != nil {
			return nil, controller.PublicFailure("bad_request", perr.Error())
		}
	}
	if save && p.Action != "up" {
		return nil, controller.PublicFailure("bad_request", "只有部署操作可以保存配置")
	}
	if p.Create && p.Content == nil {
		return nil, controller.PublicFailure("bad_request", "新建编排必须提供配置")
	}
	if save && !p.Create && p.Version <= 0 {
		return nil, controller.PublicFailure("bad_request", "保存并部署必须提供读取时的 version")
	}
	if p.Content != nil {
		if e := comp.ValidateContent(*p.Content); e != nil {
			return nil, controller.PublicFailure("bad_request", e.Error())
		}
	}
	if p.EnvContent != nil {
		if e := comp.ValidateEnv(*p.EnvContent); e != nil {
			return nil, controller.PublicFailure("bad_request", e.Error())
		}
	}
	if prior, e := c.d.DB.FindOperationByRequest(ctx, r.AgentID, p.RequestID); e == nil {
		if prior.Name != r.Name || prior.Action != p.Action || prior.Fingerprint != fingerprint(p) {
			return nil, controller.PublicFailure("conflict", "请求标识已用于不同的编排操作")
		}
		if prior.TaskID != "" {
			task, ce := c.d.Ops.ComposeOperationGet(ctx, r.AgentID, envelope.ComposeOperationGetPayload{TaskID: prior.TaskID})
			if ce != nil {
				return nil, controller.ConnectionError(ce)
			}
			if task.Name != r.Name || task.Action != p.Action || task.TaskID != prior.TaskID {
				return nil, controller.Failure("not_found", "编排任务不存在")
			}
			c.watchers.watch(c.d, prior)
			return c.operationResponse(ctx, prior, task, 202)
		}
	} else if !errors.Is(e, store.ErrNotFound) {
		return nil, c.storeError(e, "读取编排任务失败")
	}
	env, content := "", ""
	if p.Content != nil {
		content = *p.Content
	}
	if p.EnvContent != nil {
		env = *p.EnvContent
	}
	version := p.Version
	if !p.Create {
		old, e := c.d.DB.GetComposeStack(ctx, r.AgentID, r.Name)
		if e != nil {
			return nil, c.storeError(e, "编排不存在")
		}
		if !save {
			version = old.Version
		}
		if p.Content == nil {
			content = old.Content
		}
		if p.EnvContent == nil {
			env = old.EnvContent
		}
	}
	saveEnv := p.EnvContent
	if save && p.Profiles != nil {
		updatedEnv, perr := comp.ApplyProfilesToEnv(env, runProfiles)
		if perr != nil {
			return nil, controller.PublicFailure("bad_request", perr.Error())
		}
		env = updatedEnv
		saveEnv = &env
	}
	hash := ""
	if save {
		hash = comp.ProjectHash(content, env)
	}
	op, rec, _, e := c.d.DB.PrepareComposeOperation(ctx, store.ComposeOperationRequest{AgentID: r.AgentID, RequestID: p.RequestID, Name: r.Name, Action: p.Action, Fingerprint: fingerprint(p), SaveContent: p.Content, SaveEnv: saveEnv, ExpectedVersion: version, ExpectedHash: p.ExpectedConfigHash, Create: p.Create, StackID: randomID(), ConfigHash: hash})
	if e != nil {
		if errors.Is(e, store.ErrConflict) && !p.Create {
			return nil, c.versionConflictError(ctx, r.AgentID, r.Name, version)
		}
		return nil, c.storeError(e, "准备编排操作失败")
	}
	var task envelope.ComposeOperationResult
	if op.TaskID != "" {
		result, ce := c.d.Ops.ComposeOperationGet(ctx, r.AgentID, envelope.ComposeOperationGetPayload{TaskID: op.TaskID})
		if ce != nil {
			return nil, controller.ConnectionError(ce)
		}
		task = result
	} else {
		payload := envelope.ComposeOperationStartPayload{Name: r.Name, RequestID: p.RequestID, Action: p.Action, Services: p.Services, RemoveVolumes: p.RemoveVolumes, IncludeVolumes: p.IncludeVolumes}
		if !save && len(runProfiles) > 0 {
			payload.Profiles = runProfiles
		}
		if p.Action == "up" {
			payload.Config = rec.Content
			payload.Env = rec.EnvContent
			payload.ExpectHash = rec.ConfigHash
		}
		if c.d.ResolveRegistries != nil && (p.Action == "up" || p.Action == "pull" || p.Action == "rebuild" || p.Action == "deploy") {
			auths, rerr := c.d.ResolveRegistries(ctx, r.AgentID, r.Name, rec.Content, rec.EnvContent)
			if rerr != nil {
				return nil, controller.Failure("internal", "解析镜像仓库授权凭据失败")
			}
			payload.RegistryAuths = auths
		}
		// 编排会重建多个容器，短暂抑制该服务器容器告警，不抑制服务器失联。
		//
		// deploy 也必须在名单里：它在确实有新镜像时会重建容器，
		// 漏掉它就会出现"用户点了一次更新，随即收到一堆容器重启告警"——
		// 那是预期内的重建，不是故障。
		if c.d.SuppressMonitor != nil && (p.Action == "up" || p.Action == "down" || p.Action == "stop" || p.Action == "restart" || p.Action == "rebuild" || p.Action == "remove" || p.Action == "deploy") {
			c.d.SuppressMonitor(r.AgentID, "*", 5*time.Minute)
		}
		result, ce := c.d.Ops.ComposeOperationStart(ctx, r.AgentID, payload)
		if ce != nil {
			if save {
				return nil, controller.Failure("config_saved_deploy_unconfirmed", "配置已保存，尚未确认执行；请使用同一请求重试确认任务").WithErr(ce)
			}
			return nil, controller.ConnectionError(ce)
		}
		task = result
		if task.Name != r.Name || task.Action != p.Action || task.TaskID == "" {
			return nil, controller.Failure("internal", "服务器返回了不匹配的编排任务")
		}
		if e := c.d.DB.AttachOperationTask(ctx, r.AgentID, p.RequestID, task.TaskID); e != nil {
			return nil, c.storeError(e, "任务已受理但记录失败，请用同一请求重试")
		}
	}
	op.TaskID = task.TaskID
	c.watchers.watch(c.d, op)
	return c.operationResponse(ctx, op, task, 202)
}
func (c *Controller) GetOperation(ctx context.Context, r *api.GetOperationReq) (*api.OperationRes, error) {
	if e := c.check(ctx, r.AgentID, r.Name, user.PermOperate); e != nil {
		return nil, e
	}
	if !comp.ValidTaskKey(r.TaskID) {
		return nil, controller.Failure("bad_request", "任务标识不合法")
	}
	after, e := cursor(r.After)
	if e != nil {
		return nil, e
	}
	op, e := c.d.DB.FindOperationByTask(ctx, r.AgentID, r.Name, r.TaskID)
	if e != nil {
		if errors.Is(e, store.ErrNotFound) {
			if result, handled, err := c.migrateFallback(ctx, r.AgentID, r.Name, r.TaskID, after); handled {
				return result, err
			}
		}
		return nil, c.storeError(e, "编排任务不存在")
	}
	if e := c.access.Require(ctx, r.AgentID, operationPermission(op.Action, false)); e != nil {
		return nil, e
	}
	task, ce := c.d.Ops.ComposeOperationGet(ctx, r.AgentID, envelope.ComposeOperationGetPayload{TaskID: r.TaskID, After: after})
	if ce != nil {
		// Agent 内存中的任务已过 TTL 或进程重启导致 not_found 时：
		// 若 Hub 数据库已记录终态，直接回退返回持久化的终态结论，避免把“已完成/已失败”误报为 404；
		// 若尚未进入终态，则说明服务可能在执行期间重启，给出更明确的排查提示。
		if ce.Code == envelope.CodeNotFound {
			if op.Finalized {
				fallbackTask, syncWarning := finalizedOperationFallback(op, after)
				secret(ctx)
				controller.Status(ctx, 200)
				return &api.OperationRes{Task: &api.OperationTask{
					ComposeOperationResult: fallbackTask,
					StackVersion:           op.StackVersion,
					RecordRemoved:          op.RecordRemoved,
					SyncWarning:            syncWarning,
				}}, nil
			}
			return nil, controller.Failure("not_found", "任务记录已不存在（执行期间服务可能已重启，实时进度已中断；请先检查容器状态后再决定是否重新执行）")
		}
		return nil, controller.ConnectionError(ce)
	}
	if task.Name != r.Name || task.TaskID != r.TaskID || task.Action != op.Action {
		return nil, controller.Failure("not_found", "编排任务不存在")
	}
	return c.operationResponse(ctx, op, task, 200)
}

// finalizedOperationFallback 在 Agent 内存任务过期清理后，依据 Hub 已持久化的终态记录构造兜底响应。
func finalizedOperationFallback(op store.ComposeOperation, after int64) (envelope.ComposeOperationResult, string) {
	task := envelope.ComposeOperationResult{
		TaskID:     op.TaskID,
		Name:       op.Name,
		Action:     op.Action,
		NextCursor: after,
		Truncated:  true,
		Output:     []envelope.ComposeOperationEvent{},
	}
	syncWarning := ""
	switch op.FinalError {
	case "":
		code := 0
		task.Status = "succeeded"
		task.ExitCode = &code
		task.NextCursor = after + 1
		task.Output = []envelope.ComposeOperationEvent{{
			Seq:    after + 1,
			Stream: "stage",
			Text:   "任务已在服务器上执行完成，实时输出明细已过保留期，请以当前容器状态为准。",
		}}
	case "compose operation failed":
		code := -1
		task.Status = "failed"
		task.ExitCode = &code
		task.Error = "任务已在服务器上执行失败，实时日志已超过保留期或服务已重启"
	default:
		if op.Action == "remove" {
			code := -1
			task.Status = "failed"
			task.ExitCode = &code
			task.Error = "服务器执行已结束，但编排在这期间被改过，Hub 没有删除记录；请刷新确认后再重试"
		} else {
			code := 0
			task.Status = "succeeded"
			task.ExitCode = &code
			syncWarning = "本次执行已完成，但编排配置在这期间又被保存或删除过，因此没有把它标记为「已同步」。请确认当前配置是否需要再部署一次。"
		}
	}
	return task, syncWarning
}
func (c *Controller) operationResponse(ctx context.Context, op store.ComposeOperation, task envelope.ComposeOperationResult, status int) (*api.OperationRes, error) {
	syncWarning := ""
	if task.Status == "succeeded" || task.Status == "failed" {
		done, e := c.d.DB.FinalizeComposeOperation(ctx, op, task.Status == "succeeded")
		if e != nil {
			return nil, c.storeError(e, "执行结束但Hub状态尚未确认，请重试读取")
		}
		op = done
		// Agent 真的执行完了，状态就必须如实保留 succeeded。
		//
		// 以前这里把"Hub 没能记下这次同步"一律改写成 failed + 退出码 -1，
		// 日志里明明容器都 Started 了，界面却报"执行失败"，
		// 用户自然会以为保存没生效、配置被回滚了。真正发生的事是：
		// 执行成功，但配置在这期间又被改过，所以不能把新记录标记为已同步。
		//
		// 删除是例外：记录没删掉就是真的没完成，必须如实报失败。
		if done.FinalError != "" && task.Status == "succeeded" {
			if op.Action == "remove" {
				code := -1
				task.Status = "failed"
				task.Error = "服务器执行已结束，但编排在这期间被改过，Hub 没有删除记录；请刷新确认后再重试"
				task.ExitCode = &code
			} else {
				syncWarning = "本次执行已完成，但编排配置在这期间又被保存或删除过，因此没有把它标记为「已同步」。请确认当前配置是否需要再部署一次。"
			}
		}
	}
	secret(ctx)
	controller.Status(ctx, status)
	return &api.OperationRes{Task: &api.OperationTask{ComposeOperationResult: task, StackVersion: op.StackVersion, RecordRemoved: op.RecordRemoved, SyncWarning: syncWarning}}, nil
}
