package k8s

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"os"
	"strings"
	"time"

	"arkade/protocol/envelope"
)

const (
	serviceAccountNamespaceFile = "/var/run/secrets/kubernetes.io/serviceaccount/namespace"
	selfUpdateAnnotationKey     = "arkade.io/self-update-request-id"
)

// SelfIdentity 描述当前运行在集群内的 Agent Pod 身份，供测试注入替代宿主环境读取。
type SelfIdentity struct {
	Namespace string
	PodName   string
}

// SelfUpdateWorkload 描述定位到的 Agent 托管工作负载及其目标容器信息。
type SelfUpdateWorkload struct {
	Kind            string
	Namespace       string
	Name            string
	Container       string
	Image           string
	ImagePullPolicy string
}

// SelfUpdate 定位集群内当前 Agent Pod 所属的工作负载（Deployment / StatefulSet / DaemonSet），
// 校验镜像标签与拉取策略，并在非探测模式下通过写入重启与请求 ID 注解触发滚动更新。
func (c *Client) SelfUpdate(ctx context.Context, req envelope.SelfUpdatePayload) (envelope.SelfUpdateResult, error) {
	return c.selfUpdateWithIdentity(ctx, req, detectSelfIdentity())
}

func (c *Client) selfUpdateWithIdentity(ctx context.Context, req envelope.SelfUpdatePayload, id SelfIdentity) (envelope.SelfUpdateResult, error) {
	if id.Namespace == "" || id.PodName == "" {
		return envelope.SelfUpdateResult{
			Blockers: []string{"当前 Kubernetes Agent 非集群内 Pod 部署（未检测到 Pod 命名空间或名称），无法自动滚动更新，请手动升级进程或容器"},
		}, nil
	}

	target, blocker, err := c.resolveSelfWorkload(ctx, id)
	if err != nil {
		return envelope.SelfUpdateResult{}, err
	}
	if blocker != "" {
		return envelope.SelfUpdateResult{Blockers: []string{blocker}}, nil
	}

	serviceRef := target.Kind + "/" + target.Name
	if req.Probe {
		return envelope.SelfUpdateResult{
			Project:      target.Namespace,
			Service:      serviceRef,
			CurrentImage: target.Image,
		}, nil
	}

	if reason := CheckK8sSelfUpdateImage(target.Image, target.ImagePullPolicy); reason != "" {
		return envelope.SelfUpdateResult{
			Blockers:     []string{reason},
			Project:      target.Namespace,
			Service:      serviceRef,
			CurrentImage: target.Image,
		}, nil
	}

	if err := c.triggerSelfUpdateRollout(ctx, target, strings.TrimSpace(req.RequestID)); err != nil {
		return envelope.SelfUpdateResult{}, err
	}

	return envelope.SelfUpdateResult{
		Accepted:     true,
		Project:      target.Namespace,
		Service:      serviceRef,
		CurrentImage: target.Image,
		Message:      fmt.Sprintf("已触发 %s/%s 滚动更新：集群将拉取最新镜像并替换 Agent Pod，连接会短暂中断", target.Kind, target.Name),
	}, nil
}

func detectSelfIdentity() SelfIdentity {
	ns := strings.TrimSpace(os.Getenv("POD_NAMESPACE"))
	if ns == "" {
		if raw, err := os.ReadFile(serviceAccountNamespaceFile); err == nil {
			ns = strings.TrimSpace(string(raw))
		}
	}
	pod := strings.TrimSpace(os.Getenv("POD_NAME"))
	if pod == "" {
		if host, err := os.Hostname(); err == nil {
			pod = strings.TrimSpace(host)
		}
	}
	return SelfIdentity{Namespace: ns, PodName: pod}
}

