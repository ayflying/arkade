package agents

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	api "arkade/hub/api/agents/v1"
	"arkade/hub/internal/agentlink"
	"arkade/hub/internal/store"
	"arkade/hub/internal/user"
	"arkade/protocol/envelope"
)

type updateExecutorFunc func(context.Context, string, []byte) ([]byte, *envelope.Error)

func (f updateExecutorFunc) Call(ctx context.Context, method string, b []byte) ([]byte, *envelope.Error) {
	return f(ctx, method, b)
}

func TestSelfUpdateUsesSyncedLocalProject(t *testing.T) {
	const id, name = store.LocalAgentID, "arkade"
	for _, tc := range []struct {
		name, hash         string
		managed, wantError bool
	}{
		{"adopted", "synced", true, false},
		{"drift", "different", true, true},
		{"external", "", false, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			c, db, _ := setup(t)
			ctx := t.Context()
			if err := db.EnsureEmbeddedLocalAgent(ctx); err != nil {
				t.Fatal(err)
			}
			if tc.managed {
				now := time.Now()
				err := db.CreateComposeStack(ctx, store.ComposeStack{ID: "stack", AgentID: id, Name: name, Content: "services: {}", EnvContent: "TEST=fixture", ConfigHash: "synced", Version: 1, UpdatedAt: now, CreatedAt: now, SyncedAt: now})
				if err != nil {
					t.Fatal(err)
				}
			}
			var submitted envelope.SelfUpdatePayload
			err := c.d.Registry.RegisterLocal(id, updateExecutorFunc(func(_ context.Context, method string, b []byte) ([]byte, *envelope.Error) {
				switch method {
				case envelope.MethodSelfUpdate:
					var p envelope.SelfUpdatePayload
					if err := json.Unmarshal(b, &p); err != nil {
						t.Error(err)
					}
					if p.Probe {
						if p.Managed != nil || p.RequestID != "" {
							t.Error("probe should not mutate or send config")
						}
						return []byte(`{"project":"arkade"}`), nil
					}
					submitted = p
					return []byte(`{"accepted":true}`), nil
				case envelope.MethodComposeList:
					return []byte(`{"projects":[{"name":"arkade","config_hash":"` + tc.hash + `"}]}`), nil
				default:
					t.Errorf("unexpected method %s", method)
					return nil, envelope.NewError(envelope.CodeUnsupported, "unexpected")
				}
			}))
			if err != nil {
				t.Fatal(err)
			}
			result, err := c.SelfUpdate(ctx, &api.SelfUpdateReq{AgentID: id})
			if tc.wantError {
				if err == nil || submitted.RequestID != "" {
					t.Fatal("drift should prevent submitting an update")
				}
				return
			}
			if err != nil || !result.Accepted || !selfUpdateRequestPattern.MatchString(submitted.RequestID) {
				t.Fatalf("unexpected update result: %+v %v", result, err)
			}
			if tc.managed && (submitted.Managed == nil || submitted.Managed.Project != name || submitted.Managed.EnvContent != "TEST=fixture") {
				t.Fatal("did not dispatch synced config")
			}
			if !tc.managed && submitted.Managed != nil {
				t.Fatal("external project should not receive a snapshot")
			}
		})
	}
}

