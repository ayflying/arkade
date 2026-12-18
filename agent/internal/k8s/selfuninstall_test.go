package k8s

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestResolveAndExecuteSelfUninstallDefaultNamespace(t *testing.T) {
	var deletedPaths []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/api/v1/namespaces/arkade-system/pods/arkade-agent-abc":
			_, _ = w.Write([]byte(`{
				"metadata":{"ownerReferences":[{"kind":"ReplicaSet","name":"arkade-agent-rs","controller":true}]},
				"spec":{"containers":[{"name":"agent","image":"ayflying/arkade-agent:latest"}]}
			}`))
		case r.Method == http.MethodGet && r.URL.Path == "/apis/apps/v1/namespaces/arkade-system/replicasets/arkade-agent-rs":
			_, _ = w.Write([]byte(`{"metadata":{"ownerReferences":[{"kind":"Deployment","name":"arkade-agent","controller":true}]}}`))
		case r.Method == http.MethodGet && r.URL.Path == "/apis/apps/v1/namespaces/arkade-system/deployments/arkade-agent":
			_, _ = w.Write([]byte(`{"spec":{"template":{"spec":{"containers":[{"name":"agent","image":"ayflying/arkade-agent:latest","imagePullPolicy":"Always"}]}}}}`))
		case r.Method == http.MethodDelete:
			deletedPaths = append(deletedPaths, r.URL.Path)
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write([]byte(`{}`))
		default:
			t.Errorf("意外请求: %s %s", r.Method, r.URL.Path)
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()

	c, err := NewClient(&RestConfig{Server: srv.URL})
	if err != nil {
		t.Fatal(err)
	}
	plan, err := c.resolveSelfUninstallWithIdentity(t.Context(), SelfIdentity{Namespace: "arkade-system", PodName: "arkade-agent-abc"})
	if err != nil {
		t.Fatalf("resolve failed: %v", err)
	}
	if !plan.DeleteNamespace || plan.ClusterRoleBind != "arkade-agent-admin" {
		t.Fatalf("unexpected plan: %+v", plan)
	}
	if err := c.ExecuteSelfUninstall(t.Context(), plan); err != nil {
		t.Fatalf("execute failed: %v", err)
	}
	// 必须先删命名空间再删 ClusterRoleBinding，避免权限提前失效导致删命名空间 403。
	if len(deletedPaths) != 2 ||
		deletedPaths[0] != "/api/v1/namespaces/arkade-system" ||
		deletedPaths[1] != "/apis/rbac.authorization.k8s.io/v1/clusterrolebindings/arkade-agent-admin" {
		t.Fatalf("删除顺序或目标不符: %v", deletedPaths)
	}
}

func TestResolveAndExecuteSelfUninstallCustomNamespaceOnlyDeletesWorkload(t *testing.T) {
	var deletedPaths []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/api/v1/namespaces/ops/pods/my-agent-0":
			_, _ = w.Write([]byte(`{
				"metadata":{"ownerReferences":[{"kind":"StatefulSet","name":"my-agent","controller":true}]},
				"spec":{"containers":[{"name":"agent","image":"ayflying/arkade-agent:latest"}]}
			}`))
		case r.Method == http.MethodGet && r.URL.Path == "/apis/apps/v1/namespaces/ops/statefulsets/my-agent":
			_, _ = w.Write([]byte(`{"spec":{"template":{"spec":{"containers":[{"name":"agent","image":"ayflying/arkade-agent:latest"}]}}}}`))
		case r.Method == http.MethodDelete:
			deletedPaths = append(deletedPaths, r.URL.Path)
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write([]byte(`{}`))
		default:
			t.Errorf("意外请求: %s %s", r.Method, r.URL.Path)
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()

	c, err := NewClient(&RestConfig{Server: srv.URL})
	if err != nil {
		t.Fatal(err)
	}
	plan, err := c.resolveSelfUninstallWithIdentity(t.Context(), SelfIdentity{Namespace: "ops", PodName: "my-agent-0"})
	if err != nil {
		t.Fatalf("resolve failed: %v", err)
	}
	if plan.DeleteNamespace || plan.ClusterRoleBind != "" {
		t.Fatalf("自定义命名空间不得删除命名空间或集群绑定: %+v", plan)
	}
	if err := c.ExecuteSelfUninstall(t.Context(), plan); err != nil {
		t.Fatalf("execute failed: %v", err)
	}
	if len(deletedPaths) != 1 || deletedPaths[0] != "/apis/apps/v1/namespaces/ops/statefulsets/my-agent" {
		t.Fatalf("应仅删除工作负载本身，实际: %v", deletedPaths)
	}
}

func TestResolveSelfUninstallWithoutPodIdentityFails(t *testing.T) {
	c, err := NewClient(&RestConfig{Server: "http://127.0.0.1:6443"})
	if err != nil {
		t.Fatal(err)
	}
	_, err = c.resolveSelfUninstallWithIdentity(t.Context(), SelfIdentity{})
	if err == nil || !strings.Contains(err.Error(), "非集群内 Pod 部署") {
		t.Fatalf("期望拒绝非集群内部署，实际: %v", err)
	}
}
