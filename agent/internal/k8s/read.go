package k8s

import (
	"context"
	"encoding/json"
	"fmt"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"time"

	"arkade/protocol/envelope"
	"gopkg.in/yaml.v3"
)

const (
	defaultPodLogTail = 200
	maxPodLogTail     = 5000
	maxPodLogBytes    = 2 << 20 // 2 MiB，与容器日志上限对齐，保护控制通道
)

// ClusterSummary 聚合集群发行版、命名空间、节点数、Pod 运行数与指标可用性。
func (c *Client) ClusterSummary(ctx context.Context) (envelope.K8sClusterSummary, error) {
	ver, err := c.ProbeVersion(ctx)
	if err != nil {
		return envelope.K8sClusterSummary{}, err
	}
	nsList, err := c.listNamespaces(ctx)
	if err != nil {
		return envelope.K8sClusterSummary{}, err
	}
	nodes, err := c.ListNodes(ctx)
	if err != nil {
		return envelope.K8sClusterSummary{}, err
	}
	pods, err := c.ListPods(ctx, "")
	if err != nil {
		return envelope.K8sClusterSummary{}, err
	}
	readyNodes := 0
	for _, n := range nodes.Nodes {
		if n.Status == "Ready" {
			readyNodes++
		}
	}
	runningPods := 0
	for _, p := range pods.Pods {
		if p.Phase == "Running" {
			runningPods++
		}
	}
	return envelope.K8sClusterSummary{
		Distribution:     ver.Distribution,
		Version:          ver.GitVersion,
		Namespaces:       nsList,
		NodeTotal:        len(nodes.Nodes),
		NodeReady:        readyNodes,
		PodTotal:         len(pods.Pods),
		PodRunning:       runningPods,
		MetricsAvailable: nodes.MetricsAvailable,
	}, nil
}

func (c *Client) listNamespaces(ctx context.Context) ([]string, error) {
	var raw struct {
		Items []struct {
			Metadata struct {
				Name string `json:"name"`
			} `json:"metadata"`
		} `json:"items"`
	}
	if err := c.getJSON(ctx, "/api/v1/namespaces", &raw); err != nil {
		return nil, err
	}
	out := make([]string, 0, len(raw.Items))
	for _, item := range raw.Items {
		if item.Metadata.Name != "" {
			out = append(out, item.Metadata.Name)
		}
	}
	sort.Strings(out)
	return out, nil
}

