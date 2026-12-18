package k8s

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net/url"
	"sort"
	"strconv"

	"arkade/protocol/envelope"
)

// ListServices 列出 Service 及端口映射。
func (c *Client) ListServices(ctx context.Context, namespace string) (envelope.K8sServiceListResult, error) {
	var raw struct {
		Items []struct {
			Metadata struct {
				Namespace         string `json:"namespace"`
				Name              string `json:"name"`
				CreationTimestamp string `json:"creationTimestamp"`
			} `json:"metadata"`
			Spec struct {
				Type        string            `json:"type"`
				ClusterIP   string            `json:"clusterIP"`
				ExternalIPs []string          `json:"externalIPs"`
				Selector    map[string]string `json:"selector"`
				Ports       []struct {
					Name       string          `json:"name"`
					Protocol   string          `json:"protocol"`
					Port       int32           `json:"port"`
					TargetPort json.RawMessage `json:"targetPort"`
					NodePort   int32           `json:"nodePort"`
				} `json:"ports"`
			} `json:"spec"`
			Status struct {
				LoadBalancer struct {
					Ingress []struct {
						IP       string `json:"ip"`
						Hostname string `json:"hostname"`
					} `json:"ingress"`
				} `json:"loadBalancer"`
			} `json:"status"`
		} `json:"items"`
	}
	if err := c.getJSON(ctx, nsListPath("/api/v1", "services", namespace), &raw); err != nil {
		return envelope.K8sServiceListResult{}, err
	}
	out := make([]envelope.K8sServiceItem, 0, len(raw.Items))
	for _, it := range raw.Items {
		ports := make([]envelope.K8sServicePort, 0, len(it.Spec.Ports))
		for _, p := range it.Spec.Ports {
			proto := p.Protocol
			if proto == "" {
				proto = "TCP"
			}
			ports = append(ports, envelope.K8sServicePort{
				Name:       p.Name,
				Protocol:   proto,
				Port:       p.Port,
				TargetPort: parseIntOrString(p.TargetPort),
				NodePort:   p.NodePort,
			})
		}
		ext := append([]string(nil), it.Spec.ExternalIPs...)
		for _, ing := range it.Status.LoadBalancer.Ingress {
			if ing.IP != "" {
				ext = append(ext, ing.IP)
			} else if ing.Hostname != "" {
				ext = append(ext, ing.Hostname)
			}
		}
		out = append(out, envelope.K8sServiceItem{
			Namespace:   it.Metadata.Namespace,
			Name:        it.Metadata.Name,
			Type:        it.Spec.Type,
			ClusterIP:   it.Spec.ClusterIP,
			ExternalIPs: ext,
			Ports:       ports,
			Selector:    it.Spec.Selector,
			CreatedAt:   parseK8sTime(it.Metadata.CreationTimestamp),
		})
	}
	return envelope.K8sServiceListResult{Services: out}, nil
}

