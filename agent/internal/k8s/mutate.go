package k8s

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"

	"arkade/protocol/envelope"
	"gopkg.in/yaml.v3"
)

const (
	contentTypeStrategicMerge = "application/strategic-merge-patch+json"
	contentTypeMergePatch     = "application/merge-patch+json"
	contentTypeApplyYAML      = "application/apply-patch+yaml"
)

// ScaleWorkload 修改 Deployment 或 StatefulSet 的期望副本数。
func (c *Client) ScaleWorkload(ctx context.Context, req envelope.K8sWorkloadScalePayload) (envelope.K8sActionResult, error) {
	kind, resource, err := normalizeWorkloadKind(req.Kind)
	if err != nil {
		return envelope.K8sActionResult{}, err
	}
	if kind == "DaemonSet" {
		return envelope.K8sActionResult{}, fmt.Errorf("%w: DaemonSet 每个节点自动调度 1 个副本，不支持手动扩缩容", ErrBadRequest)
	}
	if req.Replicas < 0 || req.Replicas > 500 {
		return envelope.K8sActionResult{}, fmt.Errorf("%w: 副本数必须在 0 到 500 之间", ErrBadRequest)
	}
	path := fmt.Sprintf("/apis/apps/v1/namespaces/%s/%s/%s/scale",
		url.PathEscape(req.Namespace), resource, url.PathEscape(req.Name))
	patch := map[string]any{"spec": map[string]any{"replicas": req.Replicas}}
	if err := c.patchJSON(ctx, path, contentTypeMergePatch, patch, nil); err != nil {
		return envelope.K8sActionResult{}, err
	}
	return envelope.K8sActionResult{OK: true, Message: fmt.Sprintf("%s/%s 副本数已调整为 %d", kind, req.Name, req.Replicas)}, nil
}

// RestartWorkload 通过写入 restartedAt 注解触发 Deployment / StatefulSet / DaemonSet 滚动重启。
func (c *Client) RestartWorkload(ctx context.Context, ref envelope.K8sWorkloadRef) (envelope.K8sActionResult, error) {
	kind, resource, err := normalizeWorkloadKind(ref.Kind)
	if err != nil {
		return envelope.K8sActionResult{}, err
	}
	path := fmt.Sprintf("/apis/apps/v1/namespaces/%s/%s/%s",
		url.PathEscape(ref.Namespace), resource, url.PathEscape(ref.Name))
	patch := map[string]any{
		"spec": map[string]any{
			"template": map[string]any{
				"metadata": map[string]any{
					"annotations": map[string]string{
						"kubectl.kubernetes.io/restartedAt": time.Now().UTC().Format(time.RFC3339),
					},
				},
			},
		},
	}
	if err := c.patchJSON(ctx, path, contentTypeStrategicMerge, patch, nil); err != nil {
		return envelope.K8sActionResult{}, err
	}
	return envelope.K8sActionResult{OK: true, Message: fmt.Sprintf("已触发 %s/%s 滚动重启", kind, ref.Name)}, nil
}

// SetWorkloadImage 更新工作负载中指定容器（留空则更新第一个容器）的镜像引用。
func (c *Client) SetWorkloadImage(ctx context.Context, req envelope.K8sWorkloadSetImagePayload) (envelope.K8sActionResult, error) {
	kind, resource, err := normalizeWorkloadKind(req.Kind)
	if err != nil {
		return envelope.K8sActionResult{}, err
	}
	image := strings.TrimSpace(req.Image)
	if image == "" {
		return envelope.K8sActionResult{}, fmt.Errorf("%w: 新镜像地址不能为空", ErrBadRequest)
	}
	container := strings.TrimSpace(req.Container)
	if container == "" {
		detail, gerr := c.GetWorkload(ctx, envelope.K8sWorkloadRef{Kind: kind, Namespace: req.Namespace, Name: req.Name})
		if gerr != nil {
			return envelope.K8sActionResult{}, gerr
		}
		if len(detail.Containers) == 0 {
			return envelope.K8sActionResult{}, fmt.Errorf("%w: 目标工作负载未定义容器", ErrBadRequest)
		}
		container = detail.Containers[0].Name
	}
	path := fmt.Sprintf("/apis/apps/v1/namespaces/%s/%s/%s",
		url.PathEscape(req.Namespace), resource, url.PathEscape(req.Name))
	patch := map[string]any{
		"spec": map[string]any{
			"template": map[string]any{
				"spec": map[string]any{
					"containers": []map[string]string{
						{"name": container, "image": image},
					},
				},
			},
		},
	}
	if err := c.patchJSON(ctx, path, contentTypeStrategicMerge, patch, nil); err != nil {
		return envelope.K8sActionResult{}, err
	}
	return envelope.K8sActionResult{OK: true, Message: fmt.Sprintf("已更新 %s/%s 容器 %s 镜像为 %s", kind, req.Name, container, image)}, nil
}