// ListNodes 列出集群节点，并尽力叠加 metrics-server 实时 CPU/内存用量。
func (c *Client) ListNodes(ctx context.Context) (envelope.K8sNodeListResult, error) {
	var raw struct {
		Items []struct {
			Metadata struct {
				Name              string            `json:"name"`
				Labels            map[string]string `json:"labels"`
				CreationTimestamp string            `json:"creationTimestamp"`
			} `json:"metadata"`
			Spec struct {
				Unschedulable bool `json:"unschedulable"`
			} `json:"spec"`
			Status struct {
				Conditions []struct {
					Type   string `json:"type"`
					Status string `json:"status"`
				} `json:"conditions"`
				Addresses []struct {
					Type    string `json:"type"`
					Address string `json:"address"`
				} `json:"addresses"`
				Capacity map[string]string `json:"capacity"`
				NodeInfo struct {
					KubeletVersion          string `json:"kubeletVersion"`
					OSImage                 string `json:"osImage"`
					KernelVersion           string `json:"kernelVersion"`
					ContainerRuntimeVersion string `json:"containerRuntimeVersion"`
				} `json:"nodeInfo"`
			} `json:"status"`
		} `json:"items"`
	}
	if err := c.getJSON(ctx, "/api/v1/nodes", &raw); err != nil {
		return envelope.K8sNodeListResult{}, err
	}

	metricsMap, metricsOK := c.fetchNodeMetrics(ctx)
	nodes := make([]envelope.K8sNodeInfo, 0, len(raw.Items))
	for _, it := range raw.Items {
		status := "Unknown"
		for _, cond := range it.Status.Conditions {
			if cond.Type == "Ready" {
				if cond.Status == "True" {
					status = "Ready"
				} else {
					status = "NotReady"
				}
				break
			}
		}
		var internalIP string
		for _, addr := range it.Status.Addresses {
			if addr.Type == "InternalIP" {
				internalIP = addr.Address
				break
			}
		}
		info := envelope.K8sNodeInfo{
			Name:             it.Metadata.Name,
			Roles:            extractNodeRoles(it.Metadata.Labels),
			Status:           status,
			Unschedulable:    it.Spec.Unschedulable,
			InternalIP:       internalIP,
			KubeletVersion:   it.Status.NodeInfo.KubeletVersion,
			OSImage:          it.Status.NodeInfo.OSImage,
			KernelVersion:    it.Status.NodeInfo.KernelVersion,
			ContainerRuntime: it.Status.NodeInfo.ContainerRuntimeVersion,
			CPUCapacity:      it.Status.Capacity["cpu"],
			MemoryCapacity:   it.Status.Capacity["memory"],
			CPUCapacityMilli: parseCPUMilli(it.Status.Capacity["cpu"]),
			MemoryCapBytes:   parseMemoryBytes(it.Status.Capacity["memory"]),
			Labels:           it.Metadata.Labels,
			CreatedAt:        parseK8sTime(it.Metadata.CreationTimestamp),
		}
		if m, ok := metricsMap[it.Metadata.Name]; ok {
			info.CPUUsageMilli = m.cpuMilli
			info.MemoryUsageBytes = m.memBytes
			info.MetricsAvailable = true
		}
		nodes = append(nodes, info)
	}
	sort.Slice(nodes, func(i, j int) bool { return nodes[i].Name < nodes[j].Name })
	return envelope.K8sNodeListResult{Nodes: nodes, MetricsAvailable: metricsOK}, nil
}

type metricSample struct {
	cpuMilli int64
	memBytes int64
}

func (c *Client) fetchNodeMetrics(ctx context.Context) (map[string]metricSample, bool) {
	var raw struct {
		Items []struct {
			Metadata struct {
				Name string `json:"name"`
			} `json:"metadata"`
			Usage map[string]string `json:"usage"`
		} `json:"items"`
	}
	if err := c.getJSON(ctx, "/apis/metrics.k8s.io/v1beta1/nodes", &raw); err != nil {
		return nil, false
	}
	out := make(map[string]metricSample, len(raw.Items))
	for _, it := range raw.Items {
		out[it.Metadata.Name] = metricSample{
			cpuMilli: parseCPUMilli(it.Usage["cpu"]),
			memBytes: parseMemoryBytes(it.Usage["memory"]),
		}
	}
	return out, true
}

func (c *Client) fetchPodMetrics(ctx context.Context, namespace string) map[string]metricSample {
	path := "/apis/metrics.k8s.io/v1beta1/pods"
	if namespace != "" {
		path = "/apis/metrics.k8s.io/v1beta1/namespaces/" + url.PathEscape(namespace) + "/pods"
	}
	var raw struct {
		Items []struct {
			Metadata struct {
				Namespace string `json:"namespace"`
				Name      string `json:"name"`
			} `json:"metadata"`
			Containers []struct {
				Usage map[string]string `json:"usage"`
			} `json:"containers"`
		} `json:"items"`
	}
	if err := c.getJSON(ctx, path, &raw); err != nil {
		return nil
	}
	out := make(map[string]metricSample, len(raw.Items))
	for _, it := range raw.Items {
		var s metricSample
		for _, ctr := range it.Containers {
			s.cpuMilli += parseCPUMilli(ctr.Usage["cpu"])
			s.memBytes += parseMemoryBytes(ctr.Usage["memory"])
		}
		out[it.Metadata.Namespace+"/"+it.Metadata.Name] = s
	}
	return out
}

