package mcp

import "net/http"

const (
	catalogStackList = catalogAgent + "/stacks"
	catalogStack     = catalogStackList + "/{name}"
	catalogStackTask = catalogStack + "/operation-tasks"
)

func catalogStacks() []Tool {
	stack := func(fields ...catalogField) []catalogField {
		return append([]catalogField{catalogAgentID(), catalogStackName("name")}, fields...)
	}
	return []Tool{
		catalogTool("list_stacks", "列出指定服务器的已纳管编排和发现的外部 Compose 项目。", http.MethodGet, catalogStackList, true, false, nil, nil, catalogAgentID()),
		catalogTool("get_stack", "查看已纳管编排的状态、版本、配置哈希、profiles（可用/已启用）及关联容器。注意：服务器直接修改编排文件会自动同步回 Hub 并递增 version。", http.MethodGet, catalogStack, true, false, nil, nil, stack()...),
		catalogTool("get_stack_config", "读取已纳管编排保存的原始 Compose YAML 和版本，不展开变量，不返回 .env。", http.MethodGet, catalogStack+"/config", true, false, nil, nil, stack()...),
		catalogTool("get_stack_env_keys", "查看已纳管编排 .env 中已定义的环境变量名列表与当前版本，只返回变量名，绝不返回实际变量内容。", http.MethodGet, catalogStack+"/env", true, false, nil, nil, stack()...),
		catalogTool("patch_stack_env", "按键新增、修改或删除已纳管编排的 .env 环境变量，保留未指定项；只保存，不部署。updates 用于新增或修改，deletes 用于删除（二者至少传一项且不能包含同名键）。传入当前编排版本，只返回新版本及变更/删除的键名，绝不返回变量值。", http.MethodPatch, catalogStack+"/env", false, false, nil, nil, stack(
			catalogInteger("version", "当前编排版本。", true, 1, 0),
			catalogField{"updates", map[string]any{"type": "object", "description": "要新增或修改的环境变量键值对（最多 128 项）。", "minProperties": 1, "maxProperties": 128, "propertyNames": map[string]any{"pattern": "^[A-Za-z_][A-Za-z0-9_]*$"}, "additionalProperties": map[string]any{"type": "string"}}, false},
			catalogField{"deletes", map[string]any{"type": "array", "description": "要删除的环境变量名列表（最多 128 项）。", "minItems": 1, "maxItems": 128, "items": map[string]any{"type": "string", "pattern": "^[A-Za-z_][A-Za-z0-9_]*$"}}, false})...),
		catalogTool("create_stack", "创建编排并立即尝试部署；可能拉取镜像、创建容器、挂载卷和暴露端口。若服务声明了 profiles 可传入 profiles（会写入 .env 的 COMPOSE_PROFILES）。检查 sync_ok 与失败时的 error 字段；Hub 保存成功不代表部署成功。", http.MethodPost, catalogStackList, false, false, nil, nil,
			catalogAgentID(), catalogStackName("name"), catalogComposeContent(), catalogEnvContent("可选的 .env 文件正文，最多 1 MiB。"), catalogProfiles("可选：要启用的 Compose profiles（会自动写入 .env 的 COMPOSE_PROFILES，传空数组表示清空）。")),
		catalogTool("update_and_deploy_stack", "按读取到的 version 保存新配置并异步部署（compose up）；可能替换容器和网络、中断服务。部署失败时配置可能已经保存；用原 request_id 重试同一请求。服务器手动修改编排文件会自动同步回 Hub 并推进 version，若报 conflict 请查看 details.current_version 并重新读取配置。用 arkade_get_stack_operation 查询进度与脱敏输出。", http.MethodPost, catalogStackTask, false, true, nil, map[string]any{"action": "up"},
			stack(catalogRequestID(), catalogComposeContent(), catalogEnvContent("省略保留旧 .env；空字符串清空 .env。"), catalogInteger("version", "读取该项目时返回的当前版本。", true, 1, 0), catalogConfigHash("expected_config_hash", "可选的当前配置哈希，用于额外冲突检测。", false), catalogProfiles("可选：要启用的 Compose profiles（写入 .env 的 COMPOSE_PROFILES；空数组清空）。"))...),
		catalogTool("delete_stack", "下线并删除编排及其 Hub 记录；容器和项目网络会移除，启用 remove_volumes 可永久删除项目卷数据。", http.MethodDelete, catalogStack, false, true, []string{"remove_volumes"}, nil,
			stack(catalogBool("remove_volumes", "同时删除项目卷；默认保留。"))...),
		catalogTool("start_stack_operation", "提交指定编排的异步运维任务。up 启动或重建已保存编排；stop/restart/down/rebuild 会中断服务，down 可删除卷；rebuild 按当前本地镜像强制重建容器（不主动拉取新镜像）；pull 只更新本地镜像而不动容器；deploy 先检查镜像有无新版本、仅在有更新时拉取并重建对应服务（无更新时一个容器都不动）；backup 会在服务器写入归档。用 arkade_get_stack_operation 查询进度与脱敏输出。", http.MethodPost, catalogStackTask, false, true, nil, nil,
			stack(catalogRequestID(), catalogField{"action", map[string]any{"type": "string", "enum": []string{"up", "down", "stop", "restart", "pull", "deploy", "rebuild", "backup"}, "description": "选择 Compose 运维动作。up 用于启动/重新部署已保存编排；rebuild 按本地镜像强制重建容器（不主动拉取新镜像）；pull 只拉镜像不动容器；deploy 仅在镜像有更新时拉取并重建。"}, true},
				catalogField{"services", map[string]any{"type": "array", "items": map[string]any{"type": "string", "minLength": 1}, "description": "仅 stop/restart 可指定服务；省略则操作整个项目。"}, false},
				catalogProfiles("可选：本次运维操作启用的 Compose profiles（backup 不支持）。"),
				catalogBool("remove_volumes", "仅 down 可选；启用可永久删除项目卷，默认保留。"), catalogBool("include_volumes", "仅 backup 可选；把卷数据也写入备份归档。"))...),
		catalogTool("get_stack_operation", "查询指定项目的异步运维任务状态、退出码、已脱敏增量输出及失败摘要（error / error_summary）。传入上次返回的 next_cursor 作为 after 可增量读取后续输出。", http.MethodGet, catalogStackTask+"/{taskID}", true, false, []string{"after"}, nil,
			stack(catalogPattern("taskID", "任务返回的 task_id。", "^[A-Za-z0-9_-]+$", true, 8, 128), catalogInteger("after", "增量输出游标，传入上次返回的 next_cursor；首次可省略或传 0。", false, 0, 0))...),
	}
}

func catalogRequestID() catalogField {
	return catalogPattern("request_id", "幂等请求标识，建议新任务使用 UUID；仅重试完全相同的请求时复用。", "^[A-Za-z0-9_-]+$", true, 8, 128)
}

func catalogProfiles(desc string) catalogField {
	return catalogField{
		name: "profiles",
		schema: map[string]any{
			"type":        "array",
			"description": desc,
			"maxItems":    32,
			"items": map[string]any{
				"type":      "string",
				"minLength": 1,
				"maxLength": 64,
				"pattern":   "^[A-Za-z0-9][A-Za-z0-9_.-]{0,63}$",
			},
		},
		required: false,
	}
}
