package k8s

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"sort"
	"strings"

	"arkade/protocol/envelope"
	"gopkg.in/yaml.v3"
)

type adoptResourceSpec struct {
	apiVersion string
	kind       string
	prefix     string
	resource   string
}

var adoptableResourceSpecs = []adoptResourceSpec{
	{"apps/v1", "Deployment", "/apis/apps/v1", "deployments"},
	{"apps/v1", "StatefulSet", "/apis/apps/v1", "statefulsets"},
	{"apps/v1", "DaemonSet", "/apis/apps/v1", "daemonsets"},
	{"v1", "Service", "/api/v1", "services"},
	{"networking.k8s.io/v1", "Ingress", "/apis/networking.k8s.io/v1", "ingresses"},
	{"v1", "ConfigMap", "/api/v1", "configmaps"},
	{"v1", "Secret", "/api/v1", "secrets"},
	{"v1", "PersistentVolumeClaim", "/api/v1", "persistentvolumeclaims"},
}

// ListAdoptCandidates 扫描指定命名空间（留空则扫描全部命名空间）下尚未打上 arkade.io/stack 标签的资源，
// 自动过滤 K8s 内置服务/根证书/SA 令牌等系统对象，便于管理员按需勾选无感接管成 Arkade 应用编排。
func (c *Client) ListAdoptCandidates(ctx context.Context, namespace string) (envelope.K8sAdoptCandidatesResult, error) {
	ns := strings.TrimSpace(namespace)
	items := make([]envelope.K8sAdoptCandidate, 0, 32)

	for _, spec := range adoptableResourceSpecs {
		path := nsListPath(spec.prefix, spec.resource, ns)
		var list struct {
			Items []struct {
				Type     string `json:"type"`
				Metadata struct {
					Namespace         string            `json:"namespace"`
					Name              string            `json:"name"`
					Labels            map[string]string `json:"labels"`
					CreationTimestamp string            `json:"creationTimestamp"`
				} `json:"metadata"`
				Spec struct {
					Replicas *int32 `json:"replicas"`
					Template struct {
						Spec struct {
							Containers []struct {
								Image string `json:"image"`
							} `json:"containers"`
						} `json:"spec"`
					} `json:"template"`
				} `json:"spec"`
				Status struct {
					ReadyReplicas          int32 `json:"readyReplicas"`
					NumberReady            int32 `json:"numberReady"`
					DesiredNumberScheduled int32 `json:"desiredNumberScheduled"`
				} `json:"status"`
			} `json:"items"`
		}
		if err := c.getJSON(ctx, path, &list); err != nil {
			// 个别资源组在特殊集群中可能不存在，跳过避免阻断整体扫描。
			continue
		}
		for _, it := range list.Items {
			if strings.TrimSpace(it.Metadata.Labels[StackLabelKey]) != "" {
				continue
			}
			if shouldSkipSystemCandidate(spec.kind, it.Metadata.Namespace, it.Metadata.Name, it.Type) {
				continue
			}
			cand := envelope.K8sAdoptCandidate{
				APIVersion: spec.apiVersion,
				Kind:       spec.kind,
				Namespace:  it.Metadata.Namespace,
				Name:       it.Metadata.Name,
				AppLabel:   pickAppGroupLabel(it.Metadata.Labels),
				CreatedAt:  parseK8sTime(it.Metadata.CreationTimestamp),
			}
			switch spec.kind {
			case "Deployment", "StatefulSet":
				desired := int32(1)
				if it.Spec.Replicas != nil {
					desired = *it.Spec.Replicas
				}
				cand.ReadySummary = fmt.Sprintf("%d/%d", it.Status.ReadyReplicas, desired)
			case "DaemonSet":
				cand.ReadySummary = fmt.Sprintf("%d/%d", it.Status.NumberReady, it.Status.DesiredNumberScheduled)
			}
			for _, ctr := range it.Spec.Template.Spec.Containers {
				if ctr.Image != "" {
					cand.Images = append(cand.Images, ctr.Image)
				}
			}
			items = append(items, cand)
		}
	}

	kindOrder := map[string]int{
		"Deployment": 1, "StatefulSet": 2, "DaemonSet": 3,
		"Service": 4, "Ingress": 5, "ConfigMap": 6, "Secret": 7, "PersistentVolumeClaim": 8,
	}
	sort.Slice(items, func(i, j int) bool {
		if items[i].Namespace != items[j].Namespace {
			return items[i].Namespace < items[j].Namespace
		}
		if kindOrder[items[i].Kind] != kindOrder[items[j].Kind] {
			return kindOrder[items[i].Kind] < kindOrder[items[j].Kind]
		}
		return items[i].Name < items[j].Name
	})

	return envelope.K8sAdoptCandidatesResult{Items: items}, nil
}

func shouldSkipSystemCandidate(kind, ns, name, secretType string) bool {
	if kind == "Service" && ns == "default" && name == "kubernetes" {
		return true
	}
	if kind == "ConfigMap" && name == "kube-root-ca.crt" {
		return true
	}
	if kind == "Secret" && (secretType == "kubernetes.io/service-account-token" || strings.HasPrefix(name, "sh.helm.release.")) {
		return true
	}
	return false
}