// ListWorkloads 列出指定（或全部）命名空间下的 Deployment、StatefulSet、DaemonSet。
func (c *Client) ListWorkloads(ctx context.Context, namespace string) (envelope.K8sWorkloadListResult, error) {
	var out []envelope.K8sWorkloadSummary
	kinds := []struct {
		kind     string
		resource string
	}{
		{"Deployment", "deployments"},
		{"StatefulSet", "statefulsets"},
		{"DaemonSet", "daemonsets"},
	}
	for _, k := range kinds {
		items, err := c.listWorkloadKind(ctx, k.kind, k.resource, namespace, "")
		if err != nil {
			return envelope.K8sWorkloadListResult{}, err
		}
		out = append(out, items...)
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Namespace != out[j].Namespace {
			return out[i].Namespace < out[j].Namespace
		}
		if out[i].Kind != out[j].Kind {
			return out[i].Kind < out[j].Kind
		}
		return out[i].Name < out[j].Name
	})
	return envelope.K8sWorkloadListResult{Workloads: out}, nil
}

type rawWorkloadItem struct {
	Metadata struct {
		Name              string            `json:"name"`
		Namespace         string            `json:"namespace"`
		Labels            map[string]string `json:"labels"`
		CreationTimestamp string            `json:"creationTimestamp"`
	} `json:"metadata"`
	Spec struct {
		Replicas *int32 `json:"replicas"`
		Selector struct {
			MatchLabels map[string]string `json:"matchLabels"`
		} `json:"selector"`
		Template struct {
			Spec struct {
				Containers []struct {
					Name  string `json:"name"`
					Image string `json:"image"`
				} `json:"containers"`
			} `json:"spec"`
		} `json:"template"`
	} `json:"spec"`
	Status struct {
		Replicas               int32 `json:"replicas"`
		ReadyReplicas          int32 `json:"readyReplicas"`
		UpdatedReplicas        int32 `json:"updatedReplicas"`
		AvailableReplicas      int32 `json:"availableReplicas"`
		DesiredNumberScheduled int32 `json:"desiredNumberScheduled"`
		NumberReady            int32 `json:"numberReady"`
		UpdatedNumberScheduled int32 `json:"updatedNumberScheduled"`
		NumberAvailable        int32 `json:"numberAvailable"`
	} `json:"status"`
}

func (c *Client) listWorkloadKind(ctx context.Context, kind, resource, namespace, labelSelector string) ([]envelope.K8sWorkloadSummary, error) {
	path := nsListPath("/apis/apps/v1", resource, namespace)
	if labelSelector != "" {
		path += "?labelSelector=" + url.QueryEscape(labelSelector)
	}
	var raw struct {
		Items []rawWorkloadItem `json:"items"`
	}
	if err := c.getJSON(ctx, path, &raw); err != nil {
		return nil, err
	}
	out := make([]envelope.K8sWorkloadSummary, 0, len(raw.Items))
	for _, it := range raw.Items {
		out = append(out, toWorkloadSummary(kind, it))
	}
	return out, nil
}

func toWorkloadSummary(kind string, it rawWorkloadItem) envelope.K8sWorkloadSummary {
	desired := int32(1)
	if it.Spec.Replicas != nil {
		desired = *it.Spec.Replicas
	}
	ready := it.Status.ReadyReplicas
	updated := it.Status.UpdatedReplicas
	available := it.Status.AvailableReplicas
	if kind == "DaemonSet" {
		desired = it.Status.DesiredNumberScheduled
		ready = it.Status.NumberReady
		updated = it.Status.UpdatedNumberScheduled
		available = it.Status.NumberAvailable
	}
	images := make([]string, 0, len(it.Spec.Template.Spec.Containers))
	for _, ctr := range it.Spec.Template.Spec.Containers {
		if ctr.Image != "" {
			images = append(images, ctr.Image)
		}
	}
	return envelope.K8sWorkloadSummary{
		Kind:      kind,
		Namespace: it.Metadata.Namespace,
		Name:      it.Metadata.Name,
		Ready:     ready,
		Desired:   desired,
		Updated:   updated,
		Available: available,
		Images:    images,
		StackName: it.Metadata.Labels[StackLabelKey],
		Labels:    it.Metadata.Labels,
		CreatedAt: parseK8sTime(it.Metadata.CreationTimestamp),
	}
}

