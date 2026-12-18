// Package audit 定义操作审计的动作标识与中文名映射。
//
// 为什么单独成包而不是散在 httpx 里：动作标识是审计数据的一部分，
// 一旦写入数据库就固定下来了（历史记录里存的是字符串）。
// 放在独立包里，写入方、查询接口、将来的报表导出都引用同一份常量，
// 不会出现"某处手打 container.stop、另一处写 container.Stop"导致
// 同一个动作在审计里分裂成两条不同的记录。
package audit

// 动作标识。
//
// 命名统一用 `域.动作` 形式：
//   - 域与协议方法名（container.* / compose.*）大致对应，便于和 Agent 日志对照；
//   - 但**不直接复用协议方法名**。协议是机器间契约，改名时不应该
//     连带改写历史审计记录；而审计是给人看的、面向业务的分类。
//
// 特别注意 stack.action 这个"合并项"：编排的 down/stop/restart/pull/
// rebuild/remove/backup/logs/ps 在协议层是 9 个方法，但对审计来说
// 用户视角只是"对某个编排做了一次操作"。若拆成 9 个动作，
// 审计列表会变得难以浏览，而且用户关心的往往是"谁动了我的编排"
// 而不是具体哪个子动作——子动作放进 detail 字段即可。
const (
	// 容器
	ActionContainerStart   = "container.start"
	ActionContainerStop    = "container.stop"
	ActionContainerRestart = "container.restart"
	ActionContainerRemove  = "container.remove"
	// ActionContainerRecreate 重建容器：销毁旧容器对象并新建同名容器。
	// 单列一条审计动作而不是复用 remove+start，是因为它的实际影响
	// （镜像可能已更新、容器 ID 变化、日志断开）无法从 remove+start 的组合看出来。
	ActionContainerRecreate = "container.recreate"
	// ActionContainerExec 在容器内执行命令。
	//
	// 单列一条：这是"能直接改动容器内数据/进程"的能力，与启停的后果不在一个量级。
	// **命令正文绝不进审计**——命令里可能带口令（`mysql -p...`）、
	// 内网地址或临时 token，而审计表会被导出与备份带走。
	// target 只记容器 ID，谁在什么时候执行过命令已经足够追溯。
	ActionContainerExec = "container.exec"
	// ActionContainerTerminal 打开容器交互式 PTY 终端会话。
	// 只记录会话开启与目标容器，绝不记录按键输入或终端输出正文。
	ActionContainerTerminal = "container.terminal"

	// 编排
	ActionStackCreate   = "stack.create"
	ActionStackUpdate   = "stack.update"
	ActionStackDelete   = "stack.delete"
	ActionStackUnmanage = "stack.unmanage"
	ActionStackAction   = "stack.action"
	ActionStackDraft   = "stack.draft"
	ActionStackPreview = "stack.preview"
	ActionStackAdopt   = "stack.adopt"
	// ActionStackRetryAdopt 是"重新扫描外部项目的自动接管"。
	//
	// 与 ActionStackAdopt 分开：那个表示**真的登记了配置**，这个只清掉
	// 自动发现的结论、什么都不写。混成一个动作会让审计看不出
	// "这次到底有没有改动编排记录"。
	ActionStackRetryAdopt = "stack.retry_adopt"
	ActionStackCopyConfig = "stack.copy_config"
	// ActionStackMigrate 是跨服务器迁移整个编排（配置 + 镜像 + 可选数据卷）。
	//
	// ============================ 为什么单独一个动作而不是并入 stack.action ============================
	// stack.action 表达的是"对某个编排做了一次操作"（在那个服务器上）。
	// 迁移的语义完全不同：它跨两台服务器、会在目标上**创建**编排、
	// 可能搬几十 GB 数据。财务/合规视角看这是两件事，
	// 混在一起会让"这台机器上发生过什么"的查询失真。
	//
	// 与 ActionImageMigrate 的区别：那个是单个镜像的搬运，
	// 这个是整个编排（含镜像与卷）。两者会在同一次操作里同时出现，
	// 因此不能共用同一个动作名。
	ActionStackMigrate              = "stack.migrate"
	ActionStackBackupRestore        = "stack.backup_restore"
	ActionStackBackupImport         = "stack.backup_import"
	ActionStackBackupDelete         = "stack.backup_delete"
	ActionStackBackupSchedule       = "stack.backup_schedule"
	ActionStackBackupScheduleDelete = "stack.backup_schedule_delete"
	ActionStackDriftResolve     = "stack.drift_resolve"
	ActionStackRollback         = "stack.rollback"
	ActionStackMigratePreflight = "stack.migrate_preflight"
	ActionStackMigrateCleanup   = "stack.migrate_cleanup"

	// 资源
	ActionImagePull     = "image.pull"
	ActionImageExport   = "image.export"
	ActionImageImport   = "image.import"
	ActionImageMigrate  = "image.migrate"
	ActionImageCancel   = "image.cancel"
	ActionImageRemove   = "image.remove"
	ActionImageTag      = "image.tag"
	ActionNetworkCreate     = "network.create"
	ActionNetworkRemove     = "network.remove"
	ActionNetworkConnect    = "network.connect"
	ActionNetworkDisconnect = "network.disconnect"
	ActionVolumeCreate  = "volume.create"
	ActionVolumeRemove  = "volume.remove"
	ActionVolumeFiles   = "volume.files"

	// 服务器
	ActionAgentUpdate  = "agent.update"
	ActionAgentDelete  = "agent.delete"
	ActionAgentDisable = "agent.disable"
	ActionAgentEnable  = "agent.enable"
	// 预创建服务器与重置接入密钥。
	//
	// 这两个动作的审计里**绝不能出现 token 或其摘要**：
	// 审计表会被非 admin 用户读到自己的记录、也会被导出与备份带走，
	// 密钥一旦落进审计就等于永久泄漏（备份里已有副本，无法撤回）。
	ActionAgentCreate     = "agent.create"
	ActionAgentTokenReset = "agent.token_reset"
	// ActionAgentTokenRenew 是"还没接入的服务器换发一把新密钥"。
	//
	// 与 token_reset 分开记录：那条会断开在线服务器，这条只在服务器从未接入时发生，
	// 排查问题时两者的严重程度完全不同，混在一个动作里会让审计看起来更吓人。
	ActionAgentTokenRenew = "agent.token_renew"
	// ActionAgentSelfUpdate 是"让这台服务器更新自己的组件镜像"。
	//
	// 单独立一个动作而不是复用 agent.update：前者改的是 Hub 里的登记信息，
	// 后者会重建目标机器上的容器（对「本机」而言就是重启 Hub 自己），
	// 后果完全不同，混在一起排查时无法区分。
	ActionAgentSelfUpdate = "agent.self_update"

	// 用户与用户组
	ActionUserCreate  = "user.create"
	ActionUserUpdate  = "user.update"
	ActionUserDelete  = "user.delete"
	ActionUserLogin   = "user.login"
	ActionUserLogout  = "user.logout"
	ActionGroupCreate = "group.create"
	ActionGroupUpdate = "group.update"
	ActionGroupDelete = "group.delete"

	// 监控
	// ActionMonitorUpdate 是"修改监控渠道配置"。
	//
	// ============================ 为什么必须留痕 ============================
	// 监控配置里含有告警接收人的手机号/邮箱与第三方渠道密钥。
	// 谁在什么时候把告警改到了别处，是安全事件里首先要回答的问题；
	// 而这类改动没有任何可见的业务反应，不写审计就完全查不到。
	// **配置正文绝不进审计**：detail 只记路由，请求体里的密钥一律不落库。
	ActionMonitorUpdate = "monitor.update"
	// ActionMonitorTest 是"发送一条测试告警"。
	//
	// 与 update 分开：它不改配置，但会**真的向配置里的接收人发消息**。
	// 用户收到莫名其妙的测试消息时，审计要能指出是谁触发的。
	ActionMonitorTest = "monitor.test"

	// 镜像仓库统一授权（02 规格第 5 节）
	// 密码/访问令牌永不进入审计，只记录管理动作与拉取时的凭据使用归档。
	ActionRegistryCreate = "registry.create"
	ActionRegistryUpdate = "registry.update"
	ActionRegistryDelete = "registry.delete"
	ActionRegistryUse    = "registry.use"

	// 可观测性（OpenTelemetry OTLP/HTTP）上报配置。
	// 请求体中的 Authorization 鉴权头永不进审计，只记录修改事件。
	ActionTelemetryUpdate = "telemetry.update"

	// Kubernetes / K3s 集群操作（遵循 域.动作 单点号命名规范）
	ActionK8sWorkloadScale   = "k8s.workload_scale"
	ActionK8sWorkloadRestart = "k8s.workload_restart"
	ActionK8sWorkloadImage   = "k8s.workload_image"
	ActionK8sPodDelete       = "k8s.pod_delete"
	ActionK8sPodExec         = "k8s.pod_exec"
	ActionK8sPodTerminal     = "k8s.pod_terminal"
	ActionK8sStackCreate     = "k8s.stack_create"
	ActionK8sStackUpdate     = "k8s.stack_update"
	ActionK8sStackApply      = "k8s.stack_apply"
	ActionK8sStackRollback   = "k8s.stack_rollback"
	ActionK8sStackDelete     = "k8s.stack_delete"
	ActionK8sStackAdopt      = "k8s.stack_adopt"
	ActionK8sStackPreview    = "k8s.stack_preview"
	ActionK8sNodeCordon      = "k8s.node_cordon"
	ActionK8sNodeDrain       = "k8s.node_drain"
	ActionK8sNodeDelete      = "k8s.node_delete"
	ActionK8sNodeLabels      = "k8s.node_labels"
)