func pickAppGroupLabel(labels map[string]string) string {
	for _, key := range []string{"app.kubernetes.io/instance", "app.kubernetes.io/name", "app", "k8s-app"} {
		if v := strings.TrimSpace(labels[key]); v != "" {
			return v
		}
	}
	return ""
}

// PreviewAdoptYAML 拉取勾选资源的实时对象定义，深度清洗所有 K8s 自动生成的运行时字段，
// 拼接为可直接作为 Arkade 应用编排使用的干净多文档 YAML。
func (c *Client) PreviewAdoptYAML(ctx context.Context, req envelope.K8sAdoptExportPayload) (envelope.K8sAdoptPreviewResult, error) {
	if len(req.Resources) == 0 {
		return envelope.K8sAdoptPreviewResult{}, fmt.Errorf("%w: 请至少选择一个要接管的资源", ErrBadRequest)
	}
	defaultNS := strings.TrimSpace(req.Namespace)
	if defaultNS == "" {
		defaultNS = "default"
	}

	var buf bytes.Buffer
	count := 0
	for _, ref := range req.Resources {
		apiVersion := strings.TrimSpace(ref.APIVersion)
		kind := strings.TrimSpace(ref.Kind)
		name := strings.TrimSpace(ref.Name)
		if apiVersion == "" || kind == "" || name == "" {
			return envelope.K8sAdoptPreviewResult{}, fmt.Errorf("%w: 资源引用缺少 api_version、kind 或 name", ErrBadRequest)
		}
		resMeta, err := c.resolveResource(ctx, apiVersion, kind)
		if err != nil {
			return envelope.K8sAdoptPreviewResult{}, err
		}
		ns := strings.TrimSpace(ref.Namespace)
		if resMeta.Namespaced && ns == "" {
			ns = defaultNS
		}
		if !resMeta.Namespaced {
			ns = ""
		}

		rawBytes, err := c.doRaw(ctx, http.MethodGet, objectRESTPath(apiVersion, resMeta, ns, name), "", "application/json", nil)
		if err != nil {
			return envelope.K8sAdoptPreviewResult{}, fmt.Errorf("读取 %s/%s 失败: %w", kind, name, err)
		}
		var obj map[string]any
		if err := json.Unmarshal(rawBytes, &obj); err != nil {
			return envelope.K8sAdoptPreviewResult{}, fmt.Errorf("解析 %s/%s JSON 失败: %w", kind, name, err)
		}
		cleaned := cleanAdoptedManifest(obj, apiVersion, kind)
		out, err := yaml.Marshal(cleaned)
		if err != nil {
			return envelope.K8sAdoptPreviewResult{}, err
		}
		if count > 0 {
			buf.WriteString("---\n")
		}
		buf.Write(out)
		count++
	}

	return envelope.K8sAdoptPreviewResult{
		YAML:  buf.String(),
		Count: count,
	}, nil
}

// cleanAdoptedManifest 剔除 K8s 自动生成的只读运行时字段，使导出的 YAML 可干净地二次 Server-Side Apply。
func cleanAdoptedManifest(obj map[string]any, apiVersion, kind string) map[string]any {
	obj["apiVersion"] = apiVersion
	obj["kind"] = kind
	delete(obj, "status")

	if meta, ok := obj["metadata"].(map[string]any); ok {
		for _, drop := range []string{
			"uid", "resourceVersion", "generation", "creationTimestamp",
			"managedFields", "selfLink", "ownerReferences", "deletionTimestamp", "deletionGracePeriodSeconds",
		} {
			delete(meta, drop)
		}
		if ann, ok := meta["annotations"].(map[string]any); ok {
			for k := range ann {
				if isRuntimeGeneratedAnnotation(k) {
					delete(ann, k)
				}
			}
			if len(ann) == 0 {
				delete(meta, "annotations")
			}
		}
		if labels, ok := meta["labels"].(map[string]any); ok && len(labels) == 0 {
			delete(meta, "labels")
		}
	}

	switch kind {
	case "Service":
		if spec, ok := obj["spec"].(map[string]any); ok {
			// Headless Service 需保留 clusterIP: None，其余自动分配的 IP 必须清掉避免冲突。
			if ip, _ := spec["clusterIP"].(string); ip != "None" {
				delete(spec, "clusterIP")
				delete(spec, "clusterIPs")
			}
			delete(spec, "ipFamilies")
			delete(spec, "ipFamilyPolicy")
			delete(spec, "internalTrafficPolicy")
		}
	case "PersistentVolumeClaim":
		if spec, ok := obj["spec"].(map[string]any); ok {
			delete(spec, "volumeName")
		}
	case "Deployment", "StatefulSet", "DaemonSet":
		if spec, ok := obj["spec"].(map[string]any); ok {
			if tpl, ok := spec["template"].(map[string]any); ok {
				if tplMeta, ok := tpl["metadata"].(map[string]any); ok {
					delete(tplMeta, "creationTimestamp")
				}
			}
		}
	}
	return obj
}