// GetWorkload 获取单个工作负载的详情、容器列表、清洗后的 YAML 及最近事件。
func (c *Client) GetWorkload(ctx context.Context, ref envelope.K8sWorkloadRef) (envelope.K8sWorkloadDetail, error) {
	kind, resource, err := normalizeWorkloadKind(ref.Kind)
	if err != nil {
		return envelope.K8sWorkloadDetail{}, err
	}
	path := fmt.Sprintf("/apis/apps/v1/namespaces/%s/%s/%s",
		url.PathEscape(ref.Namespace), resource, url.PathEscape(ref.Name))
	rawBytes, err := c.doRaw(ctx, "GET", path, "", "application/json", nil)
	if err != nil {
		return envelope.K8sWorkloadDetail{}, err
	}
	var item rawWorkloadItem
	if err := json.Unmarshal(rawBytes, &item); err != nil {
		return envelope.K8sWorkloadDetail{}, err
	}
	containers := make([]envelope.K8sContainerSpec, 0, len(item.Spec.Template.Spec.Containers))
	for _, ctr := range item.Spec.Template.Spec.Containers {
		containers = append(containers, envelope.K8sContainerSpec{Name: ctr.Name, Image: ctr.Image})
	}
	events, _ := c.listObjectEvents(ctx, ref.Namespace, kind, ref.Name)
	return envelope.K8sWorkloadDetail{
		K8sWorkloadSummary: toWorkloadSummary(kind, item),
		Selector:           item.Spec.Selector.MatchLabels,
		Containers:         containers,
		YAML:               jsonToCleanYAML(rawBytes),
		Events:             events,
	}, nil
}

// ListPods 列出指定（或全部）命名空间下的 Pod，并尽力叠加 metrics-server 用量。
func (c *Client) ListPods(ctx context.Context, namespace string) (envelope.K8sPodListResult, error) {
	return c.listPodsFiltered(ctx, namespace, "")
}

type rawPodItem struct {
	Metadata struct {
		Name              string            `json:"name"`
		Namespace         string            `json:"namespace"`
		Labels            map[string]string `json:"labels"`
		CreationTimestamp string            `json:"creationTimestamp"`
		DeletionTimestamp string            `json:"deletionTimestamp"`
	} `json:"metadata"`
	Spec struct {
		NodeName   string `json:"nodeName"`
		Containers []struct {
			Name  string `json:"name"`
			Image string `json:"image"`
		} `json:"containers"`
	} `json:"spec"`
	Status struct {
		Phase             string `json:"phase"`
		Reason            string `json:"reason"`
		PodIP             string `json:"podIP"`
		HostIP            string `json:"hostIP"`
		ContainerStatuses []struct {
			Name         string `json:"name"`
			Image        string `json:"image"`
			Ready        bool   `json:"ready"`
			RestartCount int32  `json:"restartCount"`
			State        struct {
				Running *struct{} `json:"running"`
				Waiting *struct {
					Reason string `json:"reason"`
				} `json:"waiting"`
				Terminated *struct {
					Reason string `json:"reason"`
				} `json:"terminated"`
			} `json:"state"`
		} `json:"containerStatuses"`
	} `json:"status"`
}

