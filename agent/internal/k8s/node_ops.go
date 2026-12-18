package k8s

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strings"

	"arkade/protocol/envelope"
)

const mirrorPodAnnotationKey = "kubernetes.io/config.mirror"

// CordonNode 切换集群节点的不可调度标记（spec.unschedulable）。
func (c *Client) CordonNode(ctx context.Context, req envelope.K8sNodeCordonPayload) (envelope.K8sActionResult, error) {
	name := strings.TrimSpace(req.Name)
	if name == "" {
		return envelope.K8sActionResult{}, fmt.Errorf("%w: 节点名称不能为空", ErrBadRequest)
	}
	path := "/api/v1/nodes/" + url.PathEscape(name)
	patch := map[string]any{
		"spec": map[string]any{
			"unschedulable": req.Unschedulable,
		},
	}
	if err := c.patchJSON(ctx, path, contentTypeMergePatch, patch, nil); err != nil {
		return envelope.K8sActionResult{}, err
	}
	msg := fmt.Sprintf("节点 %s 已恢复调度", name)
	if req.Unschedulable {
		msg = fmt.Sprintf("节点 %s 已暂停调度（不再接收新 Pod）", name)
	}
	return envelope.K8sActionResult{OK: true, Message: msg}, nil
}

// DrainNode 执行节点排空维护：先暂停调度，再通过 Eviction API 优雅驱逐该节点上的托管业务 Pod。
// 自动跳过 DaemonSet Pod、静态镜像 Pod（mirror pod）以及已终止（Succeeded/Failed）的 Pod，
// 避免误伤系统核心守护进程。
func (c *Client) DrainNode(ctx context.Context, req envelope.K8sNodeDrainPayload) (envelope.K8sNodeDrainResult, error) {
	name := strings.TrimSpace(req.Name)
	if name == "" {
		return envelope.K8sNodeDrainResult{}, fmt.Errorf("%w: 节点名称不能为空", ErrBadRequest)
	}
	if _, err := c.CordonNode(ctx, envelope.K8sNodeCordonPayload{Name: name, Unschedulable: true}); err != nil {
		return envelope.K8sNodeDrainResult{}, err
	}

	// 按 spec.nodeName 精确列出该节点上的所有 Pod。
	path := "/api/v1/pods?fieldSelector=" + url.QueryEscape("spec.nodeName="+name)
	var list struct {
		Items []struct {
			Metadata struct {
				Namespace       string            `json:"namespace"`
				Name            string            `json:"name"`
				Annotations     map[string]string `json:"annotations"`
				OwnerReferences []struct {
					Kind string `json:"kind"`
				} `json:"ownerReferences"`
			} `json:"metadata"`
			Status struct {
				Phase string `json:"phase"`
			} `json:"status"`
		} `json:"items"`
	}
	if err := c.getJSON(ctx, path, &list); err != nil {
		return envelope.K8sNodeDrainResult{}, err
	}

	evicted := 0
	skipped := 0
	for _, pod := range list.Items {
		if pod.Status.Phase == "Succeeded" || pod.Status.Phase == "Failed" {
			skipped++
			continue
		}
		if _, isMirror := pod.Metadata.Annotations[mirrorPodAnnotationKey]; isMirror {
			skipped++
			continue
		}
		isDaemonSet := false
		for _, owner := range pod.Metadata.OwnerReferences {
			if owner.Kind == "DaemonSet" {
				isDaemonSet = true
				break
			}
		}
		if isDaemonSet {
			skipped++
			continue
		}
		if err := c.evictPod(ctx, pod.Metadata.Namespace, pod.Metadata.Name, req.GracePeriodSec); err != nil {
			if errors.Is(err, ErrNotFound) {
				continue
			}
			return envelope.K8sNodeDrainResult{Evicted: evicted, Skipped: skipped},
				fmt.Errorf("驱逐 Pod %s/%s 失败（已成功驱逐 %d 个）: %w", pod.Metadata.Namespace, pod.Metadata.Name, evicted, err)
		}
		evicted++
	}

	msg := fmt.Sprintf("节点 %s 已暂停调度，共驱逐 %d 个业务 Pod（自动跳过 %d 个 DaemonSet/静态/已结束 Pod）", name, evicted, skipped)
	return envelope.K8sNodeDrainResult{
		OK:      true,
		Evicted: evicted,
		Skipped: skipped,
		Message: msg,
	}, nil
}

func (c *Client) evictPod(ctx context.Context, namespace, podName string, gracePeriodSec int) error {
	eviction := map[string]any{
		"apiVersion": "policy/v1",
		"kind":       "Eviction",
		"metadata": map[string]any{
			"name":      podName,
			"namespace": namespace,
		},
	}
	if gracePeriodSec >= 0 {
		gp := gracePeriodSec
		if gp == 0 {
			gp = 30
		}
		eviction["deleteOptions"] = map[string]any{
			"gracePeriodSeconds": gp,
		}
	}
	raw, err := json.Marshal(eviction)
	if err != nil {
		return err
	}
	evictPath := fmt.Sprintf("/api/v1/namespaces/%s/pods/%s/eviction", url.PathEscape(namespace), url.PathEscape(podName))
	_, err = c.doRaw(ctx, http.MethodPost, evictPath, "application/json", "application/json", raw)
	return err
}

// DeleteNode 从集群中移除指定节点对象（不会关闭宿主机，仅解除集群纳管记录）。
func (c *Client) DeleteNode(ctx context.Context, ref envelope.K8sNodeRef) (envelope.K8sActionResult, error) {
	name := strings.TrimSpace(ref.Name)
	if name == "" {
		return envelope.K8sActionResult{}, fmt.Errorf("%w: 节点名称不能为空", ErrBadRequest)
	}
	if err := c.deleteJSON(ctx, "/api/v1/nodes/"+url.PathEscape(name)); err != nil {
		return envelope.K8sActionResult{}, err
	}
	return envelope.K8sActionResult{OK: true, Message: fmt.Sprintf("已从集群移除节点 %s", name)}, nil
}

// UpdateNodeLabels 增量更新或删除节点标签（值为 nil 表示移除对应标签键）。
func (c *Client) UpdateNodeLabels(ctx context.Context, req envelope.K8sNodeLabelsPayload) (envelope.K8sActionResult, error) {
	name := strings.TrimSpace(req.Name)
	if name == "" {
		return envelope.K8sActionResult{}, fmt.Errorf("%w: 节点名称不能为空", ErrBadRequest)
	}
	if len(req.Labels) == 0 {
		return envelope.K8sActionResult{}, fmt.Errorf("%w: 标签变更不能为空", ErrBadRequest)
	}
	labelsPatch := make(map[string]any, len(req.Labels))
	for rawKey, val := range req.Labels {
		key := strings.TrimSpace(rawKey)
		if key == "" {
			return envelope.K8sActionResult{}, fmt.Errorf("%w: 标签键不能为空", ErrBadRequest)
		}
		if val == nil {
			labelsPatch[key] = nil
		} else {
			labelsPatch[key] = strings.TrimSpace(*val)
		}
	}
	path := "/api/v1/nodes/" + url.PathEscape(name)
	patch := map[string]any{
		"metadata": map[string]any{
			"labels": labelsPatch,
		},
	}
	if err := c.patchJSON(ctx, path, contentTypeMergePatch, patch, nil); err != nil {
		return envelope.K8sActionResult{}, err
	}
	return envelope.K8sActionResult{OK: true, Message: fmt.Sprintf("节点 %s 标签已更新", name)}, nil
}
