package agents

import (
	"context"
	"fmt"
	"strings"
	"time"

	api "arkade/hub/api/agents/v1"
	"arkade/hub/internal/agentlink"
	"arkade/protocol/envelope"
	"gopkg.in/yaml.v3"
)

const (
	defaultK8sAgentNamespace = "arkade-system"
	defaultK8sAgentWorkload  = "arkade-agent"
	k8sTrackTTL              = 30 * time.Minute
)

type k8sSelfUpdateTrack struct {
	Namespace string
	Kind      string
	Name      string
	StartedAt int64
}

func k8sTrackKey(agentID, requestID string) string {
	return agentID + ":" + requestID
}

func (c *Controller) recordK8sSelfUpdate(agentID, requestID, namespace, service string) {
	ns := strings.TrimSpace(namespace)
	if ns == "" {
		ns = defaultK8sAgentNamespace
	}
	kind, name := parseK8sServiceRef(service)
	now := time.Now().Unix()
	cutoff := now - int64(k8sTrackTTL.Seconds())

	c.k8sTrackMu.Lock()
	defer c.k8sTrackMu.Unlock()
	if c.k8sTracks == nil {
		c.k8sTracks = make(map[string]k8sSelfUpdateTrack)
	}
	for k, v := range c.k8sTracks {
		if v.StartedAt < cutoff {
			delete(c.k8sTracks, k)
		}
	}
	c.k8sTracks[k8sTrackKey(agentID, requestID)] = k8sSelfUpdateTrack{
		Namespace: ns,
		Kind:      kind,
		Name:      name,
		StartedAt: now,
	}
}

func (c *Controller) getK8sSelfUpdate(agentID, requestID string) (k8sSelfUpdateTrack, bool) {
	c.k8sTrackMu.Lock()
	defer c.k8sTrackMu.Unlock()
	if c.k8sTracks == nil {
		return k8sSelfUpdateTrack{}, false
	}
	t, ok := c.k8sTracks[k8sTrackKey(agentID, requestID)]
	return t, ok
}

func parseK8sServiceRef(service string) (kind, name string) {
	s := strings.TrimSpace(service)
	if idx := strings.Index(s, "/"); idx > 0 && idx < len(s)-1 {
		return s[:idx], s[idx+1:]
	}
	if s != "" {
		return "Deployment", s
	}
	return "Deployment", defaultK8sAgentWorkload
}

// selfUpdateLegacyK8sAgent 兼容尚未注册 self.update 的旧版 K8s/K3s Agent（0.27.x / 0.28.0）：
// 复用已有的 k8s.workload.get / k8s.workload.list / k8s.workload.restart 能力定位并触发滚动更新，
// 让集群无需手工执行 kubectl rollout restart 即可直接通过 Hub 升级到新版 Agent。
func (c *Controller) selfUpdateLegacyK8sAgent(ctx context.Context, agentID string) (envelope.SelfUpdateResult, *agentlink.ConnError) {
	ops := agentlink.NewOps(c.d.Registry)
	ref, detail, blocker, cerr := c.findLegacyK8sAgentWorkload(ctx, ops, agentID)
	if cerr != nil {
		return envelope.SelfUpdateResult{}, cerr
	}
	if blocker != "" {
		return envelope.SelfUpdateResult{Blockers: []string{blocker}}, nil
	}

	image, pullPolicy := extractK8sWorkloadAgentImage(detail)
	serviceRef := ref.Kind + "/" + ref.Name
	if reason := envelope.CheckK8sSelfUpdateImage(image, pullPolicy); reason != "" {
		return envelope.SelfUpdateResult{
			Blockers:     []string{reason},
			Project:      ref.Namespace,
			Service:      serviceRef,
			CurrentImage: image,
		}, nil
	}

	if _, rerr := ops.K8sRestartWorkload(ctx, agentID, ref); rerr != nil {
		return envelope.SelfUpdateResult{}, rerr
	}
	return envelope.SelfUpdateResult{
		Accepted:     true,
		Project:      ref.Namespace,
		Service:      serviceRef,
		CurrentImage: image,
		Message:      fmt.Sprintf("已通过滚动重启 %s/%s（%s）触发升级：集群将拉取最新镜像并替换 Agent Pod", ref.Kind, ref.Name, ref.Namespace),
	}, nil
}

func (c *Controller) findLegacyK8sAgentWorkload(
	ctx context.Context,
	ops *agentlink.Ops,
	agentID string,
) (envelope.K8sWorkloadRef, envelope.K8sWorkloadDetail, string, *agentlink.ConnError) {
	defaultRef := envelope.K8sWorkloadRef{
		Kind:      "Deployment",
		Namespace: defaultK8sAgentNamespace,
		Name:      defaultK8sAgentWorkload,
	}
	detail, cerr := ops.K8sGetWorkload(ctx, agentID, defaultRef)
	if cerr == nil {
		return defaultRef, detail, "", nil
	}
	if cerr.Code != envelope.CodeNotFound {
		return envelope.K8sWorkloadRef{}, envelope.K8sWorkloadDetail{}, "", cerr
	}

	// 默认路径不存在时，搜索集群中唯一使用 arkade-agent 镜像的托管工作负载。
	list, lerr := ops.K8sListWorkloads(ctx, agentID, "")
	if lerr != nil {
		return envelope.K8sWorkloadRef{}, envelope.K8sWorkloadDetail{}, "", lerr
	}
	var matches []envelope.K8sWorkloadSummary
	for _, w := range list.Workloads {
		for _, img := range w.Images {
			if strings.Contains(strings.ToLower(img), "arkade-agent") {
				matches = append(matches, w)
				break
			}
		}
	}
	if len(matches) == 0 {
		return envelope.K8sWorkloadRef{}, envelope.K8sWorkloadDetail{},
			"未在集群中找到 Arkade Agent 托管工作负载（默认 arkade-system/arkade-agent），请手动升级或确认部署方式", nil
	}
	if len(matches) > 1 {
		return envelope.K8sWorkloadRef{}, envelope.K8sWorkloadDetail{},
			fmt.Sprintf("集群中检测到 %d 个 arkade-agent 工作负载且旧版 Agent 无法自报身份，请在工作负载页手动重启对应工作负载升级", len(matches)), nil
	}
	ref := envelope.K8sWorkloadRef{
		Kind:      matches[0].Kind,
		Namespace: matches[0].Namespace,
		Name:      matches[0].Name,
	}
	detail, cerr = ops.K8sGetWorkload(ctx, agentID, ref)
	if cerr != nil {
		return envelope.K8sWorkloadRef{}, envelope.K8sWorkloadDetail{}, "", cerr
	}
	return ref, detail, "", nil
}