func TestSelfUpdateStatusClassifiesWithoutLeakingLogs(t *testing.T) {
	session := &sessionStub{ok: true, actor: user.User{Role: user.RoleAdmin}}
	c := New(Deps{Registry: agentlink.NewRegistry(), Session: session})
	const requestID = "0123456789abcdef0123456789abcdef"
	const id = store.LocalAgentID
	state, exit := "exited", 1
	err := c.d.Registry.RegisterLocal(id, updateExecutorFunc(func(_ context.Context, method string, b []byte) ([]byte, *envelope.Error) {
		switch method {
		case envelope.MethodContainerInspect:
			var in envelope.ContainerInspectPayload
			_ = json.Unmarshal(b, &in)
			if in.ContainerID != envelope.SelfUpdateHelperName(requestID) {
				t.Error("wrong helper inspected")
			}
			out, _ := json.Marshal(envelope.ContainerInspectResult{ID: "helper-id", Name: in.ContainerID, State: state, ExitCode: exit})
			return out, nil
		case envelope.MethodContainerLogs:
			return []byte(`{"lines":["open /private/.env: permission denied", "TEST=fixture"]}`), nil
		default:
			t.Errorf("unexpected method %s", method)
			return nil, envelope.NewError(envelope.CodeUnsupported, "unexpected")
		}
	}))
	if err != nil {
		t.Fatal(err)
	}
	ctx := t.Context()
	req := &api.SelfUpdateStatusReq{AgentID: id, RequestID: requestID}
	out, err := c.SelfUpdateStatus(ctx, req)
	if err != nil || out.State != "failed" || !strings.Contains(out.Message, ".env") || strings.Contains(out.Message, "private") || strings.Contains(out.Message, "fixture") {
		t.Fatalf("unexpected status: %+v %v", out, err)
	}
	exit = 0
	out, err = c.SelfUpdateStatus(ctx, req)
	if err != nil || out.State != "succeeded" {
		t.Fatalf("unexpected status: %+v %v", out, err)
	}
	state = "running"
	out, err = c.SelfUpdateStatus(ctx, req)
	if err != nil || out.State != "running" {
		t.Fatalf("unexpected status: %+v %v", out, err)
	}
	session.actor.Role = user.RoleUser
	_, err = c.SelfUpdateStatus(ctx, req)
	requireError(t, err, 403, "该操作仅管理员可用")
}

func TestSelfUpdateStatusDetectsStuckCreatedAndNetworkFailure(t *testing.T) {
	session := &sessionStub{ok: true, actor: user.User{Role: user.RoleAdmin}}
	c := New(Deps{Registry: agentlink.NewRegistry(), Session: session})
	const requestID = "fedcba9876543210fedcba9876543210"
	const id = store.LocalAgentID
	inspectResult := envelope.ContainerInspectResult{
		ID:      "helper-id",
		Name:    envelope.SelfUpdateHelperName(requestID),
		State:   "created",
		Created: time.Now().Add(-3 * time.Minute).UTC().Format(time.RFC3339Nano),
	}
	err := c.d.Registry.RegisterLocal(id, updateExecutorFunc(func(_ context.Context, method string, _ []byte) ([]byte, *envelope.Error) {
		switch method {
		case envelope.MethodContainerInspect:
			out, _ := json.Marshal(inspectResult)
			return out, nil
		case envelope.MethodContainerLogs:
			return []byte(`{"lines":["failed to copy: read tcp 192.168.50.243:45302->104.17.109.191:443: read: connection reset by peer"]}`), nil
		default:
			return nil, envelope.NewError(envelope.CodeUnsupported, "unexpected")
		}
	}))
	if err != nil {
		t.Fatal(err)
	}
	ctx := t.Context()
	req := &api.SelfUpdateStatusReq{AgentID: id, RequestID: requestID}

	// 超过 1 分钟仍为 created 应直接判失败，不无限 pending。
	out, err := c.SelfUpdateStatus(ctx, req)
	if err != nil || out.State != "failed" || !strings.Contains(out.Message, "未能启动") {
		t.Fatalf("超时 created 助手应判失败：%+v %v", out, err)
	}

	// 网络/镜像源断连应给出明确中文诊断，不泄露 IP 或端口。
	inspectResult.State = "exited"
	inspectResult.ExitCode = 18
	out, err = c.SelfUpdateStatus(ctx, req)
	if err != nil || out.State != "failed" || !strings.Contains(out.Message, "镜像源") || strings.Contains(out.Message, "192.168") {
		t.Fatalf("网络断连失败分类不符合预期：%+v %v", out, err)
	}
}