func (c *Client) resolveSelfWorkload(ctx context.Context, id SelfIdentity) (SelfUpdateWorkload, string, error) {
	var pod struct {
		Metadata struct {
			OwnerReferences []struct {
				Kind       string `json:"kind"`
				Name       string `json:"name"`
				Controller *bool  `json:"controller"`
			} `json:"ownerReferences"`
		} `json:"metadata"`
		Spec struct {
			Containers []struct {
				Name            string `json:"name"`
				Image           string `json:"image"`
				ImagePullPolicy string `json:"imagePullPolicy"`
			} `json:"containers"`
		} `json:"spec"`
	}
	podPath := fmt.Sprintf("/api/v1/namespaces/%s/pods/%s", url.PathEscape(id.Namespace), url.PathEscape(id.PodName))
	if err := c.getJSON(ctx, podPath, &pod); err != nil {
		if errors.Is(err, ErrNotFound) {
			return SelfUpdateWorkload{}, fmt.Sprintf("未在集群命名空间 %s 找到当前 Agent Pod（%s），非集群内托管部署无法自动滚动更新", id.Namespace, id.PodName), nil
		}
		return SelfUpdateWorkload{}, "", err
	}

	ownerKind, ownerName := pickControllerOwner(pod.Metadata.OwnerReferences)
	switch ownerKind {
	case "ReplicaSet":
		var rs struct {
			Metadata struct {
				OwnerReferences []struct {
					Kind       string `json:"kind"`
					Name       string `json:"name"`
					Controller *bool  `json:"controller"`
				} `json:"ownerReferences"`
			} `json:"metadata"`
		}
		rsPath := fmt.Sprintf("/apis/apps/v1/namespaces/%s/replicasets/%s", url.PathEscape(id.Namespace), url.PathEscape(ownerName))
		if err := c.getJSON(ctx, rsPath, &rs); err != nil {
			return SelfUpdateWorkload{}, "", err
		}
		depKind, depName := pickControllerOwner(rs.Metadata.OwnerReferences)
		if depKind != "Deployment" || depName == "" {
			return SelfUpdateWorkload{}, "当前 Agent ReplicaSet 未归属 Deployment，无法自动滚动更新", nil
		}
		ownerKind, ownerName = depKind, depName
	case "StatefulSet", "DaemonSet":
		// 直接由 StatefulSet 或 DaemonSet 托管
	default:
		return SelfUpdateWorkload{}, "当前 Agent Pod 未由 Deployment、StatefulSet 或 DaemonSet 托管，无法自动滚动更新", nil
	}

	kind, resource, err := normalizeWorkloadKind(ownerKind)
	if err != nil {
		return SelfUpdateWorkload{}, "当前 Agent 所属工作负载类型不支持自动滚动更新", nil
	}

	var workload struct {
		Spec struct {
			Template struct {
				Spec struct {
					Containers []struct {
						Name            string `json:"name"`
						Image           string `json:"image"`
						ImagePullPolicy string `json:"imagePullPolicy"`
					} `json:"containers"`
				} `json:"spec"`
			} `json:"template"`
		} `json:"spec"`
	}
	wlPath := fmt.Sprintf("/apis/apps/v1/namespaces/%s/%s/%s", url.PathEscape(id.Namespace), resource, url.PathEscape(ownerName))
	if err := c.getJSON(ctx, wlPath, &workload); err != nil {
		return SelfUpdateWorkload{}, "", err
	}
	if len(workload.Spec.Template.Spec.Containers) == 0 {
		return SelfUpdateWorkload{}, "当前 Agent 所属工作负载未定义容器，无法自动滚动更新", nil
	}

	ctr := workload.Spec.Template.Spec.Containers[0]
	for _, candidate := range workload.Spec.Template.Spec.Containers {
		if candidate.Name == "agent" || strings.Contains(strings.ToLower(candidate.Image), "arkade-agent") {
			ctr = candidate
			break
		}
	}

	return SelfUpdateWorkload{
		Kind:            kind,
		Namespace:       id.Namespace,
		Name:            ownerName,
		Container:       ctr.Name,
		Image:           strings.TrimSpace(ctr.Image),
		ImagePullPolicy: strings.TrimSpace(ctr.ImagePullPolicy),
	}, "", nil
}

func pickControllerOwner(refs []struct {
	Kind       string `json:"kind"`
	Name       string `json:"name"`
	Controller *bool  `json:"controller"`
}) (string, string) {
	for _, ref := range refs {
		if ref.Controller != nil && *ref.Controller && ref.Kind != "" && ref.Name != "" {
			return ref.Kind, ref.Name
		}
	}
	for _, ref := range refs {
		if ref.Kind != "" && ref.Name != "" {
			return ref.Kind, ref.Name
		}
	}
	return "", ""
}

func (c *Client) triggerSelfUpdateRollout(ctx context.Context, target SelfUpdateWorkload, requestID string) error {
	_, resource, err := normalizeWorkloadKind(target.Kind)
	if err != nil {
		return err
	}
	annotations := map[string]string{
		"kubectl.kubernetes.io/restartedAt": time.Now().UTC().Format(time.RFC3339),
	}
	if requestID != "" {
		annotations[selfUpdateAnnotationKey] = requestID
	}
	path := fmt.Sprintf("/apis/apps/v1/namespaces/%s/%s/%s",
		url.PathEscape(target.Namespace), resource, url.PathEscape(target.Name))
	patch := map[string]any{
		"spec": map[string]any{
			"template": map[string]any{
				"metadata": map[string]any{
					"annotations": annotations,
				},
			},
		},
	}
	return c.patchJSON(ctx, path, contentTypeStrategicMerge, patch, nil)
}

// CheckK8sSelfUpdateImage 复用协议层统一的 K8s 自更新镜像与拉取策略校验。
func CheckK8sSelfUpdateImage(image, pullPolicy string) string {
	return envelope.CheckK8sSelfUpdateImage(image, pullPolicy)
}
