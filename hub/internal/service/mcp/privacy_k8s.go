package mcp

// k8sPublicFields 为每个 K8s MCP 工具定义显式白名单响应字段，避免未来接口新增敏感字段意外泄漏。
func k8sPublicFields(tool string) []string {
	switch tool {
	case "arkade_k8s_list_nodes":
		return []string{
			"agent_id", "metrics_available",
			"nodes.name", "nodes.roles.[]", "nodes.status", "nodes.unschedulable",
			"nodes.internal_ip", "nodes.kubelet_version", "nodes.cpu_capacity", "nodes.memory_capacity",
			"nodes.cpu_usage_milli", "nodes.cpu_capacity_milli", "nodes.memory_usage_bytes", "nodes.memory_cap_bytes",
			"nodes.metrics_available",
		}
	case "arkade_k8s_list_workloads":
		return []string{
			"agent_id",
			"workloads.kind", "workloads.namespace", "workloads.name",
			"workloads.ready", "workloads.desired", "workloads.updated", "workloads.available",
			"workloads.images.[]", "workloads.stack_name", "workloads.created_at",
		}
	case "arkade_k8s_list_pods":
		return []string{
			"agent_id",
			"pods.namespace", "pods.name", "pods.phase", "pods.status",
			"pods.ready_count", "pods.total_count", "pods.restarts", "pods.node_name", "pods.pod_ip", "pods.stack_name",
			"pods.cpu_usage_milli", "pods.memory_bytes", "pods.created_at",
			"pods.containers.name", "pods.containers.image", "pods.containers.ready",
			"pods.containers.state", "pods.containers.reason", "pods.containers.restart_count",
		}
	case "arkade_k8s_get_pod_logs":
		return []string{"lines.[]", "truncated", "container"}
	case "arkade_k8s_exec_pod":
		return []string{
			"result.exit_code", "result.stdout", "result.stderr",
			"result.truncated", "result.timed_out", "result.duration_ms",
		}
	case "arkade_k8s_restart_workload", "arkade_k8s_scale_workload":
		return []string{"ok", "message"}
	case "arkade_k8s_list_stacks":
		return []string{
			"agent_id",
			"stacks.name", "stacks.namespace", "stacks.version", "stacks.active_revision",
			"stacks.last_status", "stacks.last_error", "stacks.applied_at", "stacks.updated_at",
		}
	case "arkade_k8s_create_stack", "arkade_k8s_apply_stack":
		return []string{
			"stack.name", "stack.namespace", "stack.version", "stack.last_status", "stack.last_error", "stack.applied_at",
			"applied.api_version", "applied.kind", "applied.namespace", "applied.name", "applied.status",
		}
	default:
		return nil
	}
}