func isRuntimeGeneratedAnnotation(key string) bool {
	switch key {
	case "kubectl.kubernetes.io/last-applied-configuration",
		"deployment.kubernetes.io/revision",
		"pv.kubernetes.io/bind-completed",
		"pv.kubernetes.io/bound-by-controller",
		"volume.beta.kubernetes.io/storage-provisioner",
		"volume.kubernetes.io/storage-provisioner",
		"volume.kubernetes.io/selected-node":
		return true
	default:
		return strings.HasPrefix(key, "control-plane.alpha.kubernetes.io/")
	}
}

// LabelAdoptedResources 仅对勾选的集群对象补打 metadata.labels["arkade.io/stack"] 标签，
// 不改动 Pod 模板与业务 spec，实现真正零重启、零中断的无感接管。
func (c *Client) LabelAdoptedResources(ctx context.Context, req envelope.K8sAdoptLabelPayload) (envelope.K8sApplyResult, error) {
	stackName := strings.TrimSpace(req.StackName)
	if stackName == "" {
		return envelope.K8sApplyResult{}, fmt.Errorf("%w: stack_name 不能为空", ErrBadRequest)
	}
	if len(req.Resources) == 0 {
		return envelope.K8sApplyResult{}, fmt.Errorf("%w: 请至少选择一个要接管的资源", ErrBadRequest)
	}
	defaultNS := strings.TrimSpace(req.Namespace)
	if defaultNS == "" {
		defaultNS = "default"
	}

	patch := map[string]any{
		"metadata": map[string]any{
			"labels": map[string]string{
				StackLabelKey: stackName,
			},
		},
	}

	labeled := make([]envelope.K8sAppliedResource, 0, len(req.Resources))
	for _, ref := range req.Resources {
		apiVersion := strings.TrimSpace(ref.APIVersion)
		kind := strings.TrimSpace(ref.Kind)
		name := strings.TrimSpace(ref.Name)
		if apiVersion == "" || kind == "" || name == "" {
			return envelope.K8sApplyResult{}, fmt.Errorf("%w: 资源引用缺少 api_version、kind 或 name", ErrBadRequest)
		}
		resMeta, err := c.resolveResource(ctx, apiVersion, kind)
		if err != nil {
			return envelope.K8sApplyResult{}, err
		}
		ns := strings.TrimSpace(ref.Namespace)
		if resMeta.Namespaced && ns == "" {
			ns = defaultNS
		}
		if !resMeta.Namespaced {
			ns = ""
		}
		path := objectRESTPath(apiVersion, resMeta, ns, name)
		if err := c.patchJSON(ctx, path, contentTypeMergePatch, patch, nil); err != nil {
			return envelope.K8sApplyResult{Applied: labeled}, fmt.Errorf("标记 %s/%s 失败: %w", kind, name, err)
		}
		labeled = append(labeled, envelope.K8sAppliedResource{
			APIVersion: apiVersion,
			Kind:       kind,
			Namespace:  ns,
			Name:       name,
			Status:     "adopted",
		})
	}
	return envelope.K8sApplyResult{Applied: labeled}, nil
}

func formatMatchLabelsSelector(labels map[string]string) string {
	if len(labels) == 0 {
		return ""
	}
	keys := make([]string, 0, len(labels))
	for k := range labels {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	parts := make([]string, 0, len(keys))
	for _, k := range keys {
		parts = append(parts, k+"="+labels[k])
	}
	return strings.Join(parts, ",")
}

// listWorkloadPodsBySelector 按工作负载自身的 matchLabels 补齐未打 stack 标签但属于该工作负载的实时 Pod
// （无感接管不改 Pod 模板，因此原运行中 Pod 不会带有 arkade.io/stack 标签）。
func (c *Client) listWorkloadPodsBySelector(ctx context.Context, workloads []envelope.K8sWorkloadSummary) []envelope.K8sPodSummary {
	var extra []envelope.K8sPodSummary
	for _, w := range workloads {
		_, resource, err := normalizeWorkloadKind(w.Kind)
		if err != nil {
			continue
		}
		path := fmt.Sprintf("/apis/apps/v1/namespaces/%s/%s/%s",
			url.PathEscape(w.Namespace), resource, url.PathEscape(w.Name))
		var raw struct {
			Spec struct {
				Selector struct {
					MatchLabels map[string]string `json:"matchLabels"`
				} `json:"selector"`
			} `json:"spec"`
		}
		if err := c.getJSON(ctx, path, &raw); err != nil {
			continue
		}
		sel := formatMatchLabelsSelector(raw.Spec.Selector.MatchLabels)
		if sel == "" {
			continue
		}
		if podsRes, err := c.listPodsFiltered(ctx, w.Namespace, sel); err == nil {
			extra = append(extra, podsRes.Pods...)
		}
	}
	return extra
}