func (c *Client) listPodsFiltered(ctx context.Context, namespace, labelSelector string) (envelope.K8sPodListResult, error) {
	path := nsListPath("/api/v1", "pods", namespace)
	if labelSelector != "" {
		path += "?labelSelector=" + url.QueryEscape(labelSelector)
	}
	var raw struct {
		Items []rawPodItem `json:"items"`
	}
	if err := c.getJSON(ctx, path, &raw); err != nil {
		return envelope.K8sPodListResult{}, err
	}
	metricsMap := c.fetchPodMetrics(ctx, namespace)
	pods := make([]envelope.K8sPodSummary, 0, len(raw.Items))
	for _, it := range raw.Items {
		s := toPodSummary(it)
		if m, ok := metricsMap[s.Namespace+"/"+s.Name]; ok {
			s.CPUUsageMilli = m.cpuMilli
			s.MemoryBytes = m.memBytes
		}
		pods = append(pods, s)
	}
	sort.Slice(pods, func(i, j int) bool {
		if pods[i].Namespace != pods[j].Namespace {
			return pods[i].Namespace < pods[j].Namespace
		}
		return pods[i].Name < pods[j].Name
	})
	return envelope.K8sPodListResult{Pods: pods}, nil
}

func toPodSummary(it rawPodItem) envelope.K8sPodSummary {
	statusText := it.Status.Phase
	if it.Status.Reason != "" {
		statusText = it.Status.Reason
	}
	if it.Metadata.DeletionTimestamp != "" {
		statusText = "Terminating"
	}
	readyCount := 0
	var restarts int32
	csMap := make(map[string]envelope.K8sPodContainerStatus, len(it.Status.ContainerStatuses))
	for _, cs := range it.Status.ContainerStatuses {
		if cs.Ready {
			readyCount++
		}
		restarts += cs.RestartCount
		st := envelope.K8sPodContainerStatus{
			Name:         cs.Name,
			Image:        cs.Image,
			Ready:        cs.Ready,
			RestartCount: cs.RestartCount,
			State:        "waiting",
		}
		switch {
		case cs.State.Running != nil:
			st.State = "running"
		case cs.State.Waiting != nil:
			st.State = "waiting"
			st.Reason = cs.State.Waiting.Reason
			if st.Reason != "" && it.Metadata.DeletionTimestamp == "" {
				statusText = st.Reason
			}
		case cs.State.Terminated != nil:
			st.State = "terminated"
			st.Reason = cs.State.Terminated.Reason
			if st.Reason != "" && statusText != "Running" && it.Metadata.DeletionTimestamp == "" {
				statusText = st.Reason
			}
		}
		csMap[cs.Name] = st
	}
	containers := make([]envelope.K8sPodContainerStatus, 0, len(it.Spec.Containers))
	for _, spec := range it.Spec.Containers {
		if st, ok := csMap[spec.Name]; ok {
			containers = append(containers, st)
		} else {
			containers = append(containers, envelope.K8sPodContainerStatus{
				Name: spec.Name, Image: spec.Image, State: "waiting",
			})
		}
	}
	return envelope.K8sPodSummary{
		Namespace:  it.Metadata.Namespace,
		Name:       it.Metadata.Name,
		Phase:      it.Status.Phase,
		Status:     statusText,
		ReadyCount: readyCount,
		TotalCount: len(it.Spec.Containers),
		Restarts:   restarts,
		NodeName:   it.Spec.NodeName,
		PodIP:      it.Status.PodIP,
		HostIP:     it.Status.HostIP,
		StackName:  it.Metadata.Labels[StackLabelKey],
		Containers: containers,
		CreatedAt:  parseK8sTime(it.Metadata.CreationTimestamp),
	}
}

// GetPod 获取单个 Pod 详情、YAML 与最近事件。
func (c *Client) GetPod(ctx context.Context, ref envelope.K8sPodRef) (envelope.K8sPodDetail, error) {
	path := fmt.Sprintf("/api/v1/namespaces/%s/pods/%s", url.PathEscape(ref.Namespace), url.PathEscape(ref.Name))
	rawBytes, err := c.doRaw(ctx, "GET", path, "", "application/json", nil)
	if err != nil {
		return envelope.K8sPodDetail{}, err
	}
	var item rawPodItem
	if err := json.Unmarshal(rawBytes, &item); err != nil {
		return envelope.K8sPodDetail{}, err
	}
	events, _ := c.listObjectEvents(ctx, ref.Namespace, "Pod", ref.Name)
	return envelope.K8sPodDetail{
		K8sPodSummary: toPodSummary(item),
		Labels:        item.Metadata.Labels,
		YAML:          jsonToCleanYAML(rawBytes),
		Events:        events,
	}, nil
}

