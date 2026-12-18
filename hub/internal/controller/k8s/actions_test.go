package k8s

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"os"
	"strings"
	"testing"
	"time"

	"arkade/hub/internal/agentlink"
	"arkade/hub/internal/httpwire"
	"arkade/hub/internal/store"
	"arkade/hub/internal/storetest"
	"arkade/hub/internal/user"
	"arkade/protocol/envelope"
	"github.com/gogf/gf/v2/net/ghttp"
)

type stubSession struct {
	actor user.User
}

func (s stubSession) CurrentUser(context.Context) (user.User, bool) { return s.actor, true }
func (s stubSession) Token(context.Context) string                  { return "tok" }
func (s stubSession) SetCookie(context.Context, string, time.Time)  {}
func (s stubSession) ClearCookie(context.Context)                   {}

type stubLocalExec func(context.Context, string, []byte) ([]byte, *envelope.Error)

func (f stubLocalExec) Call(ctx context.Context, method string, payload []byte) ([]byte, *envelope.Error) {
	return f(ctx, method, payload)
}

func mustMarshal(v any) []byte {
	b, err := json.Marshal(v)
	if err != nil {
		panic(err)
	}
	return b
}

// TestDecodeJSONRestoresHiddenBody 不依赖数据库，验证 decodeJSON 在 HideRawBody 之后仍能解码严格 JSON。
func TestDecodeJSONRestoresHiddenBody(t *testing.T) {
	type sample struct {
		Command []string `json:"command"`
		Count   int      `json:"count"`
	}
	var got sample
	var gotErr error

	s := ghttp.GetServer("k8s-decode-json-test")
	s.SetDumpRouterMap(false)
	s.Group("/", func(g *ghttp.RouterGroup) {
		g.Middleware(func(r *ghttp.Request) {
			r.Request = httpwire.HideRawBody(r.Request)
			r.Middleware.Next()
		})
		g.POST("/echo", func(r *ghttp.Request) {
			got = sample{}
			gotErr = decodeJSON(r.Context(), &got)
			if gotErr != nil {
				r.Response.WriteStatusExit(http.StatusBadRequest, gotErr.Error())
				return
			}
			r.Response.WriteStatus(http.StatusOK, "ok")
		})
	})
	s.SetAddr("127.0.0.1:0")
	if err := s.Start(); err != nil {
		t.Fatalf("启动测试服务器失败: %v", err)
	}
	t.Cleanup(func() { _ = s.Shutdown() })
	base := "http://" + s.GetListenedAddress()

	resp, err := http.Post(base+"/echo", "application/json", strings.NewReader(`{"command":["uname","-a"],"count":2}`))
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK || len(got.Command) != 2 || got.Command[0] != "uname" || got.Count != 2 {
		t.Fatalf("隐藏 body 恢复解码失败: status=%d err=%v got=%+v", resp.StatusCode, gotErr, got)
	}

	resp, err = http.Post(base+"/echo", "application/json", strings.NewReader(`{"unknown":1}`))
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusBadRequest {
		t.Fatalf("未知字段必须被拒绝: status=%d", resp.StatusCode)
	}
}

