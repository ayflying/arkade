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

func TestNodeCordonDrainLabelsDelete(t *testing.T) {
	var cordoned bool
	var evictedPods []string
	var lastLabelPatch map[string]any
	var deletedNode string

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodPatch && r.URL.Path == "/api/v1/nodes/worker-1":
			raw, _ := io.ReadAll(r.Body)
			var body map[string]any
			_ = json.Unmarshal(raw, &body)
			if spec, ok := body["spec"].(map[string]any); ok {
				if v, ok := spec["unschedulable"].(bool); ok {
					cordoned = v
				}
			}
			if meta, ok := body["metadata"].(map[string]any); ok {
				if lbls, ok := meta["labels"].(map[string]any); ok {
					lastLabelPatch = lbls
				}
			}
			_, _ = w.Write([]byte(`{}`))
		case r.Method == http.MethodGet && r.URL.Path == "/api/v1/pods":
			_, _ = w.Write([]byte(`{
				"items": [
					{"metadata":{"namespace":"default","name":"web-1","ownerReferences":[{"kind":"ReplicaSet"}]},"status":{"phase":"Running"}},
					{"metadata":{"namespace":"kube-system","name":"ds-1","ownerReferences":[{"kind":"DaemonSet"}]},"status":{"phase":"Running"}},
					{"metadata":{"namespace":"kube-system","name":"static-1","annotations":{"kubernetes.io/config.mirror":"abc"}},"status":{"phase":"Running"}},
					{"metadata":{"namespace":"default","name":"done-job"},"status":{"phase":"Succeeded"}}
				]
			}`))
		case r.Method == http.MethodPost && strings.HasSuffix(r.URL.Path, "/eviction"):
			evictedPods = append(evictedPods, r.URL.Path)
			_, _ = w.Write([]byte(`{}`))
		case r.Method == http.MethodDelete && r.URL.Path == "/api/v1/nodes/worker-1":
			deletedNode = "worker-1"
			_, _ = w.Write([]byte(`{}`))
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()

	c, err := NewClient(&RestConfig{Server: srv.URL})
	if err != nil {
		t.Fatal(err)
	}

	// 1. Drain 应先暂停调度，并只驱逐托管业务 Pod（跳过 DaemonSet/静态/Succeeded）
	drainRes, err := c.DrainNode(context.Background(), envelope.K8sNodeDrainPayload{Name: "worker-1"})
	if err != nil {
		t.Fatalf("DrainNode 失败: %v", err)
	}
	if !cordoned || drainRes.Evicted != 1 || drainRes.Skipped != 3 {
		t.Fatalf("Drain 结果不符: cordoned=%v res=%+v", cordoned, drainRes)
	}
	if len(evictedPods) != 1 || evictedPods[0] != "/api/v1/namespaces/default/pods/web-1/eviction" {
		t.Fatalf("驱逐路径不符: %v", evictedPods)
	}

	// 2. Uncordon 恢复调度
	if _, err := c.CordonNode(context.Background(), envelope.K8sNodeCordonPayload{Name: "worker-1", Unschedulable: false}); err != nil {
		t.Fatal(err)
	}
	if cordoned {
		t.Fatal("Uncordon 后应为可调度")
	}

	// 3. 更新与删除标签（nil 代表删除键）
	gpu := "true"
	if _, err := c.UpdateNodeLabels(context.Background(), envelope.K8sNodeLabelsPayload{
		Name:   "worker-1",
		Labels: map[string]*string{"gpu": &gpu, "old-key": nil},
	}); err != nil {
		t.Fatal(err)
	}
	if lastLabelPatch["gpu"] != "true" {
		t.Fatalf("gpu 标签未写入: %+v", lastLabelPatch)
	}
	if v, exists := lastLabelPatch["old-key"]; !exists || v != nil {
		t.Fatalf("删除标签应传 null: %+v", lastLabelPatch)
	}

	// 4. 删除节点
	if _, err := c.DeleteNode(context.Background(), envelope.K8sNodeRef{Name: "worker-1"}); err != nil {
		t.Fatal(err)
	}
	if deletedNode != "worker-1" {
		t.Fatal("节点未触发删除")
	}
}
