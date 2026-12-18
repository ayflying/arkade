package runtime

import (
	"context"
	"strings"

	"arkade/agent/internal/k8s"
)

// KubernetesRuntime 是运行时可选能力：暴露底层原生 K8s/K3s 客户端。
// 处理器层据此判断是否注册 k8s.* 方法，Docker/Podman 实现无需感知。
type KubernetesRuntime interface {
	K8sClient() *k8s.Client
}

type k8sRuntime struct {
	client *k8s.Client
	info   Info
}

var (
	_ Runtime           = (*k8sRuntime)(nil)
	_ KubernetesRuntime = (*k8sRuntime)(nil)
)

// newKubernetesRuntime 加载 K8s 配置、探测 /version 并构造 KubernetesRuntime。
func newKubernetesRuntime(ctx context.Context, kubeconfigPath string) (Runtime, error) {
	cfg, err := k8s.LoadConfig(kubeconfigPath)
	if err != nil {
		return nil, err
	}
	client, err := k8s.NewClient(cfg)
	if err != nil {
		return nil, err
	}
	ver, err := client.ProbeVersion(ctx)
	if err != nil {
		return nil, err
	}
	apiVer := strings.TrimSpace(ver.Major + "." + ver.Minor)
	if apiVer == "." {
		apiVer = ""
	}
	return &k8sRuntime{
		client: client,
		info: Info{
			Kind:     KindKubernetes,
			Version:  ver.GitVersion,
			APIVer:   apiVer,
			Endpoint: client.Endpoint(),
		},
	}, nil
}

func (k *k8sRuntime) K8sClient() *k8s.Client { return k.client }

func (k *k8sRuntime) Info(_ context.Context) (Info, error) { return k.info, nil }

// List 把集群内 Pod 列表映射为精简的 Container 视图，使 Agent 心跳摘要
// （container_total / container_running / runtime_ok）与概览统计天然兼容 K8s 集群。
func (k *k8sRuntime) List(ctx context.Context, _ bool) ([]Container, error) {
	res, err := k.client.ListPods(ctx, "")
	if err != nil {
		return nil, err
	}
	out := make([]Container, 0, len(res.Pods))
	for _, p := range res.Pods {
		state := strings.ToLower(p.Phase)
		if state == "" {
			state = "unknown"
		}
		img := ""
		if len(p.Containers) > 0 {
			img = p.Containers[0].Image
		}
		out = append(out, Container{
			ID:          p.Namespace + "/" + p.Name,
			Name:        p.Name,
			Image:       img,
			State:       state,
			Status:      p.Status,
			CreatedUnix: p.CreatedAt,
		})
	}
	return out, nil
}

// 以下为 Docker/Podman 专属方法：Kubernetes 模式走独立 k8s.* 协议域，此处明确返回不支持。
func (k *k8sRuntime) Start(_ context.Context, _ string) error                  { return ErrUnsupported }
func (k *k8sRuntime) Stop(_ context.Context, _ string, _ bool) error           { return ErrUnsupported }
func (k *k8sRuntime) Restart(_ context.Context, _ string) error                { return ErrUnsupported }
func (k *k8sRuntime) RemoveContainer(_ context.Context, _ string, _, _ bool) error {
	return ErrUnsupported
}
func (k *k8sRuntime) Logs(_ context.Context, _ string, _ LogOptions) (LogResult, error) {
	return LogResult{}, ErrUnsupported
}
func (k *k8sRuntime) ListImages(_ context.Context) ([]Image, error)     { return nil, nil }
func (k *k8sRuntime) RemoveImage(_ context.Context, _ string, _ bool) error { return ErrUnsupported }
func (k *k8sRuntime) ListNetworks(_ context.Context) ([]Network, error) { return nil, nil }
func (k *k8sRuntime) RemoveNetwork(_ context.Context, _ string) error   { return ErrUnsupported }
func (k *k8sRuntime) ListVolumes(_ context.Context) ([]Volume, error)   { return nil, nil }
func (k *k8sRuntime) RemoveVolume(_ context.Context, _ string) error    { return ErrUnsupported }
