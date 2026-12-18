package handler

import (
	"context"
	"fmt"
	"io"
	"log/slog"
	"strings"
	"sync"
	"time"

	"arkade/agent/internal/runtime"
	"arkade/protocol/envelope"
)

// selfUninstallDelay 是在回复 Accepted 后等待写循环把应答帧冲刷回 Hub 的短暂缓冲。
// 拆成变量方便单测覆盖为 0，避免单测等待真实时钟。
var selfUninstallDelay = 300 * time.Millisecond

const selfUninstallTimeout = 15 * time.Second

// RegisterSelfUninstall 仅由独立运行的 Agent 服务进程（cli/run.go）调用。
// Hub 内置本机执行器与离线 CLI 不调用本函数，从架构上杜绝任何误删 Hub 自身容器的可能。
func RegisterSelfUninstall(reg *Registry, rt runtime.Runtime, log *slog.Logger) {
	if log == nil {
		log = slog.New(slog.NewTextHandler(io.Discard, &slog.HandlerOptions{Level: slog.LevelError}))
	}
	reg.Register(envelope.MethodSelfUninstall, newSelfUninstallHandler(rt, log))
}

func newSelfUninstallHandler(rt runtime.Runtime, log *slog.Logger) Handler {
	var mu sync.Mutex
	var scheduled bool
	return func(ctx context.Context, payload []byte) (any, error) {
		var req envelope.SelfUninstallPayload
		if len(payload) > 0 && string(payload) != "null" {
			if err := decodePayloadInto(payload, &req); err != nil {
				return nil, badRequestf("卸载载荷无效")
			}
		}

		// Kubernetes 运行时优先走 K8s 原生工作负载/命名空间自清理。
		if krt, ok := rt.(runtime.KubernetesRuntime); ok && krt.K8sClient() != nil {
			client := krt.K8sClient()
			plan, err := client.ResolveSelfUninstall(ctx)
			if err != nil {
				return nil, envelope.NewError(envelope.CodeRuntimeFailed, err.Error())
			}
			targetDesc := plan.Describe()
			mu.Lock()
			first := !scheduled
			scheduled = true
			mu.Unlock()
			if first {
				go func() {
					if selfUninstallDelay > 0 {
						time.Sleep(selfUninstallDelay)
					}
					runCtx, cancel := context.WithTimeout(context.Background(), selfUninstallTimeout)
					defer cancel()
					log.Info("收到 Hub 移除通知，开始自动卸载当前 Kubernetes Agent", "target", targetDesc, "reason", strings.TrimSpace(req.Reason))
					if err := client.ExecuteSelfUninstall(runCtx, plan); err != nil {
						log.Error("自动卸载 Kubernetes Agent 失败", "target", targetDesc, "error", err)
					}
				}()
			}
			return envelope.SelfUninstallResult{
				Accepted: true,
				Target:   targetDesc,
				Message:  fmt.Sprintf("已触发自动卸载 %s", targetDesc),
			}, nil
		}

		// Docker / Podman 运行时走容器自清理（强制停删当前 Agent 容器本身，不动任何业务容器与数据卷）。
		cap, ok := rt.(runtime.SelfUninstallRuntime)
		if !ok {
			return nil, envelope.NewError(envelope.CodeUnsupported, "当前运行时不支持自动卸载 Agent")
		}
		target, err := cap.ResolveSelfUninstall(ctx)
		if err != nil {
			return nil, envelope.NewError(envelope.CodeRuntimeFailed, err.Error())
		}
		targetDesc := target.ContainerID
		if target.Name != "" {
			targetDesc = fmt.Sprintf("容器 %s", target.Name)
		}
		mu.Lock()
		first := !scheduled
		scheduled = true
		mu.Unlock()
		if first {
			go func() {
				if selfUninstallDelay > 0 {
					time.Sleep(selfUninstallDelay)
				}
				runCtx, cancel := context.WithTimeout(context.Background(), selfUninstallTimeout)
				defer cancel()
				log.Info("收到 Hub 移除通知，开始自动卸载当前 Agent 容器", "target", targetDesc, "reason", strings.TrimSpace(req.Reason))
				if err := cap.ExecuteSelfUninstall(runCtx, target); err != nil {
					log.Error("自动卸载 Agent 容器失败", "target", targetDesc, "error", err)
				}
			}()
		}
		return envelope.SelfUninstallResult{
			Accepted: true,
			Target:   targetDesc,
			Message:  fmt.Sprintf("已触发自动卸载 %s", targetDesc),
		}, nil
	}
}