// PodLogs 拉取 Pod 指定容器的日志尾部（受行数与字节上限双重保护）。
func (c *Client) PodLogs(ctx context.Context, req envelope.K8sPodLogsPayload) (envelope.K8sPodLogsResult, error) {
	tail := req.TailLines
	if tail <= 0 {
		tail = defaultPodLogTail
	}
	if tail > maxPodLogTail {
		tail = maxPodLogTail
	}
	q := url.Values{}
	q.Set("tailLines", strconv.Itoa(tail))
	q.Set("limitBytes", strconv.Itoa(maxPodLogBytes))
	if req.Container != "" {
		q.Set("container", req.Container)
	}
	if req.Previous {
		q.Set("previous", "true")
	}
	if req.Timestamps {
		q.Set("timestamps", "true")
	}
	path := fmt.Sprintf("/api/v1/namespaces/%s/pods/%s/log?%s",
		url.PathEscape(req.Namespace), url.PathEscape(req.Name), q.Encode())
	text, err := c.getText(ctx, path)
	if err != nil {
		return envelope.K8sPodLogsResult{}, err
	}
	truncated := len(text) >= maxPodLogBytes
	text = strings.TrimRight(text, "\r\n")
	var lines []string
	if text != "" {
		lines = strings.Split(text, "\n")
	}
	return envelope.K8sPodLogsResult{
		Lines:     lines,
		Truncated: truncated,
		Container: req.Container,
	}, nil
}

func nsListPath(prefix, resource, namespace string) string {
	if strings.TrimSpace(namespace) != "" {
		return fmt.Sprintf("%s/namespaces/%s/%s", prefix, url.PathEscape(namespace), resource)
	}
	return fmt.Sprintf("%s/%s", prefix, resource)
}

func extractNodeRoles(labels map[string]string) []string {
	var roles []string
	for k := range labels {
		if strings.HasPrefix(k, "node-role.kubernetes.io/") {
			r := strings.TrimPrefix(k, "node-role.kubernetes.io/")
			if r != "" {
				roles = append(roles, r)
			}
		}
	}
	if len(roles) == 0 {
		return []string{"worker"}
	}
	sort.Strings(roles)
	return roles
}

func parseK8sTime(raw string) int64 {
	if raw == "" {
		return 0
	}
	t, err := time.Parse(time.RFC3339, raw)
	if err != nil {
		return 0
	}
	return t.Unix()
}

// jsonToCleanYAML 把 K8s 对象 JSON 转成可读 YAML，并裁掉噪音字段 managedFields。
func jsonToCleanYAML(raw []byte) string {
	var obj map[string]any
	if err := json.Unmarshal(raw, &obj); err != nil {
		return ""
	}
	if meta, ok := obj["metadata"].(map[string]any); ok {
		delete(meta, "managedFields")
	}
	out, err := yaml.Marshal(obj)
	if err != nil {
		return ""
	}
	return string(out)
}

func normalizeWorkloadKind(kind string) (canonical, resource string, err error) {
	switch strings.ToLower(strings.TrimSpace(kind)) {
	case "deployment", "deployments":
		return "Deployment", "deployments", nil
	case "statefulset", "statefulsets":
		return "StatefulSet", "statefulsets", nil
	case "daemonset", "daemonsets":
		return "DaemonSet", "daemonsets", nil
	default:
		return "", "", fmt.Errorf("%w: 不支持的工作负载类型 %q（仅支持 Deployment / StatefulSet / DaemonSet）", ErrBadRequest, kind)
	}
}
