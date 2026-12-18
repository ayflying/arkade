package k8s

import (
	"context"
	"os"
	"strings"
	"testing"
	"time"

	"arkade/protocol/envelope"
)

// TestLiveK3sEndToEnd 在真实 K3s / K8s 集群上端到端验证全部核心读写、Apply、日志、Exec 与交互终端能力。
// 仅当设置环境变量 ARKADE_TEST_KUBECONFIG 时运行；测试结束自动清理全部临时资源。
func TestLiveK3sEndToEnd(t *testing.T) {
	kubeconfig := strings.TrimSpace(os.Getenv("ARKADE_TEST_KUBECONFIG"))
	if kubeconfig == "" {
		t.Skip("未设置 ARKADE_TEST_KUBECONFIG，跳过真实集群端到端测试")
	}

	cfg, err := LoadConfig(kubeconfig)
	if err != nil {
		t.Fatalf("加载 kubeconfig 失败: %v", err)
	}
	client, err := NewClient(cfg)
	if err != nil {
		t.Fatalf("构造客户端失败: %v", err)
	}

	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
	defer cancel()

	// 1. 探测版本与集群摘要
	summary, err := client.ClusterSummary(ctx)
	if err != nil {
		t.Fatalf("ClusterSummary 失败: %v", err)
	}
	t.Logf("集群探测成功: dist=%s version=%s nodes=%d/%d pods=%d/%d metrics=%v",
		summary.Distribution, summary.Version, summary.NodeReady, summary.NodeTotal,
		summary.PodRunning, summary.PodTotal, summary.MetricsAvailable)
	if summary.NodeReady < 1 {
		t.Fatalf("期望至少 1 个 Ready 节点，实际 %+v", summary)
	}

	// 2. 使用 Server-Side Apply 部署完整多文档 YAML（Namespace + ConfigMap + Secret + Service + Deployment）
	const ns = "arkade-k8s-e2e"
	const stack = "e2e-demo"
	manifest := `
apiVersion: v1
kind: Namespace
metadata:
  name: arkade-k8s-e2e
---
apiVersion: v1
kind: ConfigMap
metadata:
  name: demo-cfg
data:
  HELLO: "arkade-k3s"
---
apiVersion: v1
kind: Secret
metadata:
  name: demo-sec
type: Opaque
stringData:
  API_TOKEN: "top-secret-value"
---
apiVersion: v1
kind: Service
metadata:
  name: demo-svc
spec:
  selector:
    app: demo-busybox
  ports:
    - port: 8080
      targetPort: 8080
---
apiVersion: apps/v1
kind: Deployment
metadata:
  name: demo-busybox
spec:
  replicas: 1
  selector:
    matchLabels:
      app: demo-busybox
  template:
    metadata:
      labels:
        app: demo-busybox
    spec:
      containers:
        - name: app
          image: busybox:1.36
          command: ["/bin/sh", "-c", "echo arkade-boot-ok; sleep 3600"]
`
	// 确保任何路径退出都彻底清理临时命名空间与资源
	defer func() {
		cleanCtx, cleanCancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cleanCancel()
		_, _ = client.DeleteStackResources(cleanCtx, envelope.K8sStackQuery{
			StackName: stack,
			Namespace: ns,
			Content:   manifest,
		})
	}()

	applyRes, err := client.ApplyYAML(ctx, envelope.K8sApplyPayload{
		StackName: stack,
		Namespace: ns,
		Content:   manifest,
	})
	if err != nil {
		t.Fatalf("ApplyYAML 失败: %v", err)
	}
	if len(applyRes.Applied) != 5 {
		t.Fatalf("期望应用 5 个资源，实际 %+v", applyRes.Applied)
	}
	t.Logf("Server-Side Apply 成功: %d 个对象", len(applyRes.Applied))

	// 3. 等待 Pod 进入 Running
	var podName string
	deadline := time.Now().Add(90 * time.Second)
	for time.Now().Before(deadline) {
		podsRes, perr := client.ListPods(ctx, ns)
		if perr == nil {
			for _, p := range podsRes.Pods {
				if p.Phase == "Running" && p.ReadyCount >= 1 {
					podName = p.Name
					break
				}
			}
		}
		if podName != "" {
			break
		}
		time.Sleep(2 * time.Second)
	}
	if podName == "" {
		events, _ := client.ListEvents(ctx, ns)
		t.Fatalf("等待 Pod Running 超时，最近事件: %+v", events.Events)
	}
	t.Logf("Pod 已就绪: %s/%s", ns, podName)

	// 4. 验证 Logs
	logsRes, err := client.PodLogs(ctx, envelope.K8sPodLogsPayload{Namespace: ns, Name: podName, Container: "app", TailLines: 50})
	if err != nil || !strings.Contains(strings.Join(logsRes.Lines, "\n"), "arkade-boot-ok") {
		t.Fatalf("PodLogs 验证失败: res=%+v err=%v", logsRes, err)
	}
	t.Logf("PodLogs 验证通过: %v", logsRes.Lines)

	// 5. 验证一次性 ExecPod（成功 + 非零退出码）
	execOK, err := client.ExecPod(ctx, envelope.K8sPodExecPayload{
		Namespace: ns, Name: podName, Container: "app",
		Command: []string{"/bin/sh", "-c", "echo exec-pass-123"},
	})
	if err != nil || execOK.ExitCode != 0 || strings.TrimSpace(execOK.Stdout) != "exec-pass-123" {
		t.Fatalf("ExecPod(0) 失败: res=%+v err=%v", execOK, err)
	}
	execFail, err := client.ExecPod(ctx, envelope.K8sPodExecPayload{
		Namespace: ns, Name: podName, Container: "app",
		Command: []string{"/bin/sh", "-c", "echo err-msg >&2; exit 7"},
	})
	if err != nil || execFail.ExitCode != 7 || !strings.Contains(execFail.Stderr, "err-msg") {
		t.Fatalf("ExecPod(7) 失败: res=%+v err=%v", execFail, err)
	}
	t.Logf("ExecPod 验证通过 (exit 0 & exit 7)")

	// 6. 验证交互式 PTY 终端（OpenPodTerminal + Write + Read + Resize）
	sess, err := client.OpenPodTerminal(ctx, envelope.K8sPodTerminalOpenPayload{
		Namespace: ns, Name: podName, Container: "app",
		Command: []string{"/bin/sh"}, Cols: 100, Rows: 30,
	})
	if err != nil {
		t.Fatalf("OpenPodTerminal 失败: %v", err)
	}
	if err := sess.Resize(ctx, 120, 40); err != nil {
		t.Fatalf("Resize 失败: %v", err)
	}
	if _, err := sess.Write([]byte("echo tty-live-ok\nexit\n")); err != nil {
		t.Fatalf("终端写入失败: %v", err)
	}
	var termOut strings.Builder
	buf := make([]byte, 4096)
	readDone := make(chan struct{})
	go func() {
		defer close(readDone)
		for {
			n, rerr := sess.Read(buf)
			if n > 0 {
				termOut.Write(buf[:n])
				if strings.Contains(termOut.String(), "tty-live-ok") {
					return
				}
			}
			if rerr != nil {
				return
			}
		}
	}()
	select {
	case <-readDone:
	case <-time.After(10 * time.Second):
	}
	_ = sess.Close()
	if !strings.Contains(termOut.String(), "tty-live-ok") {
		t.Fatalf("交互式终端未收到预期回显，实际: %q", termOut.String())
	}
	t.Logf("OpenPodTerminal 交互终端验证通过")

	// 7. 验证 Workloads、Scale、Restart、ConfigMap、Secret、Service、StackResources
	if _, err := client.ScaleWorkload(ctx, envelope.K8sWorkloadScalePayload{
		Kind: "Deployment", Namespace: ns, Name: "demo-busybox", Replicas: 2,
	}); err != nil {
		t.Fatalf("ScaleWorkload 失败: %v", err)
	}
	if _, err := client.RestartWorkload(ctx, envelope.K8sWorkloadRef{
		Kind: "Deployment", Namespace: ns, Name: "demo-busybox",
	}); err != nil {
		t.Fatalf("RestartWorkload 失败: %v", err)
	}
	cm, err := client.GetConfigMap(ctx, ns, "demo-cfg")
	if err != nil || cm.Data["HELLO"] != "arkade-k3s" {
		t.Fatalf("GetConfigMap 失败: %+v err=%v", cm, err)
	}
	sec, err := client.GetSecret(ctx, ns, "demo-sec")
	if err != nil || sec.Data["API_TOKEN"] != "top-secret-value" {
		t.Fatalf("GetSecret 失败: %+v err=%v", sec, err)
	}
	stackRes, err := client.ListStackResources(ctx, envelope.K8sStackQuery{StackName: stack, Namespace: ns})
	if err != nil || len(stackRes.Workloads) != 1 || len(stackRes.Resources) < 4 {
		t.Fatalf("ListStackResources 不符: %+v err=%v", stackRes, err)
	}
	t.Logf("StackResources / Scale / Restart / ConfigMap / Secret 全部验证通过 (%d 个关联资源)", len(stackRes.Resources))
}