func TestSelfUpdatePropagatesForceAndActiveHelperMetadata(t *testing.T) {
	c, db, _ := setup(t)
	ctx := t.Context()
	if err := db.EnsureEmbeddedLocalAgent(ctx); err != nil {
		t.Fatal(err)
	}
	var gotForce bool
	err := c.d.Registry.RegisterLocal(store.LocalAgentID, updateExecutorFunc(func(_ context.Context, method string, b []byte) ([]byte, *envelope.Error) {
		if method != envelope.MethodSelfUpdate {
			return nil, envelope.NewError(envelope.CodeUnsupported, "unexpected")
		}
		var p envelope.SelfUpdatePayload
		_ = json.Unmarshal(b, &p)
		if p.Probe {
			if p.Force {
				t.Error("probe 请求不能携带 force")
			}
			return []byte(`{"project":"arkade"}`), nil
		}
		gotForce = p.Force
		if !p.Force {
			return []byte(`{"accepted":false,"blockers":["已有自更新助手尚未结束（运行中，已持续 10 分钟）"],"active_helper_name":"arkade-selfupdate-old","active_helper_state":"running","active_helper_age_seconds":600,"can_force_retry":true}`), nil
		}
		return []byte(`{"accepted":true,"message":"已开始更新"}`), nil
	}))
	if err != nil {
		t.Fatal(err)
	}

	blockedRes, err := c.SelfUpdate(ctx, &api.SelfUpdateReq{AgentID: store.LocalAgentID})
	if err != nil || blockedRes.Accepted || !blockedRes.CanForceRetry || blockedRes.ActiveHelperName != "arkade-selfupdate-old" || blockedRes.ActiveHelperAgeSeconds != 600 {
		t.Fatalf("未带 force 时应透传旧助手状态与可强制重试标记：%+v %v", blockedRes, err)
	}

	retryRes, err := c.SelfUpdate(ctx, &api.SelfUpdateReq{AgentID: store.LocalAgentID, Force: true})
	if err != nil || !retryRes.Accepted || !gotForce {
		t.Fatalf("带 force=true 时应透传给执行器并受理：%+v gotForce=%v err=%v", retryRes, gotForce, err)
	}
}

