package handler

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"arkade/agent/internal/k8s"
	"arkade/agent/internal/runtime"
	"arkade/protocol/envelope"
)

type fakeK8sRuntime struct {
	fakeRuntime
	client *k8s.Client
}

func (f *fakeK8sRuntime) K8sClient() *k8s.Client { return f.client }

func (f *fakeK8sRuntime) Info(context.Context) (runtime.Info, error) {
	return runtime.Info{Kind: runtime.KindKubernetes, Version: "v1.31.4+k3s1", APIVer: "1.31", Endpoint: "in-cluster"}, nil
}

func TestK8sHandlerRegistrationAndIsolation(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/v1/nodes":
			_, _ = w.Write([]byte(`{"items":[{"metadata":{"name":"n1"},"status":{"conditions":[{"type":"Ready","status":"True"}]}}]}`))
		default:
			w.WriteHeader(http.StatusNotFound)
			_, _ = w.Write([]byte(`{"reason":"NotFound","message":"pod not found"}`))
		}
	}))
	defer srv.Close()

	client, err := k8s.NewClient(&k8s.RestConfig{Server: srv.URL})
	if err != nil {
		t.Fatal(err)
	}
	rt := &fakeK8sRuntime{client: client}

	reg := NewRegistry()
	RegisterDefaultsFull(reg, rt, nil, nil, "", nil)

	methods := map[string]bool{}
	for _, m := range reg.Methods() {
		methods[m] = true
	}
	if !methods[envelope.MethodK8sNodeList] || !methods[envelope.MethodK8sApply] || !methods[envelope.MethodRuntimeInfo] || !methods[envelope.MethodSelfUpdate] {
		t.Fatalf("缺少预期的 K8s 方法，实际: %v", reg.Methods())
	}
	if methods[envelope.MethodContainerList] || methods[envelope.MethodComposeList] {
		t.Fatalf("K8s 运行时不应注册 Docker 方法，实际: %v", reg.Methods())
	}

	// 验证 K8s self.update 参数校验（空 request_id 返回 bad_request）
	badSelfResp := reg.Dispatch(context.Background(), &envelope.Envelope{
		V: envelope.Version, ID: "self-bad", Type: envelope.TypeRequest, Method: envelope.MethodSelfUpdate, Payload: []byte(`{}`),
	})
	if badSelfResp.Error == nil || badSelfResp.Error.Code != envelope.CodeBadRequest {
		t.Fatalf("空 request_id 应返回 bad_request，实际: %+v", badSelfResp.Error)
	}

	// 验证 runtime.info 返回 kubernetes 类型
	infoResp := reg.Dispatch(context.Background(), &envelope.Envelope{
		V: envelope.Version, ID: "1", Type: envelope.TypeRequest, Method: envelope.MethodRuntimeInfo,
	})
	if infoResp.Error != nil {
		t.Fatalf("runtime.info 失败: %+v", infoResp.Error)
	}
	var info envelope.RuntimeInfo
	if err := envelope.DecodePayload(infoResp, &info); err != nil {
		t.Fatal(err)
	}
	if info.Kind != envelope.RuntimeKubernetes {
		t.Fatalf("期望 kubernetes，实际 %q", info.Kind)
	}

	// 验证 k8s.node.list 正常返回
	nodeResp := reg.Dispatch(context.Background(), &envelope.Envelope{
		V: envelope.Version, ID: "2", Type: envelope.TypeRequest, Method: envelope.MethodK8sNodeList,
	})
	if nodeResp.Error != nil {
		t.Fatalf("k8s.node.list 失败: %+v", nodeResp.Error)
	}
	var nodeRes envelope.K8sNodeListResult
	if err := envelope.DecodePayload(nodeResp, &nodeRes); err != nil {
		t.Fatal(err)
	}
	if len(nodeRes.Nodes) != 1 || nodeRes.Nodes[0].Name != "n1" {
		t.Fatalf("节点列表不符: %+v", nodeRes.Nodes)
	}

	// 验证 404 精确映射为 not_found
	raw, _ := json.Marshal(envelope.K8sPodRef{Namespace: "default", Name: "missing"})
	podResp := reg.Dispatch(context.Background(), &envelope.Envelope{
		V: envelope.Version, ID: "3", Type: envelope.TypeRequest, Method: envelope.MethodK8sPodGet, Payload: raw,
	})
	if podResp.Error == nil || podResp.Error.Code != envelope.CodeNotFound {
		t.Fatalf("期望 not_found，实际 %+v", podResp.Error)
	}
}