// TestK8sActionHandlersDecodeHiddenJSONBody 在真 PG 环境下验证经过 HideRawBody 后，
// PodExec / ScaleWorkload / SetWorkloadImage 均能完整读取 JSON 参数。
func TestK8sActionHandlersDecodeHiddenJSONBody(t *testing.T) {
	if os.Getenv("ARKADE_TEST_PG_DSN") == "" {
		t.Skip("跳过真 PG 路由体测试：未设置 ARKADE_TEST_PG_DSN")
	}
	db, _ := storetest.Open(t)
	if err := db.UpsertAgent(t.Context(), store.AgentRecord{
		ID:      "agent-k3s",
		Name:    "sonow-k3s",
		Runtime: "kubernetes",
	}); err != nil {
		t.Fatal(err)
	}

	reg := agentlink.NewRegistry()
	var gotExec envelope.K8sPodExecPayload
	var gotScale envelope.K8sWorkloadScalePayload
	var gotImage envelope.K8sWorkloadSetImagePayload

	err := reg.RegisterLocal("agent-k3s", stubLocalExec(func(_ context.Context, method string, raw []byte) ([]byte, *envelope.Error) {
		switch method {
		case envelope.MethodK8sPodExec:
			_ = json.Unmarshal(raw, &gotExec)
			return mustMarshal(envelope.K8sPodExecResult{ExitCode: 0, Stdout: "ok"}), nil
		case envelope.MethodK8sWorkloadScale:
			_ = json.Unmarshal(raw, &gotScale)
			return mustMarshal(envelope.K8sActionResult{OK: true, Message: "scaled"}), nil
		case envelope.MethodK8sWorkloadSetImage:
			_ = json.Unmarshal(raw, &gotImage)
			return mustMarshal(envelope.K8sActionResult{OK: true, Message: "updated"}), nil
		default:
			return nil, envelope.NewError(envelope.CodeUnsupported, "unexpected method: "+method)
		}
	}))
	if err != nil {
		t.Fatal(err)
	}

	ctl := New(Deps{
		DB:       db,
		Registry: reg,
		Ops:      agentlink.NewOps(reg),
		Session:  stubSession{actor: user.User{ID: "u1", Username: "admin", Role: user.RoleAdmin}},
	})

	s := ghttp.GetServer("k8s-body-binding-pg-test")
	s.SetDumpRouterMap(false)
	s.Group("/", func(g *ghttp.RouterGroup) {
		g.Middleware(func(r *ghttp.Request) {
			r.Request = httpwire.HideRawBody(r.Request)
			r.Middleware.Next()
		})
		g.Bind(ctl)
	})
	s.SetAddr("127.0.0.1:0")
	if err := s.Start(); err != nil {
		t.Fatalf("启动测试服务器失败: %v", err)
	}
	t.Cleanup(func() { _ = s.Shutdown() })
	base := "http://" + s.GetListenedAddress()

	doPost := func(path, body string) (int, string) {
		resp, err := http.Post(base+path, "application/json", strings.NewReader(body))
		if err != nil {
			t.Fatalf("请求失败 %s: %v", path, err)
		}
		defer resp.Body.Close()
		raw, _ := io.ReadAll(resp.Body)
		return resp.StatusCode, string(raw)
	}

	if code, body := doPost("/api/agents/agent-k3s/k8s/pods/arkade-system/demo-pod/exec", `{"container":"agent","command":["uname","-a"],"timeout_sec":15}`); code != http.StatusOK {
		t.Fatalf("PodExec 状态码=%d body=%s", code, body)
	}
	if gotExec.Namespace != "arkade-system" || gotExec.Name != "demo-pod" || gotExec.Container != "agent" || len(gotExec.Command) != 2 || gotExec.Command[0] != "uname" || gotExec.TimeoutSec != 15 {
		t.Fatalf("PodExec 载荷解析错误: %+v", gotExec)
	}

	if code, body := doPost("/api/agents/agent-k3s/k8s/workloads/Deployment/default/web/scale", `{"replicas":3}`); code != http.StatusOK {
		t.Fatalf("ScaleWorkload 状态码=%d body=%s", code, body)
	}
	if gotScale.Kind != "Deployment" || gotScale.Namespace != "default" || gotScale.Name != "web" || gotScale.Replicas != 3 {
		t.Fatalf("ScaleWorkload 载荷解析错误: %+v", gotScale)
	}

	if code, body := doPost("/api/agents/agent-k3s/k8s/workloads/Deployment/default/web/image", `{"container":"app","image":"nginx:1.27"}`); code != http.StatusOK {
		t.Fatalf("SetWorkloadImage 状态码=%d body=%s", code, body)
	}
	if gotImage.Container != "app" || gotImage.Image != "nginx:1.27" {
		t.Fatalf("SetWorkloadImage 载荷解析错误: %+v", gotImage)
	}
}
