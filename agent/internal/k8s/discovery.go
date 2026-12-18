package k8s

import (
	"context"
	"fmt"
	"net/url"
	"strings"
)

// apiResourceMeta 描述单个 K8s GVK 对应的 REST 路径形态。
type apiResourceMeta struct {
	Resource   string // 复数资源名，如 deployments / services
	Namespaced bool
}

// builtinResources 收录常见内建资源，命中时省去一次 /api(s) discovery 往返。
var builtinResources = map[string]apiResourceMeta{
	"v1/Namespace":                            {Resource: "namespaces", Namespaced: false},
	"v1/Node":                                 {Resource: "nodes", Namespaced: false},
	"v1/PersistentVolume":                     {Resource: "persistentvolumes", Namespaced: false},
	"v1/Pod":                                  {Resource: "pods", Namespaced: true},
	"v1/Service":                              {Resource: "services", Namespaced: true},
	"v1/Endpoints":                            {Resource: "endpoints", Namespaced: true},
	"v1/ConfigMap":                            {Resource: "configmaps", Namespaced: true},
	"v1/Secret":                               {Resource: "secrets", Namespaced: true},
	"v1/ServiceAccount":                       {Resource: "serviceaccounts", Namespaced: true},
	"v1/PersistentVolumeClaim":                {Resource: "persistentvolumeclaims", Namespaced: true},
	"v1/Event":                                {Resource: "events", Namespaced: true},
	"apps/v1/Deployment":                      {Resource: "deployments", Namespaced: true},
	"apps/v1/StatefulSet":                     {Resource: "statefulsets", Namespaced: true},
	"apps/v1/DaemonSet":                       {Resource: "daemonsets", Namespaced: true},
	"apps/v1/ReplicaSet":                      {Resource: "replicasets", Namespaced: true},
	"batch/v1/Job":                            {Resource: "jobs", Namespaced: true},
	"batch/v1/CronJob":                        {Resource: "cronjobs", Namespaced: true},
	"networking.k8s.io/v1/Ingress":            {Resource: "ingresses", Namespaced: true},
	"networking.k8s.io/v1/NetworkPolicy":      {Resource: "networkpolicies", Namespaced: true},
	"autoscaling/v2/HorizontalPodAutoscaler":  {Resource: "horizontalpodautoscalers", Namespaced: true},
	"rbac.authorization.k8s.io/v1/Role":       {Resource: "roles", Namespaced: true},
	"rbac.authorization.k8s.io/v1/RoleBinding": {Resource: "rolebindings", Namespaced: true},
	"rbac.authorization.k8s.io/v1/ClusterRole": {Resource: "clusterroles", Namespaced: false},
	"rbac.authorization.k8s.io/v1/ClusterRoleBinding": {Resource: "clusterrolebindings", Namespaced: false},
	"storage.k8s.io/v1/StorageClass":          {Resource: "storageclasses", Namespaced: false},
	"policy/v1/PodDisruptionBudget":           {Resource: "poddisruptionbudgets", Namespaced: true},
}

// resolveResource 解析任意 apiVersion + kind 对应的复数资源名与作用域。
// 内建常见资源零网络开销；CRD 或新版本资源动态查 kube-apiserver discovery 并缓存。
func (c *Client) resolveResource(ctx context.Context, apiVersion, kind string) (apiResourceMeta, error) {
	key := apiVersion + "/" + kind
	if meta, ok := builtinResources[key]; ok {
		return meta, nil
	}
	c.discMu.RLock()
	if meta, ok := c.discCache[key]; ok {
		c.discMu.RUnlock()
		return meta, nil
	}
	c.discMu.RUnlock()

	basePath := apiGroupPrefix(apiVersion)
	var list struct {
		Resources []struct {
			Name       string `json:"name"`
			Kind       string `json:"kind"`
			Namespaced bool   `json:"namespaced"`
		} `json:"resources"`
	}
	if err := c.getJSON(ctx, basePath, &list); err != nil {
		return apiResourceMeta{}, fmt.Errorf("查询 API 资源 %s 失败: %w", key, err)
	}
	c.discMu.Lock()
	defer c.discMu.Unlock()
	for _, r := range list.Resources {
		if strings.Contains(r.Name, "/") {
			continue // 跳过 subresource（如 deployments/scale）
		}
		c.discCache[apiVersion+"/"+r.Kind] = apiResourceMeta{
			Resource:   r.Name,
			Namespaced: r.Namespaced,
		}
	}
	meta, ok := c.discCache[key]
	if !ok {
		return apiResourceMeta{}, fmt.Errorf("%w: 集群不支持资源类型 %s", ErrBadRequest, key)
	}
	return meta, nil
}

func apiGroupPrefix(apiVersion string) string {
	if !strings.Contains(apiVersion, "/") {
		return "/api/" + apiVersion
	}
	return "/apis/" + apiVersion
}

// objectRESTPath 构造单个 K8s 对象的 REST URL 路径。
func objectRESTPath(apiVersion string, meta apiResourceMeta, namespace, name string) string {
	prefix := apiGroupPrefix(apiVersion)
	if meta.Namespaced {
		return fmt.Sprintf("%s/namespaces/%s/%s/%s",
			prefix, url.PathEscape(namespace), meta.Resource, url.PathEscape(name))
	}
	return fmt.Sprintf("%s/%s/%s", prefix, meta.Resource, url.PathEscape(name))
}