func TestSelfUpdateLegacyK8sFallbackAndStatus(t *testing.T) {
	c, db, _ := setup(t)
	ctx := t.Context()
	const agentID = "agent-k3s-legacy"
	if err := db.UpsertAgent(ctx, store.AgentRecord{
		ID:      agentID,
		Name:    "sonow-k3s",
		Runtime: string(envelope.RuntimeKubernetes),
		Version: "0.27.2",
		Status:  "online",
	}); err != nil {
		t.Fatal(err)
	}

	var restarted envelope.K8sWorkloadRef
	pullPolicy := "Always"
	podsResp := envelope.K8sPodListResult{}

	if err := c.d.Registry.RegisterLocal(agentID, updateExecutorFunc(func(_ context.Context, method string, b []byte) ([]byte, *envelope.Error) {
		switch method {
		case envelope.MethodSelfUpdate:
			return nil, envelope.NewError(envelope.CodeUnsupported, "Agent 不支持方法 self.update")
		case envelope.MethodK8sWorkloadGet:
			var ref envelope.K8sWorkloadRef
			_ = json.Unmarshal(b, &ref)
			detail := envelope.K8sWorkloadDetail{
				K8sWorkloadSummary: envelope.K8sWorkloadSummary{
					Kind:      ref.Kind,
					Namespace: ref.Namespace,
					Name:      ref.Name,
					Images:    []string{"ayflying/arkade-agent:latest"},
				},
				Containers: []envelope.K8sContainerSpec{{Name: "agent", Image: "ayflying/arkade-agent:latest"}},
				YAML: "spec:\n  template:\n    spec:\n      containers:\n        - name: agent\n          image: ayflying/arkade-agent:latest\n          imagePullPolicy: " + pullPolicy + "\n",
			}
			out, _ := json.Marshal(detail)
			return out, nil
		case envelope.MethodK8sWorkloadRestart:
			_ = json.Unmarshal(b, &restarted)
			return []byte(`{"ok":true}`), nil
		case envelope.MethodK8sPodList:
			out, _ := json.Marshal(podsResp)
			return out, nil
		default:
			t.Errorf("unexpected method %s", method)
			return nil, envelope.NewError(envelope.CodeUnsupported, "unexpected")
		}
	})); err != nil {
		t.Fatal(err)
	}

	// 1. 拉取策略为 IfNotPresent 时通过完整 SelfUpdate 入口应明确阻塞，不发起重启。
	pullPolicy = "IfNotPresent"
	blocked, err := c.SelfUpdate(ctx, &api.SelfUpdateReq{AgentID: agentID})
	if err != nil || blocked.Accepted || len(blocked.Blockers) == 0 || !strings.Contains(blocked.Blockers[0], "IfNotPresent") {
		t.Fatalf("IfNotPresent 应被阻塞: %+v err=%v", blocked, err)
	}
	if restarted.Name != "" {
		t.Fatalf("被阻塞时不应触发重启: %+v", restarted)
	}

	// 2. 拉取策略为 Always 时通过完整 SelfUpdate 入口应自动降级走 k8s.workload.restart 并登记跟踪。
	pullPolicy = "Always"
	okRes, err := c.SelfUpdate(ctx, &api.SelfUpdateReq{AgentID: agentID})
	if err != nil || !okRes.Accepted || restarted.Namespace != "arkade-system" || restarted.Name != "arkade-agent" {
		t.Fatalf("旧版 K8s Agent 兼容升级失败: %+v restarted=%+v err=%v", okRes, restarted, err)
	}

	reqID := okRes.RequestID
	if !selfUpdateRequestPattern.MatchString(reqID) {
		t.Fatalf("返回的 request_id 格式不合法: %q", reqID)
	}

	// 3. K8s 更新状态探测：旧 Pod 异常不干扰，新 Pod ContainerCreating 返回 running，ImagePullBackOff 立即返回 failed。
	now := time.Now().Unix()
	podsResp = envelope.K8sPodListResult{
		Pods: []envelope.K8sPodSummary{
			{
				Namespace: "arkade-system",
				Name:      "arkade-agent-old-1",
				Status:    "ImagePullBackOff",
				CreatedAt: now - 3600,
			},
			{
				Namespace: "arkade-system",
				Name:      "arkade-agent-new-1",
				Status:    "ContainerCreating",
				CreatedAt: now,
				Containers: []envelope.K8sPodContainerStatus{
					{Name: "agent", State: "waiting", Reason: "ContainerCreating"},
				},
			},
		},
	}
	st, err := c.SelfUpdateStatus(ctx, &api.SelfUpdateStatusReq{AgentID: agentID, RequestID: reqID})
	if err != nil || st.State != "running" {
		t.Fatalf("新 Pod 正在创建应返回 running: %+v err=%v", st, err)
	}

	podsResp.Pods[1].Status = "ImagePullBackOff"
	podsResp.Pods[1].Containers[0].Reason = "ImagePullBackOff"
	st, err = c.SelfUpdateStatus(ctx, &api.SelfUpdateStatusReq{AgentID: agentID, RequestID: reqID})
	if err != nil || st.State != "failed" || !strings.Contains(st.Message, "ImagePullBackOff") {
		t.Fatalf("新 Pod 拉镜像失败应立即判 failed: %+v err=%v", st, err)
	}
}