// DeletePod 删除指定 Pod（托管 Pod 会由控制器自动重建）。
func (c *Client) DeletePod(ctx context.Context, ref envelope.K8sPodRef) (envelope.K8sActionResult, error) {
	path := fmt.Sprintf("/api/v1/namespaces/%s/pods/%s", url.PathEscape(ref.Namespace), url.PathEscape(ref.Name))
	if err := c.deleteJSON(ctx, path); err != nil {
		return envelope.K8sActionResult{}, err
	}
	return envelope.K8sActionResult{OK: true, Message: "已删除 Pod " + ref.Name}, nil
}

// ApplyYAML 使用 Kubernetes Server-Side Apply 逐条应用多文档 YAML 清单。
//
// 当 StackName 非空时，会为每个对象的 metadata.labels（以及工作负载 Pod 模板标签）
// 自动注入 arkade.io/stack=<StackName>，便于界面按编排维度归类展示关联资源与 Pod。
func (c *Client) ApplyYAML(ctx context.Context, req envelope.K8sApplyPayload) (envelope.K8sApplyResult, error) {
	docs, err := parseMultiDocYAML(req.Content)
	if err != nil {
		return envelope.K8sApplyResult{}, fmt.Errorf("%w: YAML 解析失败: %v", ErrBadRequest, err)
	}
	if len(docs) == 0 {
		return envelope.K8sApplyResult{}, fmt.Errorf("%w: YAML 清单中未包含任何 Kubernetes 资源对象", ErrBadRequest)
	}
	defaultNS := strings.TrimSpace(req.Namespace)
	if defaultNS == "" {
		defaultNS = "default"
	}
	stackName := strings.TrimSpace(req.StackName)

	applied := make([]envelope.K8sAppliedResource, 0, len(docs))
	for _, doc := range docs {
		apiVersion, _ := doc["apiVersion"].(string)
		kind, _ := doc["kind"].(string)
		if apiVersion == "" || kind == "" {
			return envelope.K8sApplyResult{}, fmt.Errorf("%w: 清单对象缺少 apiVersion 或 kind", ErrBadRequest)
		}
		metaObj, _ := doc["metadata"].(map[string]any)
		if metaObj == nil {
			return envelope.K8sApplyResult{}, fmt.Errorf("%w: %s 缺少 metadata", ErrBadRequest, kind)
		}
		name, _ := metaObj["name"].(string)
		if strings.TrimSpace(name) == "" {
			return envelope.K8sApplyResult{}, fmt.Errorf("%w: %s 缺少 metadata.name", ErrBadRequest, kind)
		}

		resMeta, rerr := c.resolveResource(ctx, apiVersion, kind)
		if rerr != nil {
			return envelope.K8sApplyResult{}, rerr
		}
		ns, _ := metaObj["namespace"].(string)
		if resMeta.Namespaced {
			if strings.TrimSpace(ns) == "" {
				ns = defaultNS
				metaObj["namespace"] = ns
			}
		} else {
			ns = ""
			delete(metaObj, "namespace")
		}
		if stackName != "" {
			injectStackLabel(doc, metaObj, kind, stackName)
		}

		yamlBytes, merr := yaml.Marshal(doc)
		if merr != nil {
			return envelope.K8sApplyResult{}, merr
		}
		path := objectRESTPath(apiVersion, resMeta, ns, name) + "?fieldManager=arkade&force=true"
		if _, perr := c.doRaw(ctx, http.MethodPatch, path, contentTypeApplyYAML, "application/json", yamlBytes); perr != nil {
			return envelope.K8sApplyResult{}, fmt.Errorf("应用 %s/%s 失败: %w", kind, name, perr)
		}
		applied = append(applied, envelope.K8sAppliedResource{
			APIVersion: apiVersion,
			Kind:       kind,
			Namespace:  ns,
			Name:       name,
			Status:     "applied",
		})
	}
	return envelope.K8sApplyResult{Applied: applied}, nil
}