// ListIngresses 列出 Ingress 域名路由规则。
func (c *Client) ListIngresses(ctx context.Context, namespace string) (envelope.K8sIngressListResult, error) {
	var raw struct {
		Items []struct {
			Metadata struct {
				Namespace         string `json:"namespace"`
				Name              string `json:"name"`
				CreationTimestamp string `json:"creationTimestamp"`
			} `json:"metadata"`
			Spec struct {
				IngressClassName string            `json:"ingressClassName"`
				TLS              []json.RawMessage `json:"tls"`
				Rules            []struct {
					Host string `json:"host"`
					HTTP *struct {
						Paths []struct {
							Path     string `json:"path"`
							PathType string `json:"pathType"`
							Backend  struct {
								Service *struct {
									Name string `json:"name"`
									Port struct {
										Name   string `json:"name"`
										Number int32  `json:"number"`
									} `json:"port"`
								} `json:"service"`
							} `json:"backend"`
						} `json:"paths"`
					} `json:"http"`
				} `json:"rules"`
			} `json:"spec"`
		} `json:"items"`
	}
	if err := c.getJSON(ctx, nsListPath("/apis/networking.k8s.io/v1", "ingresses", namespace), &raw); err != nil {
		return envelope.K8sIngressListResult{}, err
	}
	out := make([]envelope.K8sIngressItem, 0, len(raw.Items))
	for _, it := range raw.Items {
		var rules []envelope.K8sIngressRule
		for _, r := range it.Spec.Rules {
			if r.HTTP == nil {
				continue
			}
			for _, p := range r.HTTP.Paths {
				svcName, svcPort := "", ""
				if p.Backend.Service != nil {
					svcName = p.Backend.Service.Name
					if p.Backend.Service.Port.Number > 0 {
						svcPort = strconv.Itoa(int(p.Backend.Service.Port.Number))
					} else {
						svcPort = p.Backend.Service.Port.Name
					}
				}
				rules = append(rules, envelope.K8sIngressRule{
					Host:        r.Host,
					Path:        p.Path,
					PathType:    p.PathType,
					ServiceName: svcName,
					ServicePort: svcPort,
				})
			}
		}
		out = append(out, envelope.K8sIngressItem{
			Namespace: it.Metadata.Namespace,
			Name:      it.Metadata.Name,
			ClassName: it.Spec.IngressClassName,
			TLS:       len(it.Spec.TLS) > 0,
			Rules:     rules,
			CreatedAt: parseK8sTime(it.Metadata.CreationTimestamp),
		})
	}
	return envelope.K8sIngressListResult{Ingresses: out}, nil
}

// ListConfigMaps 列出 ConfigMap 摘要（仅含键名列表）。
func (c *Client) ListConfigMaps(ctx context.Context, namespace string) (envelope.K8sConfigMapListResult, error) {
	var raw struct {
		Items []struct {
			Metadata struct {
				Namespace         string `json:"namespace"`
				Name              string `json:"name"`
				CreationTimestamp string `json:"creationTimestamp"`
			} `json:"metadata"`
			Data       map[string]string `json:"data"`
			BinaryData map[string]string `json:"binaryData"`
		} `json:"items"`
	}
	if err := c.getJSON(ctx, nsListPath("/api/v1", "configmaps", namespace), &raw); err != nil {
		return envelope.K8sConfigMapListResult{}, err
	}
	out := make([]envelope.K8sConfigMapSummary, 0, len(raw.Items))
	for _, it := range raw.Items {
		keys := mapKeys(it.Data, it.BinaryData)
		out = append(out, envelope.K8sConfigMapSummary{
			Namespace: it.Metadata.Namespace,
			Name:      it.Metadata.Name,
			Keys:      keys,
			CreatedAt: parseK8sTime(it.Metadata.CreationTimestamp),
		})
	}
	return envelope.K8sConfigMapListResult{ConfigMaps: out}, nil
}

// GetConfigMap 读取单个 ConfigMap 内容。
func (c *Client) GetConfigMap(ctx context.Context, namespace, name string) (envelope.K8sConfigMapDetail, error) {
	var raw struct {
		Metadata struct {
			Namespace         string `json:"namespace"`
			Name              string `json:"name"`
			CreationTimestamp string `json:"creationTimestamp"`
		} `json:"metadata"`
		Data       map[string]string `json:"data"`
		BinaryData map[string]string `json:"binaryData"`
	}
	path := fmt.Sprintf("/api/v1/namespaces/%s/configmaps/%s", url.PathEscape(namespace), url.PathEscape(name))
	if err := c.getJSON(ctx, path, &raw); err != nil {
		return envelope.K8sConfigMapDetail{}, err
	}
	data := raw.Data
	if data == nil {
		data = map[string]string{}
	}
	return envelope.K8sConfigMapDetail{
		Namespace:  raw.Metadata.Namespace,
		Name:       raw.Metadata.Name,
		Data:       data,
		BinaryKeys: mapKeys(raw.BinaryData),
		CreatedAt:  parseK8sTime(raw.Metadata.CreationTimestamp),
	}, nil
}