func TestSelfUpdateK8sFallbackAndStatusWithoutDB(t *testing.T) {
	session := &sessionStub{ok: true, actor: user.User{Role: user.RoleAdmin}}
	c := New(Deps{Registry: agentlink.NewRegistry(), Session: session})
	const agentID = "agent-k3s-unit"
	const reqID = "11223344556677889900aabbccddeeff"

	var restarted envelope.K8sWorkloadRef
	pullPolicy := "Always"
	defaultFound := false
	podsResp := envelope.K8sPodListResult{}

	if err := c.d.Registry.RegisterLocal(agentID, updateExecutorFunc(func(_ context.Context, method string, b []byte) ([]byte, *envelope.Error) {
		switch method {
		case envelope.MethodK8sWorkloadGet:
			var ref envelope.K8sWorkloadRef
			_ = json.Unmarshal(b, &ref)
			if !defaultFound && ref.Namespace == "arkade-system" && ref.Name == "arkade-agent" {
				return nil, envelope.NewError(envelope.CodeNotFound, "not found")
			}
			detail := envelope.K8sWorkloadDetail{
				K8sWorkloadSummary: envelope.K8sWorkloadSummary{
					Kind:      ref.Kind,
					Namespace: ref.Namespace,
					Name:      ref.Name,
					Images:    []string{"ayflying/arkade-agent:latest"},
				},
				Containers: []envelope.K8sContainerSpec{{Name: "agent", Image: "ayflying/arkade-agent:latest"}},
				YAML: "spec:\n  template:\n    spec:\n      containers:\n        - name: agent\n          image: ayflying/arkade-agent:latest\n          imagePullPolicy: " + pullPolicy + "\n",
			}
			out, _ := json.Marshal(detail)
			return out, nil
		case envelope.MethodK8sWorkloadList:
			out, _ := json.Marshal(envelope.K8sWorkloadListResult{
				Workloads: []envelope.K8sWorkloadSummary{
					{Kind: "Deployment", Namespace: "ops", Name: "my-agent", Images: []string{"ayflying/arkade-agent:latest"}},
				},
			})
			return out, nil
		case envelope.MethodK8sWorkloadRestart:
			_ = json.Unmarshal(b, &restarted)
			return []byte(`{"ok":true}`), nil
		case envelope.MethodK8sPodList:
			out, _ := json.Marshal(podsResp)
			return out, nil
		default:
			return nil, envelope.NewError(envelope.CodeUnsupported, "unexpected")
		}
	})); err != nil {
		t.Fatal(err)
	}

	ctx := t.Context()

	// 1. 默认 arkade-system/arkade-agent 不存在时，自动发现集群内唯一 arkade-agent 工作负载（ops/my-agent）。
	res, cerr := c.selfUpdateLegacyK8sAgent(ctx, agentID)
	if cerr != nil || !res.Accepted || restarted.Namespace != "ops" || restarted.Name != "my-agent" {
		t.Fatalf("自动发现自定义命名空间工作负载失败: %+v restarted=%+v cerr=%v", res, restarted, cerr)
	}

	// 2. IfNotPresent 阻塞检查。
	restarted = envelope.K8sWorkloadRef{}
	defaultFound = true
	pullPolicy = "IfNotPresent"
	blocked, cerr := c.selfUpdateLegacyK8sAgent(ctx, agentID)
	if cerr != nil || blocked.Accepted || len(blocked.Blockers) == 0 || !strings.Contains(blocked.Blockers[0], "IfNotPresent") || restarted.Name != "" {
		t.Fatalf("IfNotPresent 应被拦截且不触发重启: %+v restarted=%+v cerr=%v", blocked, restarted, cerr)
	}

	// 3. K8s Pod 状态分类：新 Pod 拉取中返回 running，ImagePullBackOff 立即返回 failed。
	c.recordK8sSelfUpdate(agentID, reqID, "ops", "Deployment/my-agent")
	now := time.Now().Unix()
	podsResp = envelope.K8sPodListResult{
		Pods: []envelope.K8sPodSummary{
			{Namespace: "ops", Name: "my-agent-old", Status: "CrashLoopBackOff", CreatedAt: now - 600},
			{
				Namespace: "ops",
				Name:      "my-agent-new",
				Status:    "ContainerCreating",
				CreatedAt: now,
				Containers: []envelope.K8sPodContainerStatus{
					{Name: "agent", State: "waiting", Reason: "ContainerCreating"},
				},
			},
		},
	}
	st := c.k8sSelfUpdateStatus(ctx, agentID, reqID)
	if st.State != "running" {
		t.Fatalf("期望 running，实际: %+v", st)
	}
	podsResp.Pods[1].Containers[0].Reason = "ErrImagePull"
	st = c.k8sSelfUpdateStatus(ctx, agentID, reqID)
	if st.State != "failed" || !strings.Contains(st.Message, "ErrImagePull") {
		t.Fatalf("期望 failed+ErrImagePull，实际: %+v", st)
	}
}