// ListStackResources 按 arkade.io/stack 标签查询集群中关联的工作负载、Pod 及常见资源。
func (c *Client) ListStackResources(ctx context.Context, req envelope.K8sStackQuery) (envelope.K8sStackResourcesResult, error) {
	stackName := strings.TrimSpace(req.StackName)
	if stackName == "" {
		return envelope.K8sStackResourcesResult{}, fmt.Errorf("%w: 编排名称不能为空", ErrBadRequest)
	}
	selector := StackLabelKey + "=" + stackName

	var workloads []envelope.K8sWorkloadSummary
	for _, k := range []struct{ kind, res string }{
		{"Deployment", "deployments"},
		{"StatefulSet", "statefulsets"},
		{"DaemonSet", "daemonsets"},
	} {
		items, err := c.listWorkloadKind(ctx, k.kind, k.res, req.Namespace, selector)
		if err == nil {
			workloads = append(workloads, items...)
		}
	}
	podsRes, _ := c.listPodsFiltered(ctx, req.Namespace, selector)
	// 无感接管只给工作负载本身打 arkade.io/stack 标签、不重启原 Pod；
	// 按工作负载 selector 补齐关联 Pod 并去重，确保接管后立即可见运行中的 Pod。
	seenPods := make(map[string]struct{}, len(podsRes.Pods))
	pods := make([]envelope.K8sPodSummary, 0, len(podsRes.Pods))
	for _, p := range podsRes.Pods {
		key := p.Namespace + "/" + p.Name
		if _, dup := seenPods[key]; !dup {
			seenPods[key] = struct{}{}
			pods = append(pods, p)
		}
	}
	for _, p := range c.listWorkloadPodsBySelector(ctx, workloads) {
		key := p.Namespace + "/" + p.Name
		if _, dup := seenPods[key]; !dup {
			seenPods[key] = struct{}{}
			pods = append(pods, p)
		}
	}

	var resources []envelope.K8sAppliedResource
	for _, w := range workloads {
		resources = append(resources, envelope.K8sAppliedResource{
			APIVersion: "apps/v1", Kind: w.Kind, Namespace: w.Namespace, Name: w.Name, Status: "active",
		})
	}
	// 补充 Service / Ingress / ConfigMap / Secret / PVC
	extraQueries := []struct {
		apiVersion string
		kind       string
		prefix     string
		resource   string
	}{
		{"v1", "Service", "/api/v1", "services"},
		{"networking.k8s.io/v1", "Ingress", "/apis/networking.k8s.io/v1", "ingresses"},
		{"v1", "ConfigMap", "/api/v1", "configmaps"},
		{"v1", "Secret", "/api/v1", "secrets"},
		{"v1", "PersistentVolumeClaim", "/api/v1", "persistentvolumeclaims"},
	}
	for _, q := range extraQueries {
		path := nsListPath(q.prefix, q.resource, req.Namespace) + "?labelSelector=" + url.QueryEscape(selector)
		var list struct {
			Items []struct {
				Metadata struct {
					Namespace string `json:"namespace"`
					Name      string `json:"name"`
				} `json:"metadata"`
			} `json:"items"`
		}
		if err := c.getJSON(ctx, path, &list); err != nil {
			continue
		}
		for _, it := range list.Items {
			resources = append(resources, envelope.K8sAppliedResource{
				APIVersion: q.apiVersion, Kind: q.kind, Namespace: it.Metadata.Namespace, Name: it.Metadata.Name, Status: "active",
			})
		}
	}

	return envelope.K8sStackResourcesResult{
		Resources: resources,
		Workloads: workloads,
		Pods:      pods,
	}, nil
}

