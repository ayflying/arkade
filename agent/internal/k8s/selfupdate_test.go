package k8s

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"arkade/protocol/envelope"
)

func TestK8sSelfUpdateDeploymentRolloutAndProbe(t *testing.T) {
	var patchedPath string
	var patchedBody map[string]any

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/api/v1/namespaces/arkade-system/pods/arkade-agent-abc12-xyz":
			_, _ = w.Write([]byte(`{
				"metadata": {
					"name": "arkade-agent-abc12-xyz",
					"ownerReferences": [{"kind": "ReplicaSet", "name": "arkade-agent-abc12", "controller": true}]
				}
			}`))
		case r.Method == http.MethodGet && r.URL.Path == "/apis/apps/v1/namespaces/arkade-system/replicasets/arkade-agent-abc12":
			_, _ = w.Write([]byte(`{
				"metadata": {
					"name": "arkade-agent-abc12",
					"ownerReferences": [{"kind": "Deployment", "name": "arkade-agent", "controller": true}]
				}
			}`))
		case r.Method == http.MethodGet && r.URL.Path == "/apis/apps/v1/namespaces/arkade-system/deployments/arkade-agent":
			_, _ = w.Write([]byte(`{
				"spec": {
					"template": {
						"spec": {
							"containers": [
								{"name": "agent", "image": "ayflying/arkade-agent:latest", "imagePullPolicy": "Always"}
							]
						}
					}
				}
			}`))
		case r.Method == http.MethodPatch && r.URL.Path == "/apis/apps/v1/namespaces/arkade-system/deployments/arkade-agent":
			patchedPath = r.URL.Path
			raw, _ := io.ReadAll(r.Body)
			_ = json.Unmarshal(raw, &patchedBody)
			_, _ = w.Write([]byte(`{}`))
		default:
			w.WriteHeader(http.StatusNotFound)
			_, _ = w.Write([]byte(`{"reason":"NotFound","message":"not found"}`))
		}
	}))
	defer srv.Close()

	c, err := NewClient(&RestConfig{Server: srv.URL})
	if err != nil {
		t.Fatal(err)
	}
	id := SelfIdentity{Namespace: "arkade-system", PodName: "arkade-agent-abc12-xyz"}

	// Probe 模式只探测，不触发 Patch。
	probeRes, err := c.selfUpdateWithIdentity(context.Background(), envelope.SelfUpdatePayload{Probe: true}, id)
	if err != nil {
		t.Fatalf("probe 失败: %v", err)
	}
	if probeRes.Accepted || len(probeRes.Blockers) > 0 || probeRes.Project != "arkade-system" || probeRes.Service != "Deployment/arkade-agent" || probeRes.CurrentImage != "ayflying/arkade-agent:latest" {
		t.Fatalf("probe 结果不符预期: %+v", probeRes)
	}
	if patchedPath != "" {
		t.Fatalf("probe 不应发起 PATCH 请求，实际: %s", patchedPath)
	}

	// 正式触发自更新：应向 Deployment 写入 restartedAt 与 request-id 注解。
	res, err := c.selfUpdateWithIdentity(context.Background(), envelope.SelfUpdatePayload{RequestID: "0123456789abcdef0123456789abcdef"}, id)
	if err != nil {
		t.Fatalf("selfUpdate 失败: %v", err)
	}
	if !res.Accepted || len(res.Blockers) > 0 || res.Project != "arkade-system" || res.Service != "Deployment/arkade-agent" {
		t.Fatalf("selfUpdate 结果不符预期: %+v", res)
	}
	if patchedPath != "/apis/apps/v1/namespaces/arkade-system/deployments/arkade-agent" {
		t.Fatalf("PATCH 路径不符: %s", patchedPath)
	}
	spec := patchedBody["spec"].(map[string]any)
	tpl := spec["template"].(map[string]any)
	meta := tpl["metadata"].(map[string]any)
	ann := meta["annotations"].(map[string]any)
	if ann["kubectl.kubernetes.io/restartedAt"] == "" {
		t.Fatalf("缺少 restartedAt 注解: %+v", ann)
	}
	if ann[selfUpdateAnnotationKey] != "0123456789abcdef0123456789abcdef" {
		t.Fatalf("缺少 request-id 注解: %+v", ann)
	}
}

func TestK8sSelfUpdateBlockers(t *testing.T) {
	t.Run("非集群内Pod部署", func(t *testing.T) {
		c, err := NewClient(&RestConfig{Server: "http://127.0.0.1:1"})
		if err != nil {
			t.Fatal(err)
		}
		res, err := c.selfUpdateWithIdentity(context.Background(), envelope.SelfUpdatePayload{RequestID: "abc"}, SelfIdentity{})
		if err != nil || res.Accepted || len(res.Blockers) == 0 || !strings.Contains(res.Blockers[0], "非集群内") {
			t.Fatalf("应返回非集群内 Pod 阻塞原因: %+v err=%v", res, err)
		}
	})

	t.Run("固定版本标签与拉取策略校验", func(t *testing.T) {
		cases := []struct {
			image      string
			policy     string
			wantReason string
		}{
			{"ayflying/arkade-agent:latest", "Always", ""},
			{"ayflying/arkade-agent:latest", "", ""},
			{"ayflying/arkade-agent", "", ""},
			{"ayflying/arkade-agent:edge", "Always", ""},
			{"ayflying/arkade-agent:latest", "IfNotPresent", "IfNotPresent"},
			{"ayflying/arkade-agent:latest", "Never", "Never"},
			{"ayflying/arkade-agent:edge", "", "IfNotPresent"},
			{"ayflying/arkade-agent:0.27.2", "Always", "固定版本标签"},
			{"ayflying/arkade-agent:v1.2.3", "Always", "固定版本标签"},
			{"ayflying/arkade-agent@sha256:abcdef", "Always", "固定镜像摘要"},
			{"registry.local:5000/arkade-agent", "", ""},
			{"registry.local:5000/arkade-agent:latest", "Always", ""},
		}
		for _, tc := range cases {
			got := CheckK8sSelfUpdateImage(tc.image, tc.policy)
			if tc.wantReason == "" && got != "" {
				t.Errorf("image=%q policy=%q 预期放行，实际阻塞: %s", tc.image, tc.policy, got)
			}
			if tc.wantReason != "" && !strings.Contains(got, tc.wantReason) {
				t.Errorf("image=%q policy=%q 预期包含 %q，实际: %q", tc.image, tc.policy, tc.wantReason, got)
			}
		}
	})

	t.Run("裸Pod未托管返回阻塞而非故障", func(t *testing.T) {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			_, _ = w.Write([]byte(`{"metadata":{"name":"standalone-agent"}}`))
		}))
		defer srv.Close()
		c, _ := NewClient(&RestConfig{Server: srv.URL})
		res, err := c.selfUpdateWithIdentity(context.Background(), envelope.SelfUpdatePayload{RequestID: "abc"}, SelfIdentity{Namespace: "arkade-system", PodName: "standalone-agent"})
		if err != nil || res.Accepted || len(res.Blockers) == 0 || !strings.Contains(res.Blockers[0], "未由 Deployment") {
			t.Fatalf("裸 Pod 应返回明确 Blocker: %+v err=%v", res, err)
		}
	})
}
