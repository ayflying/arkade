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

func TestAdoptCandidatesPreviewAndLabel(t *testing.T) {
	var labeledPaths []string
	var lastPatch map[string]any

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/apis/apps/v1":
			_, _ = w.Write([]byte(`{"resources":[{"name":"deployments","namespaced":true,"kind":"Deployment"}]}`))
		case r.Method == http.MethodGet && r.URL.Path == "/api/v1":
			_, _ = w.Write([]byte(`{"resources":[{"name":"services","namespaced":true,"kind":"Service"}]}`))
		case r.Method == http.MethodGet && r.URL.Path == "/apis/apps/v1/namespaces/default/deployments":
			_, _ = w.Write([]byte(`{
				"items": [
					{"metadata":{"namespace":"default","name":"already-managed","labels":{"arkade.io/stack":"old"}}},
					{"metadata":{"namespace":"default","name":"demo-api","labels":{"app":"demo"}},"spec":{"replicas":2,"template":{"spec":{"containers":[{"image":"nginx:1.27"}]}}},"status":{"readyReplicas":2}}
				]
			}`))
		case r.Method == http.MethodGet && r.URL.Path == "/api/v1/namespaces/default/services":
			_, _ = w.Write([]byte(`{
				"items": [
					{"metadata":{"namespace":"default","name":"kubernetes"}},
					{"metadata":{"namespace":"default","name":"demo-svc","labels":{"app":"demo"}}}
				]
			}`))
		case r.Method == http.MethodGet && r.URL.Path == "/apis/apps/v1/namespaces/default/deployments/demo-api":
			_, _ = w.Write([]byte(`{
				"apiVersion":"apps/v1","kind":"Deployment",
				"metadata":{"name":"demo-api","namespace":"default","uid":"u-1","resourceVersion":"99","managedFields":[{"manager":"kubectl"}],"annotations":{"deployment.kubernetes.io/revision":"3","custom/note":"keep"}},
				"spec":{"replicas":2,"template":{"metadata":{"creationTimestamp":null},"spec":{"containers":[{"name":"api","image":"nginx:1.27"}]}}},
				"status":{"readyReplicas":2}
			}`))
		case r.Method == http.MethodGet && r.URL.Path == "/api/v1/namespaces/default/services/demo-svc":
			_, _ = w.Write([]byte(`{
				"apiVersion":"v1","kind":"Service",
				"metadata":{"name":"demo-svc","namespace":"default","uid":"u-2","resourceVersion":"100"},
				"spec":{"clusterIP":"10.43.0.10","clusterIPs":["10.43.0.10"],"ports":[{"port":80}]}
			}`))
		case r.Method == http.MethodPatch:
			labeledPaths = append(labeledPaths, r.URL.Path)
			raw, _ := io.ReadAll(r.Body)
			_ = json.Unmarshal(raw, &lastPatch)
			_, _ = w.Write([]byte(`{}`))
		default:
			_, _ = w.Write([]byte(`{"items":[]}`))
		}
	}))
	defer srv.Close()

	c, err := NewClient(&RestConfig{Server: srv.URL})
	if err != nil {
		t.Fatal(err)
	}

	// 1. 扫描未纳管候选：应过滤已纳管资源与默认 kubernetes 系统 Service。
	cands, err := c.ListAdoptCandidates(context.Background(), "default")
	if err != nil {
		t.Fatalf("ListAdoptCandidates 失败: %v", err)
	}
	if len(cands.Items) != 2 {
		t.Fatalf("期望 2 个未纳管资源，实际 %d: %+v", len(cands.Items), cands.Items)
	}
	if cands.Items[0].Name != "demo-api" || cands.Items[0].AppLabel != "demo" || cands.Items[1].Name != "demo-svc" {
		t.Fatalf("候选列表不符合预期: %+v", cands.Items)
	}

	// 2. 导出清洗 YAML：应移除 uid / resourceVersion / managedFields / status / clusterIP，保留 custom/note。
	refs := []envelope.K8sResourceRef{
		{APIVersion: "apps/v1", Kind: "Deployment", Namespace: "default", Name: "demo-api"},
		{APIVersion: "v1", Kind: "Service", Namespace: "default", Name: "demo-svc"},
	}
	preview, err := c.PreviewAdoptYAML(context.Background(), envelope.K8sAdoptExportPayload{Namespace: "default", Resources: refs})
	if err != nil {
		t.Fatalf("PreviewAdoptYAML 失败: %v", err)
	}
	if preview.Count != 2 || !strings.Contains(preview.YAML, "---\n") {
		t.Fatalf("预览多文档 YAML 不符: count=%d\n%s", preview.Count, preview.YAML)
	}
	for _, forbidden := range []string{"resourceVersion", "managedFields", "10.43.0.10", "deployment.kubernetes.io/revision", "\nstatus:"} {
		if strings.Contains(preview.YAML, forbidden) {
			t.Fatalf("清洗后的 YAML 不应包含运行时字段 %q:\n%s", forbidden, preview.YAML)
		}
	}
	if !strings.Contains(preview.YAML, "custom/note: keep") {
		t.Fatalf("自定义注解应保留:\n%s", preview.YAML)
	}

	// 3. 无感打标签：仅写入 metadata.labels["arkade.io/stack"]，不碰 spec.template。
	res, err := c.LabelAdoptedResources(context.Background(), envelope.K8sAdoptLabelPayload{
		StackName: "demo-app",
		Namespace: "default",
		Resources: refs,
	})
	if err != nil {
		t.Fatalf("LabelAdoptedResources 失败: %v", err)
	}
	if len(res.Applied) != 2 || len(labeledPaths) != 2 {
		t.Fatalf("打标结果不符: applied=%+v paths=%v", res.Applied, labeledPaths)
	}
	if _, hasSpec := lastPatch["spec"]; hasSpec {
		t.Fatalf("无感接管不应修改 spec（会触发 Pod 重建）: %+v", lastPatch)
	}
}