// DeleteStackResources 卸载一个 Arkade K8s 编排关联的集群资源（优先按清单倒序删除，再清标签残留）。
func (c *Client) DeleteStackResources(ctx context.Context, req envelope.K8sStackQuery) (envelope.K8sStackDeleteResult, error) {
	defaultNS := strings.TrimSpace(req.Namespace)
	if defaultNS == "" {
		defaultNS = "default"
	}
	var deleted []envelope.K8sAppliedResource
	seen := map[string]struct{}{}

	deleteOne := func(apiVersion, kind, ns, name string) error {
		key := apiVersion + "/" + kind + "/" + ns + "/" + name
		if _, ok := seen[key]; ok {
			return nil
		}
		resMeta, err := c.resolveResource(ctx, apiVersion, kind)
		if err != nil {
			return err
		}
		if resMeta.Namespaced && ns == "" {
			ns = defaultNS
		}
		if !resMeta.Namespaced {
			ns = ""
		}
		err = c.deleteJSON(ctx, objectRESTPath(apiVersion, resMeta, ns, name))
		if err != nil && !errors.Is(err, ErrNotFound) {
			return err
		}
		seen[key] = struct{}{}
		if err == nil {
			deleted = append(deleted, envelope.K8sAppliedResource{
				APIVersion: apiVersion, Kind: kind, Namespace: ns, Name: name, Status: "deleted",
			})
		}
		return nil
	}

	// 1. 按当前 YAML 清单倒序删除（先删工作负载/Ingress，最后删 Namespace/ConfigMap）
	if strings.TrimSpace(req.Content) != "" {
		if docs, err := parseMultiDocYAML(req.Content); err == nil {
			for i := len(docs) - 1; i >= 0; i-- {
				doc := docs[i]
				apiVersion, _ := doc["apiVersion"].(string)
				kind, _ := doc["kind"].(string)
				metaObj, _ := doc["metadata"].(map[string]any)
				if apiVersion == "" || kind == "" || metaObj == nil {
					continue
				}
				name, _ := metaObj["name"].(string)
				ns, _ := metaObj["namespace"].(string)
				if name == "" {
					continue
				}
				if derr := deleteOne(apiVersion, kind, ns, name); derr != nil {
					return envelope.K8sStackDeleteResult{Deleted: deleted}, derr
				}
			}
		}
	}

	// 2. 清理带有 arkade.io/stack 标签但已从最新 YAML 中移除的残留资源
	if strings.TrimSpace(req.StackName) != "" {
		if live, err := c.ListStackResources(ctx, req); err == nil {
			for _, r := range live.Resources {
				if derr := deleteOne(r.APIVersion, r.Kind, r.Namespace, r.Name); derr != nil {
					return envelope.K8sStackDeleteResult{Deleted: deleted}, derr
				}
			}
		}
	}
	return envelope.K8sStackDeleteResult{Deleted: deleted}, nil
}

func injectStackLabel(doc, metaObj map[string]any, kind, stackName string) {
	labels, _ := metaObj["labels"].(map[string]any)
	if labels == nil {
		labels = map[string]any{}
	}
	labels[StackLabelKey] = stackName
	metaObj["labels"] = labels

	// 对工作负载同时把标签注入 Pod 模板，使 ListPods 能反查 Pod 属于哪个编排。
	if kind == "Deployment" || kind == "StatefulSet" || kind == "DaemonSet" || kind == "Job" {
		if spec, ok := doc["spec"].(map[string]any); ok {
			if tpl, ok := spec["template"].(map[string]any); ok {
				tplMeta, _ := tpl["metadata"].(map[string]any)
				if tplMeta == nil {
					tplMeta = map[string]any{}
				}
				tplLabels, _ := tplMeta["labels"].(map[string]any)
				if tplLabels == nil {
					tplLabels = map[string]any{}
				}
				tplLabels[StackLabelKey] = stackName
				tplMeta["labels"] = tplLabels
				tpl["metadata"] = tplMeta
			}
		}
	}
}

// parseMultiDocYAML 解析包含多个 `---` 分隔文档的 YAML，兼容 K8s List 展开。
func parseMultiDocYAML(content string) ([]map[string]any, error) {
	dec := yaml.NewDecoder(bytes.NewReader([]byte(content)))
	var docs []map[string]any
	for {
		var raw any
		err := dec.Decode(&raw)
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return nil, err
		}
		if raw == nil {
			continue
		}
		m, ok := normalizeYAMLMap(raw).(map[string]any)
		if !ok || len(m) == 0 {
			continue
		}
		if kind, _ := m["kind"].(string); kind == "List" {
			if items, ok := m["items"].([]any); ok {
				for _, item := range items {
					if im, ok := item.(map[string]any); ok && len(im) > 0 {
						docs = append(docs, im)
					}
				}
				continue
			}
		}
		docs = append(docs, m)
	}
	return docs, nil
}

func normalizeYAMLMap(v any) any {
	switch x := v.(type) {
	case map[string]any:
		out := make(map[string]any, len(x))
		for k, val := range x {
			out[k] = normalizeYAMLMap(val)
		}
		return out
	case map[any]any:
		out := make(map[string]any, len(x))
		for k, val := range x {
			out[fmt.Sprint(k)] = normalizeYAMLMap(val)
		}
		return out
	case []any:
		out := make([]any, len(x))
		for i, val := range x {
			out[i] = normalizeYAMLMap(val)
		}
		return out
	default:
		return v
	}
}
