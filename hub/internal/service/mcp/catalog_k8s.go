package mcp

import "net/http"

const (
	catalogK8sBase      = catalogAgent + "/k8s"
	catalogK8sWorkload  = catalogK8sBase + "/workloads/{kind}/{namespace}/{name}"
	catalogK8sPod       = catalogK8sBase + "/pods/{namespace}/{name}"
	catalogK8sStack     = catalogK8sBase + "/stacks/{name}"
)

// catalogK8s 注册精简、高价值的 Kubernetes / K3s MCP 工具集。
// 不把 Secret 明文读取暴露给 MCP，避免凭据进入大模型上下文。
func catalogK8s() []Tool {
	nsQuery := catalogString("namespace", "可选命名空间，留空表示查询全部命名空间。", false, 0, 128)
	nsPath := catalogString("namespace", "Kubernetes 命名空间。", true, 1, 128)
	kindPath := catalogPattern("kind", "工作负载类型（Deployment / StatefulSet / DaemonSet）。", "^(Deployment|StatefulSet|DaemonSet)$", true, 1, 32)
	resName := catalogString("name", "资源名称。", true, 1, 256)
	stackName := catalogPattern("name", "K8s YAML 编排名称，以小写字母或数字开头。", "^[a-z0-9][a-z0-9_-]*$", true, 1, 64)

	return []Tool{
		catalogTool("k8s_list_nodes", "列出 Kubernetes/K3s 集群节点状态、角色、版本与 CPU/内存用量。", http.MethodGet, catalogK8sBase+"/nodes", true, false, nil, nil,
			catalogAgentID()),
		catalogTool("k8s_list_workloads", "列出 Kubernetes/K3s 集群中的 Deployment / StatefulSet / DaemonSet 工作负载。", http.MethodGet, catalogK8sBase+"/workloads", true, false, []string{"namespace"}, nil,
			catalogAgentID(), nsQuery),
		catalogTool("k8s_list_pods", "列出 Kubernetes/K3s 集群中的 Pod 状态、节点、重启次数与容器列表。", http.MethodGet, catalogK8sBase+"/pods", true, false, []string{"namespace"}, nil,
			catalogAgentID(), nsQuery),
		catalogTool("k8s_get_pod_logs", "读取指定 Pod 容器的日志尾部，用于排查启动失败与运行异常。", http.MethodGet, catalogK8sPod+"/logs", true, false, []string{"container", "tail", "previous"}, nil,
			catalogAgentID(), nsPath, resName,
			catalogString("container", "容器名；多容器 Pod 建议指定，单容器可留空。", false, 0, 128),
			catalogInteger("tail", "返回末尾行数，默认 200，上限 5000。", false, 1, 5000),
			catalogBool("previous", "设为 true 读取上一次崩溃退出的容器日志。")),
		catalogTool("k8s_exec_pod", "在指定 Pod 容器内一次性执行一条非交互命令（高危，需管理权限）。", http.MethodPost, catalogK8sPod+"/exec", false, true, nil, nil,
			catalogAgentID(), nsPath, resName,
			catalogString("container", "容器名，单容器 Pod 可留空。", false, 0, 128),
			catalogStringArray("command", "完整命令向量，例如 [\"ls\",\"-la\",\"/app\"]。", true, 1, 64, 4096),
			catalogInteger("timeout_sec", "超时秒数（1-120，默认 30）。", false, 1, 120)),
		catalogTool("k8s_restart_workload", "触发指定工作负载滚动重启（rollout restart）。", http.MethodPost, catalogK8sWorkload+"/restart", false, false, nil, nil,
			catalogAgentID(), kindPath, nsPath, resName),
		catalogTool("k8s_scale_workload", "调整 Deployment / StatefulSet 期望副本数。", http.MethodPost, catalogK8sWorkload+"/scale", false, false, nil, nil,
			catalogAgentID(), kindPath, nsPath, resName,
			catalogInteger("replicas", "目标副本数（0-500）。", true, 0, 500)),
		catalogTool("k8s_list_stacks", "列出由 Arkade 托管的 K8s YAML 应用编排。", http.MethodGet, catalogK8sBase+"/stacks", true, false, nil, nil,
			catalogAgentID()),
		catalogTool("k8s_create_stack", "在 Arkade 创建 K8s YAML 应用编排（可选立即 Server-Side Apply 部署）。", http.MethodPost, catalogK8sBase+"/stacks", false, false, nil, nil,
			catalogAgentID(), stackName,
			catalogString("namespace", "默认命名空间（留空默认 default）。", false, 0, 128),
			catalogString("content", "完整多文档 Kubernetes YAML（最多 1 MiB）。不要在 MCP 提交明文密钥。", true, 1, 1<<20),
			catalogBool("apply", "设为 true 创建后立即部署到集群。"),
			catalogString("note", "可选版本备注。", false, 0, 256)),
		catalogTool("k8s_apply_stack", "将 Arkade 托管的 K8s YAML 编排通过 Server-Side Apply 部署到集群。", http.MethodPost, catalogK8sStack+"/apply", false, false, nil, nil,
			catalogAgentID(), stackName),
	}
}
