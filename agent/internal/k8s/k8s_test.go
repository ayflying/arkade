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
	"github.com/gorilla/websocket"
	"gopkg.in/yaml.v3"
)

func TestQuantityParsers(t *testing.T) {
	if got := parseCPUMilli("4"); got != 4000 {
		t.Fatalf("期望 4000m，实际 %d", got)
	}
	if got := parseCPUMilli("250m"); got != 250 {
		t.Fatalf("期望 250m，实际 %d", got)
	}
	if got := parseCPUMilli("125000000n"); got != 125 {
		t.Fatalf("期望 125m，实际 %d", got)
	}
	if got := parseMemoryBytes("128Mi"); got != 128*1024*1024 {
		t.Fatalf("期望 128MiB，实际 %d", got)
	}
	if got := parseMemoryBytes("2Gi"); got != 2*1024*1024*1024 {
		t.Fatalf("期望 2GiB，实际 %d", got)
	}
}

func TestParseKubeconfig(t *testing.T) {
	raw := `
apiVersion: v1
kind: Config
current-context: prod
clusters:
- name: prod-cluster
  cluster:
    server: https://10.0.0.1:6443/
    insecure-skip-tls-verify: true
contexts:
- name: prod
  context:
    cluster: prod-cluster
    user: admin
users:
- name: admin
  user:
    token: secret-tok-123
`
	cfg, err := ParseKubeconfig([]byte(raw), "")
	if err != nil {
		t.Fatalf("解析 kubeconfig 失败: %v", err)
	}
	if cfg.Server != "https://10.0.0.1:6443" {
		t.Fatalf("server 不符: %q", cfg.Server)
	}
	if cfg.BearerToken != "secret-tok-123" {
		t.Fatalf("token 不符: %q", cfg.BearerToken)
	}
	if !cfg.TLSConfig.InsecureSkipVerify {
		t.Fatal("应保留 insecure-skip-tls-verify")
	}
}