func extractK8sWorkloadAgentImage(detail envelope.K8sWorkloadDetail) (image, pullPolicy string) {
	var doc struct {
		Spec struct {
			Template struct {
				Spec struct {
					Containers []struct {
						Name            string `yaml:"name"`
						Image           string `yaml:"image"`
						ImagePullPolicy string `yaml:"imagePullPolicy"`
					} `yaml:"containers"`
				} `yaml:"spec"`
			} `yaml:"template"`
		} `yaml:"spec"`
	}
	if strings.TrimSpace(detail.YAML) != "" && yaml.Unmarshal([]byte(detail.YAML), &doc) == nil && len(doc.Spec.Template.Spec.Containers) > 0 {
		ctr := doc.Spec.Template.Spec.Containers[0]
		for _, cand := range doc.Spec.Template.Spec.Containers {
			if cand.Name == "agent" || strings.Contains(strings.ToLower(cand.Image), "arkade-agent") {
				ctr = cand
				break
			}
		}
		return strings.TrimSpace(ctr.Image), strings.TrimSpace(ctr.ImagePullPolicy)
	}
	if len(detail.Containers) > 0 {
		ctr := detail.Containers[0]
		for _, cand := range detail.Containers {
			if cand.Name == "agent" || strings.Contains(strings.ToLower(cand.Image), "arkade-agent") {
				ctr = cand
				break
			}
		}
		return strings.TrimSpace(ctr.Image), ""
	}
	if len(detail.Images) > 0 {
		return strings.TrimSpace(detail.Images[0]), ""
	}
	return "", ""
}

// k8sSelfUpdateStatus 检查 K8s/K3s Agent 滚动更新期间新 Pod 的状态。
// 新旧连接切换时查询可能短暂失败，一律归类为 pending 不误报；
// 一旦发现新 Pod 拉镜像或启动报错，立即返回 failed 与中文诊断。
func (c *Controller) k8sSelfUpdateStatus(ctx context.Context, agentID, requestID string) *api.SelfUpdateStatusRes {
	track, hasTrack := c.getK8sSelfUpdate(agentID, requestID)
	ns := track.Namespace
	if ns == "" {
		ns = defaultK8sAgentNamespace
	}
	wlName := track.Name
	if wlName == "" {
		wlName = defaultK8sAgentWorkload
	}

	ops := agentlink.NewOps(c.d.Registry)
	pods, cerr := ops.K8sListPods(ctx, agentID, ns)
	if cerr != nil {
		return &api.SelfUpdateStatusRes{State: "pending"}
	}

	prefix := wlName + "-"
	sawNewPod := false
	for _, pod := range pods.Pods {
		if pod.Name != wlName && !strings.HasPrefix(pod.Name, prefix) {
			continue
		}
		if hasTrack && track.StartedAt > 0 && pod.CreatedAt > 0 && pod.CreatedAt < track.StartedAt-15 {
			continue
		}
		sawNewPod = true
		if msg := classifyK8sPodUpdateFailure(pod); msg != "" {
			return &api.SelfUpdateStatusRes{State: "failed", Message: msg}
		}
	}
	if sawNewPod {
		return &api.SelfUpdateStatusRes{State: "running"}
	}
	return &api.SelfUpdateStatusRes{State: "pending"}
}

func classifyK8sPodUpdateFailure(pod envelope.K8sPodSummary) string {
	for _, ctr := range pod.Containers {
		if ctr.State != "waiting" {
			continue
		}
		switch ctr.Reason {
		case "ImagePullBackOff", "ErrImagePull", "InvalidImageName":
			return fmt.Sprintf("Kubernetes 节点拉取新镜像失败（%s），旧 Agent 仍保持运行，请检查集群镜像源或网络", ctr.Reason)
		case "CreateContainerConfigError", "CreateContainerError":
			return fmt.Sprintf("新 Agent Pod 创建失败（%s），请查看工作负载事件", ctr.Reason)
		case "CrashLoopBackOff":
			return "新 Agent Pod 启动后持续崩溃（CrashLoopBackOff），请查看 Pod 日志"
		}
	}
	switch pod.Status {
	case "ImagePullBackOff", "ErrImagePull", "InvalidImageName":
		return fmt.Sprintf("Kubernetes 节点拉取新镜像失败（%s），旧 Agent 仍保持运行，请检查集群镜像源或网络", pod.Status)
	case "CrashLoopBackOff":
		return "新 Agent Pod 启动后持续崩溃（CrashLoopBackOff），请查看 Pod 日志"
	}
	return ""
}