// ListSecrets 列出 Secret 摘要（绝不返回任何密文值）。
func (c *Client) ListSecrets(ctx context.Context, namespace string) (envelope.K8sSecretListResult, error) {
	var raw struct {
		Items []struct {
			Metadata struct {
				Namespace         string `json:"namespace"`
				Name              string `json:"name"`
				CreationTimestamp string `json:"creationTimestamp"`
			} `json:"metadata"`
			Type string            `json:"type"`
			Data map[string]string `json:"data"`
		} `json:"items"`
	}
	if err := c.getJSON(ctx, nsListPath("/api/v1", "secrets", namespace), &raw); err != nil {
		return envelope.K8sSecretListResult{}, err
	}
	out := make([]envelope.K8sSecretSummary, 0, len(raw.Items))
	for _, it := range raw.Items {
		out = append(out, envelope.K8sSecretSummary{
			Namespace: it.Metadata.Namespace,
			Name:      it.Metadata.Name,
			Type:      it.Type,
			Keys:      mapKeys(it.Data),
			CreatedAt: parseK8sTime(it.Metadata.CreationTimestamp),
		})
	}
	return envelope.K8sSecretListResult{Secrets: out}, nil
}

// GetSecret 读取单个 Secret 并 base64 解码为可读字符串（由 Hub 侧强制管理员权限访问）。
func (c *Client) GetSecret(ctx context.Context, namespace, name string) (envelope.K8sSecretDetail, error) {
	var raw struct {
		Metadata struct {
			Namespace         string `json:"namespace"`
			Name              string `json:"name"`
			CreationTimestamp string `json:"creationTimestamp"`
		} `json:"metadata"`
		Type string            `json:"type"`
		Data map[string]string `json:"data"`
	}
	path := fmt.Sprintf("/api/v1/namespaces/%s/secrets/%s", url.PathEscape(namespace), url.PathEscape(name))
	if err := c.getJSON(ctx, path, &raw); err != nil {
		return envelope.K8sSecretDetail{}, err
	}
	decoded := make(map[string]string, len(raw.Data))
	for k, v := range raw.Data {
		if b, err := base64.StdEncoding.DecodeString(v); err == nil {
			decoded[k] = string(b)
		} else {
			decoded[k] = v
		}
	}
	return envelope.K8sSecretDetail{
		Namespace: raw.Metadata.Namespace,
		Name:      raw.Metadata.Name,
		Type:      raw.Type,
		Data:      decoded,
		CreatedAt: parseK8sTime(raw.Metadata.CreationTimestamp),
	}, nil
}

// ListPVCs 列出 PersistentVolumeClaim。
func (c *Client) ListPVCs(ctx context.Context, namespace string) (envelope.K8sPVCListResult, error) {
	var raw struct {
		Items []struct {
			Metadata struct {
				Namespace         string `json:"namespace"`
				Name              string `json:"name"`
				CreationTimestamp string `json:"creationTimestamp"`
			} `json:"metadata"`
			Spec struct {
				VolumeName       string   `json:"volumeName"`
				AccessModes      []string `json:"accessModes"`
				StorageClassName string   `json:"storageClassName"`
				Resources        struct {
					Requests map[string]string `json:"requests"`
				} `json:"resources"`
			} `json:"spec"`
			Status struct {
				Phase    string            `json:"phase"`
				Capacity map[string]string `json:"capacity"`
			} `json:"status"`
		} `json:"items"`
	}
	if err := c.getJSON(ctx, nsListPath("/api/v1", "persistentvolumeclaims", namespace), &raw); err != nil {
		return envelope.K8sPVCListResult{}, err
	}
	out := make([]envelope.K8sPVCItem, 0, len(raw.Items))
	for _, it := range raw.Items {
		capStr := it.Status.Capacity["storage"]
		if capStr == "" {
			capStr = it.Spec.Resources.Requests["storage"]
		}
		out = append(out, envelope.K8sPVCItem{
			Namespace:    it.Metadata.Namespace,
			Name:         it.Metadata.Name,
			Status:       it.Status.Phase,
			VolumeName:   it.Spec.VolumeName,
			Capacity:     capStr,
			AccessModes:  it.Spec.AccessModes,
			StorageClass: it.Spec.StorageClassName,
			CreatedAt:    parseK8sTime(it.Metadata.CreationTimestamp),
		})
	}
	return envelope.K8sPVCListResult{PVCs: out}, nil
}