func TestClientReadAndMutations(t *testing.T) {
	var sawScalePatch, sawRestartPatch, sawApplyDeploy, sawApplySvc bool
	var appliedDeployYAML string

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer tok-1" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		p := r.URL.Path
		switch {
		case p == "/version":
			_, _ = w.Write([]byte(`{"gitVersion":"v1.31.4+k3s1","major":"1","minor":"31"}`))
		case p == "/api/v1/nodes":
			_, _ = w.Write([]byte(`{"items":[{"metadata":{"name":"node-1","labels":{"node-role.kubernetes.io/control-plane":""},"creationTimestamp":"2026-12-01T00:00:00Z"},"status":{"conditions":[{"type":"Ready","status":"True"}],"addresses":[{"type":"InternalIP","address":"192.168.50.243"}],"capacity":{"cpu":"4","memory":"8Gi"},"nodeInfo":{"kubeletVersion":"v1.31.4+k3s1"}}}]}`))
		case p == "/apis/metrics.k8s.io/v1beta1/nodes":
			_, _ = w.Write([]byte(`{"items":[{"metadata":{"name":"node-1"},"usage":{"cpu":"250000000n","memory":"1Gi"}}]}`))
		case p == "/apis/apps/v1/namespaces/demo/deployments/web/scale" && r.Method == http.MethodPatch:
			sawScalePatch = true
			_, _ = w.Write([]byte(`{}`))
		case p == "/apis/apps/v1/namespaces/demo/deployments/web" && r.Method == http.MethodPatch:
			body, _ := io.ReadAll(r.Body)
			if r.Header.Get("Content-Type") == contentTypeApplyYAML {
				if r.URL.Query().Get("fieldManager") != "arkade" {
					t.Errorf("Apply 缺少 fieldManager=arkade")
				}
				sawApplyDeploy = true
				appliedDeployYAML = string(body)
			} else if strings.Contains(string(body), "restartedAt") {
				sawRestartPatch = true
			}
			_, _ = w.Write([]byte(`{}`))
		case p == "/api/v1/namespaces/demo/services/web" && r.Method == http.MethodPatch:
			sawApplySvc = true
			_, _ = w.Write([]byte(`{}`))
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()

	c, err := NewClient(&RestConfig{Server: srv.URL, BearerToken: "tok-1"})
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()

	ver, err := c.ProbeVersion(ctx)
	if err != nil || ver.Distribution != "k3s" {
		t.Fatalf("应识别为 k3s，实际 %+v err=%v", ver, err)
	}

	nodes, err := c.ListNodes(ctx)
	if err != nil || len(nodes.Nodes) != 1 || !nodes.MetricsAvailable {
		t.Fatalf("ListNodes 异常: %+v err=%v", nodes, err)
	}
	if nodes.Nodes[0].CPUUsageMilli != 250 || nodes.Nodes[0].MemoryUsageBytes != 1024*1024*1024 {
		t.Fatalf("节点指标解析不符: %+v", nodes.Nodes[0])
	}

	if _, err := c.ScaleWorkload(ctx, envelope.K8sWorkloadScalePayload{Kind: "Deployment", Namespace: "demo", Name: "web", Replicas: 3}); err != nil {
		t.Fatalf("Scale 失败: %v", err)
	}
	if !sawScalePatch {
		t.Fatal("未发出 scale patch")
	}
	if _, err := c.RestartWorkload(ctx, envelope.K8sWorkloadRef{Kind: "Deployment", Namespace: "demo", Name: "web"}); err != nil {
		t.Fatalf("Restart 失败: %v", err)
	}
	if !sawRestartPatch {
		t.Fatal("未发出 restart patch")
	}

	manifest := `
apiVersion: apps/v1
kind: Deployment
metadata:
  name: web
spec:
  replicas: 1
  template:
    metadata:
      labels:
        app: web
    spec:
      containers:
      - name: web
        image: nginx:alpine
---
apiVersion: v1
kind: Service
metadata:
  name: web
spec:
  ports:
  - port: 80
`
	res, err := c.ApplyYAML(ctx, envelope.K8sApplyPayload{
		StackName: "my-app",
		Namespace: "demo",
		Content:   manifest,
	})
	if err != nil {
		t.Fatalf("ApplyYAML 失败: %v", err)
	}
	if !sawApplyDeploy || !sawApplySvc || len(res.Applied) != 2 {
		t.Fatalf("Apply 结果不符: deploy=%v svc=%v res=%+v", sawApplyDeploy, sawApplySvc, res)
	}
	var parsed map[string]any
	if err := yaml.Unmarshal([]byte(appliedDeployYAML), &parsed); err != nil {
		t.Fatal(err)
	}
	meta := parsed["metadata"].(map[string]any)
	labels := meta["labels"].(map[string]any)
	if labels[StackLabelKey] != "my-app" {
		t.Fatalf("未注入 arkade.io/stack 标签: %+v", labels)
	}
}

func TestExecAndPodTerminal(t *testing.T) {
	upgrader := websocket.Upgrader{
		Subprotocols: []string{k8sExecSubprotocol},
		CheckOrigin:  func(*http.Request) bool { return true },
	}
	var sawResize bool

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		conn, err := upgrader.Upgrade(w, r, nil)
		if err != nil {
			return
		}
		defer func() { _ = conn.Close() }()

		if r.URL.Query().Get("tty") == "false" {
			_ = conn.WriteMessage(websocket.BinaryMessage, append([]byte{k8sChannelStdout}, []byte("hello-out")...))
			_ = conn.WriteMessage(websocket.BinaryMessage, append([]byte{k8sChannelStderr}, []byte("warn-err")...))
			st, _ := json.Marshal(map[string]any{
				"status": "Failure",
				"reason": "NonZeroExitCode",
				"details": map[string]any{
					"causes": []map[string]any{{"reason": "ExitCode", "message": "42"}},
				},
			})
			_ = conn.WriteMessage(websocket.BinaryMessage, append([]byte{k8sChannelError}, st...))
			return
		}

		// TTY 模式：验证收到 resize 帧并回显 stdin 到 stdout
		for {
			_, data, err := conn.ReadMessage()
			if err != nil {
				return
			}
			if len(data) == 0 {
				continue
			}
			switch data[0] {
			case k8sChannelResize:
				sawResize = true
			case k8sChannelStdin:
				_ = conn.WriteMessage(websocket.BinaryMessage, append([]byte{k8sChannelStdout}, data[1:]...))
				return
			}
		}
	}))
	defer srv.Close()

	c, err := NewClient(&RestConfig{Server: srv.URL})
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()

	execRes, err := c.ExecPod(ctx, envelope.K8sPodExecPayload{
		Namespace: "default", Name: "p1", Command: []string{"sh", "-c", "exit 42"},
	})
	if err != nil {
		t.Fatalf("ExecPod 失败: %v", err)
	}
	if execRes.ExitCode != 42 || execRes.Stdout != "hello-out" || execRes.Stderr != "warn-err" {
		t.Fatalf("ExecPod 结果不符: %+v", execRes)
	}

	sess, err := c.OpenPodTerminal(ctx, envelope.K8sPodTerminalOpenPayload{
		Namespace: "default", Name: "p1", Cols: 100, Rows: 30,
	})
	if err != nil {
		t.Fatalf("OpenPodTerminal 失败: %v", err)
	}
	defer func() { _ = sess.Close() }()
	if _, err := sess.Write([]byte("ls\n")); err != nil {
		t.Fatal(err)
	}
	buf := make([]byte, 32)
	n, err := sess.Read(buf)
	if err != nil || string(buf[:n]) != "ls\n" {
		t.Fatalf("终端回显不符: %q err=%v", string(buf[:n]), err)
	}
	if !sawResize {
		t.Fatal("未向 kube-apiserver 发送初始 resize 帧")
	}
}
