package handler

import (
	"context"
	"encoding/json"
	"log/slog"
	"strings"
	"time"

	"arkade/agent/internal/link"
	"arkade/agent/internal/runtime"
	"arkade/protocol/envelope"
)

// registerK8sTerminal 注册 K8s Pod 交互式终端处理器（k8s.pod.terminal.open）。
// 与 Docker 容器终端完全复用同一条独立 /agent/terminal WebSocket 隧道与 ServeTerminalBridge。
func registerK8sTerminal(reg *Registry, rt runtime.Runtime, dial TerminalDialFunc, rootCtx context.Context, log *slog.Logger) {
	krt, ok := rt.(runtime.KubernetesRuntime)
	if !ok || krt.K8sClient() == nil {
		return
	}
	if rootCtx == nil {
		rootCtx = context.Background()
	}
	client := krt.K8sClient()

	reg.Register(envelope.MethodK8sPodTerminalOpen, func(ctx context.Context, payload []byte) (any, error) {
		if len(payload) == 0 || string(payload) == "null" {
			return nil, badRequestf("缺少 Pod 终端会话载荷")
		}
		var p envelope.K8sPodTerminalOpenPayload
		if err := json.Unmarshal(payload, &p); err != nil {
			return nil, badRequestf("载荷格式错误: %v", err)
		}
		sid := strings.TrimSpace(p.SessionID)
		tok := strings.TrimSpace(p.Token)
		ns := strings.TrimSpace(p.Namespace)
		name := strings.TrimSpace(p.Name)
		if sid == "" || tok == "" || ns == "" || name == "" {
			return nil, badRequestf("session_id、token、namespace 与 name 不能为空")
		}
		p.Namespace = ns
		p.Name = name
		p.Container = strings.TrimSpace(p.Container)

		sess, err := client.OpenPodTerminal(ctx, p)
		if err != nil {
			return nil, translateK8sError(err)
		}

		go func() {
			dialCtx, cancel := context.WithTimeout(rootCtx, 15*time.Second)
			ws, derr := dial(dialCtx, sid, tok)
			cancel()
			if derr != nil {
				_ = sess.Close()
				if log != nil {
					log.Warn("K8s Pod 终端反向隧道建立失败", "session_id", sid, "namespace", ns, "pod", name, "error", derr)
				}
				return
			}
			link.ServeTerminalBridge(rootCtx, ws, sess)
		}()

		return envelope.ContainerTerminalOpenResult{
			SessionID: sid,
			Accepted:  true,
		}, nil
	})
}