// 结果取值。
const (
	ResultSuccess = "success"
	ResultFailed  = "failed"
)

// labels 是动作标识到中文名的映射。
//
// 为什么中文名由后端提供而不是让前端维护一份字典：
// 前端字典与后端常量分处两个仓库文件，新增动作时几乎必然漏改其中一份，
// 表现为审计列表上冒出 `container.remove` 这样的原始标识。
// 由后端在响应里带 action_label，前端零维护，且新旧动作永远一致。
var labels = map[string]string{
	ActionContainerStart:    "启动容器",
	ActionContainerStop:     "停止容器",
	ActionContainerRestart:  "重启容器",
	ActionContainerRemove:   "删除容器",
	ActionContainerRecreate: "重建容器",
	ActionContainerExec:     "在容器内执行命令",
	ActionContainerTerminal: "打开容器交互终端",

	ActionStackCreate:     "创建编排",
	ActionStackUpdate:     "修改编排",
	ActionStackDelete:     "删除编排",
	ActionStackUnmanage:   "解除编排纳管",
	ActionStackAction:     "操作编排",
	ActionStackDraft:      "保存外部编排草稿",
	ActionStackPreview:    "预检外部编排登记",
	ActionStackAdopt:      "登记外部编排",
	ActionStackRetryAdopt: "重试外部编排自动接管",
	ActionStackCopyConfig:    "复制编排配置",
	ActionStackMigrate:       "迁移容器编排",
	ActionStackBackupRestore: "恢复编排备份",
	ActionStackBackupImport:  "上传恢复编排备份",
	ActionStackBackupDelete:  "删除编排备份",
	ActionStackDriftResolve:     "解决编排配置漂移",
	ActionStackRollback:         "回滚编排配置版本",
	ActionStackMigratePreflight: "预检容器编排迁移",
	ActionStackMigrateCleanup:       "清理迁移失败残留",
	ActionStackBackupSchedule:       "配置编排定时备份",
	ActionStackBackupScheduleDelete: "删除编排定时备份",

	ActionImagePull:     "提交镜像拉取",
	ActionImageExport:   "提交镜像导出",
	ActionImageImport:   "提交镜像导入",
	ActionImageMigrate:  "提交镜像迁移",
	ActionImageCancel:   "取消镜像任务",
	ActionImageRemove:   "删除镜像",
	ActionImageTag:      "标记镜像标签",
	ActionNetworkCreate:     "创建网络",
	ActionNetworkRemove:     "删除网络",
	ActionNetworkConnect:    "容器接入网络",
	ActionNetworkDisconnect: "容器断开网络",
	ActionVolumeCreate:  "创建存储卷",
	ActionVolumeRemove:  "删除存储卷",
	ActionVolumeFiles:   "管理卷内文件",

	ActionAgentUpdate:     "修改服务器",
	ActionAgentDelete:     "删除服务器",
	ActionAgentDisable:    "禁用服务器",
	ActionAgentEnable:     "启用服务器",
	ActionAgentCreate:     "添加服务器",
	ActionAgentTokenReset: "重置服务器接入密钥",
	// 与"重置"区分：这条只在服务器从未接入时发生，不会断开连接。
	ActionAgentTokenRenew: "换发未接入服务器的接入密钥",
	ActionAgentSelfUpdate: "更新服务器组件",

	ActionUserCreate:  "创建用户",
	ActionUserUpdate:  "修改用户",
	ActionUserDelete:  "删除用户",
	ActionUserLogin:   "登录",
	ActionUserLogout:  "退出登录",
	ActionGroupCreate: "创建用户组",
	ActionGroupUpdate: "修改用户组",
	ActionGroupDelete: "删除用户组",

	ActionMonitorUpdate: "修改监控配置",
	ActionMonitorTest:   "发送测试告警",

	ActionRegistryCreate: "创建镜像仓库",
	ActionRegistryUpdate: "修改镜像仓库",
	ActionRegistryDelete: "删除镜像仓库",
	ActionRegistryUse:    "使用镜像仓库凭据",

	ActionTelemetryUpdate: "修改可观测性上报配置",

	ActionK8sWorkloadScale:   "调整 K8s 工作负载副本数",
	ActionK8sWorkloadRestart: "滚动重启 K8s 工作负载",
	ActionK8sWorkloadImage:   "更新 K8s 工作负载镜像",
	ActionK8sPodDelete:       "删除 K8s Pod",
	ActionK8sPodExec:         "在 K8s Pod 内执行命令",
	ActionK8sPodTerminal:     "打开 K8s Pod 交互终端",
	ActionK8sStackCreate:     "创建 K8s YAML 编排",
	ActionK8sStackUpdate:     "更新 K8s YAML 编排",
	ActionK8sStackApply:      "部署 K8s YAML 编排",
	ActionK8sStackRollback:   "回滚 K8s YAML 编排版本",
	ActionK8sStackDelete:     "删除 K8s YAML 编排",
	ActionK8sStackAdopt:      "接管已有 K8s 资源为应用编排",
	ActionK8sStackPreview:    "预览接管 K8s 资源 YAML",
	ActionK8sNodeCordon:      "切换 K8s 节点调度状态",
	ActionK8sNodeDrain:       "排空维护 K8s 节点",
	ActionK8sNodeDelete:      "移除 K8s 集群节点",
	ActionK8sNodeLabels:      "更新 K8s 节点标签",
}

// ActionLabel 返回动作的中文名。
//
// 未登记的标识原样返回而不是空串或「未知操作」：
// 审计列表上出现 `unknown.POST /api/xxx` 这样的原始值，
// 恰恰是"这里有新接口还没补映射"的信号，一眼就能发现。
// 若统一显示「未知操作」，反而会把这个问题藏起来。
func ActionLabel(action string) string {
	if l, ok := labels[action]; ok {
		return l
	}
	return action
}

// Known 判断动作标识是否已登记。
//
// 测试用它来确保所有导出常量都进了 labels 表——
// 加常量忘加映射是很常见的疏漏，那样审计列表会显示原始标识。
func Known(action string) bool {
	_, ok := labels[action]
	return ok
}

// All 返回全部已登记的动作标识，供测试与前端筛选下拉使用。
func All() []string {
	out := make([]string, 0, len(labels))
	for a := range labels {
		out = append(out, a)
	}
	return out
}

// Unknown 生成未登记路由的动作标识。
//
// 形如 `unknown.POST`：保留方法名便于分辨，路径另存进 target，
// 这样审计列表上能直接看出"哪个接口漏了映射"，补映射时也有据可循。
func Unknown(method string) string {
	return "unknown." + method
}