// ListEvents 列出集群或命名空间下的最近事件（按时间倒序，最多 200 条）。
func (c *Client) ListEvents(ctx context.Context, namespace string) (envelope.K8sEventListResult, error) {
	events, err := c.fetchEvents(ctx, namespace, "")
	if err != nil {
		return envelope.K8sEventListResult{}, err
	}
	return envelope.K8sEventListResult{Events: events}, nil
}

func (c *Client) listObjectEvents(ctx context.Context, namespace, kind, name string) ([]envelope.K8sEventItem, error) {
	selector := fmt.Sprintf("involvedObject.kind=%s,involvedObject.name=%s", kind, name)
	return c.fetchEvents(ctx, namespace, selector)
}

func (c *Client) fetchEvents(ctx context.Context, namespace, fieldSelector string) ([]envelope.K8sEventItem, error) {
	path := nsListPath("/api/v1", "events", namespace)
	if fieldSelector != "" {
		path += "?fieldSelector=" + url.QueryEscape(fieldSelector)
	}
	var raw struct {
		Items []struct {
			Metadata struct {
				Namespace         string `json:"namespace"`
				CreationTimestamp string `json:"creationTimestamp"`
			} `json:"metadata"`
			Type           string `json:"type"`
			Reason         string `json:"reason"`
			Message        string `json:"message"`
			Count          int32  `json:"count"`
			LastTimestamp  string `json:"lastTimestamp"`
			EventTime      string `json:"eventTime"`
			InvolvedObject struct {
				Kind string `json:"kind"`
				Name string `json:"name"`
			} `json:"involvedObject"`
		} `json:"items"`
	}
	if err := c.getJSON(ctx, path, &raw); err != nil {
		return nil, err
	}
	out := make([]envelope.K8sEventItem, 0, len(raw.Items))
	for _, it := range raw.Items {
		ts := parseK8sTime(it.LastTimestamp)
		if ts == 0 {
			ts = parseK8sTime(it.EventTime)
		}
		if ts == 0 {
			ts = parseK8sTime(it.Metadata.CreationTimestamp)
		}
		cnt := it.Count
		if cnt <= 0 {
			cnt = 1
		}
		out = append(out, envelope.K8sEventItem{
			Namespace:  it.Metadata.Namespace,
			Type:       it.Type,
			Reason:     it.Reason,
			Message:    it.Message,
			ObjectKind: it.InvolvedObject.Kind,
			ObjectName: it.InvolvedObject.Name,
			Count:      cnt,
			LastSeen:   ts,
		})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].LastSeen > out[j].LastSeen })
	if len(out) > 200 {
		out = out[:200]
	}
	return out, nil
}

func parseIntOrString(raw json.RawMessage) string {
	if len(raw) == 0 {
		return ""
	}
	var n int32
	if err := json.Unmarshal(raw, &n); err == nil {
		return strconv.Itoa(int(n))
	}
	var s string
	if err := json.Unmarshal(raw, &s); err == nil {
		return s
	}
	return string(raw)
}

func mapKeys(maps ...map[string]string) []string {
	seen := map[string]struct{}{}
	for _, m := range maps {
		for k := range m {
			seen[k] = struct{}{}
		}
	}
	out := make([]string, 0, len(seen))
	for k := range seen {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}
