package envelope

// 方法名常量的唯一来源。Hub 的路由表、Agent 的处理器注册、前端调用都必须引用这里，
// 禁止在业务代码里手写字符串，否则改一处漏一处的经典问题会立刻出现。
//
// 命名规范：<域>.<动作>。域与运行时抽象层（runtime）的职责对应，
// 新增运行时时方法名不需要变化，变化只在 Agent 侧的实现。
//
// 关于握手：agent.hello 使用 request/response 语义而不是 event——
// Hub 必须把分配的 agent_id 通过应答回传，event 没有应答通道。
const (
	MethodVolumeFiles   = "volume.files"
	MethodComposeSource = "compose.source"
	// 连接与会话（Agent → Hub 建连后握手）
	MethodHello        = "agent.hello"         // Agent 上线握手（request/response）
	MethodHeartbeat    = "agent.heartbeat"     // 心跳（event），携带简要状态摘要
	MethodSnapshotPush = "agent.snapshot.push" // 重连后的全量状态快照（event），用于 Hub 对账

	// EventRequestCancel 是 Hub → Agent 的取消通知：Hub 已经不再等待某个在途请求
	// （用户关掉页面、浏览器中断连接、Hub 侧先超时），要求 Agent 立即停止对应处理
	// 并释放它占用的资源。
	//
	// ============================ 为什么是 event ============================
	//
	// 取消是单向通知，Agent 不需要回执：回执要么落在一个已经没人等待的槽位上，
	// 要么在连接已断时永远发不出去。用 request/response 会制造一个必然超时的
	// 在途请求，反而占用 pending 表。
	//
	// ============================ 语义边界 ============================
	//
	// 这是"别再继续干了"，不是"回滚"。已经产生的副作用（例如写了一半的文件、
	// 已拉取的镜像层）不会撤销；需要撤销的操作必须由业务自己记录中间状态。
	// 同理，取消是**尽力而为**的：消息可能与请求响应交错、也可能因断连丢失，
	// 因此每条长任务仍必须有自己的超时兜底（例如 helper 的 60 秒总时限）。
	EventRequestCancel = "request.cancel"

	// 容器操作
	MethodContainerList    = "container.list"    // 列出容器
	MethodContainerStart   = "container.start"   // 启动容器
	MethodContainerStop    = "container.stop"    // 停止容器
	MethodContainerRestart = "container.restart" // 重启容器（等价 stop + start，但保留容器本身）
	MethodContainerRemove  = "container.remove"  // 删除容器（危险操作）
	MethodContainerLogs    = "container.logs"    // 拉取日志（有限行数，避免撑爆连接）
	MethodContainerInspect = "container.inspect" // 容器详情（只读，白名单字段）
	// MethodContainerExec 在容器内执行一条命令（一次性，非交互）。
	//
	// ============================ 为什么不是交互式终端 ============================
	//
	// 控制通道是信令通道（单条消息 8 MiB、出站队列 32 条、写超时 10 秒），
	// 把 stdin/stdout 逐键搬运会稳定撞上队列上限，还会让"打开一个终端"
	// 变成"长期占用一条请求槽位"。这里只做**一次性执行**：调用方给完整命令，
	// 应答给退出码与截断后的输出。交互式远程终端如果要上，应当是另一条流式通道，
	// 而不是把 exec 改造成半吊子终端。
	//
	// 一次性语义的代价必须说清楚：cd / export 不跨命令保留，
	// 需要多条语句时用 `sh -c 'a && b'` 形式串联。
	MethodContainerExec = "container.exec"
	// MethodContainerTerminalOpen 在容器内启动交互式 PTY 并由 Agent 发起独立流式 WebSocket 隧道。
	//
	// ============================ 与控制信令通道完全隔离 ============================
	// 本方法仅通过控制通道传递一次极小信令（<300 字节），真正的键盘输入与终端字节流
	// 由 Agent 另建一条专用 WebSocket（/agent/terminal）双向透传，绝不占用控制通道的
	// 32 槽位出站队列，也不受单条消息 8 MiB 与请求超时限制。
	MethodContainerTerminalOpen = "container.terminal.open"
	// MethodContainerRecreate 按原配置重建容器（删除旧容器、建同名新容器）。
	//
	// 与 restart 的区别：restart 保留容器对象（ID 不变、日志连续）；recreate 换掉容器对象，
	// 因此 ID 会变、日志与匿名卷数据都会丢。这是"让镜像更新生效"的唯一手段——
	// Docker 无法原地更换运行中容器的镜像。
	MethodContainerRecreate = "container.recreate"

	// 容器监控：只读的一次性采集。
	MethodContainerMonitorSnapshot = "container.monitor.snapshot"

	// 运行时探测
	MethodRuntimeInfo = "runtime.info" // 上报运行时类型与版本（docker / podman）

	// 自我维护：更新 Agent（或内置本机执行器）自己所在容器的镜像。
	//
	// ============================ 为什么单独成一个域 ============================
	// 它不属于 container / compose 任何一个域：目标容器就是**执行者自己**，
	// 用户要更新的是"这台机器上的 Arkade 组件"，而不是某个业务容器。
	//
	// ============================ 它不返回执行结果 ============================
	// 重建会把执行者杀掉，所以本方法只回答"已提交"：
	// 拉取与重建交给一次性容器异步完成，调用方靠"版本号变了 / 重新上线了"判定结果。
	MethodSelfUpdate = "self.update"
	// MethodSelfUninstall 在 Hub 删除服务器且 Agent 在线时触发 Agent 卸载自身容器或 K8s 工作负载。
	// 只清理 Agent 自身，绝不触碰任何业务容器、镜像、网络、数据卷或业务命名空间。
	MethodSelfUninstall = "self.uninstall"

	// 镜像
	MethodImageList   = "image.list"   // 列出镜像
	MethodImageRemove = "image.remove" // 删除镜像（危险操作）
	MethodImageTag    = "image.tag"    // 为已有镜像添加新标签

	// 网络
	MethodNetworkList       = "network.list"       // 列出网络
	MethodNetworkCreate     = "network.create"     // 创建容器网络
	MethodNetworkRemove     = "network.remove"     // 删除网络（危险操作）
	MethodNetworkConnect    = "network.connect"    // 将容器接入指定网络
	MethodNetworkDisconnect = "network.disconnect" // 将容器从指定网络断开

	// 存储卷
	MethodVolumeList   = "volume.list"   // 列出存储卷
	MethodVolumeCreate = "volume.create" // 创建存储卷
	MethodVolumeRemove = "volume.remove" // 删除存储卷（危险操作，数据丢失）

	// 容器编排（docker compose）
	//
	// 设计边界：这里只管**执行**，不管编排文件存在哪。
	// 编排文件的内容由 Hub 下发（payload 里带完整 YAML），
	// Agent 负责落到本机数据目录后调用 docker compose 执行。
	// 这样 Agent 不需要访问 Hub 的数据库，也不用处理分布式同步。
	MethodComposeList    = "compose.list"    // 列出本机已有的编排项目及状态
	MethodComposeUp      = "compose.up"      // 启动/更新一个编排（内部走 compose up -d）
	MethodComposeDown    = "compose.down"    // 停止并移除容器（保留数据卷）
	MethodComposeStop    = "compose.stop"    // 停止容器（不移除）
	MethodComposeRestart = "compose.restart" // 重启容器
	MethodComposePull    = "compose.pull"    // 拉取镜像（对应"更新镜像"）
	MethodComposeRebuild = "compose.rebuild" // 强制重建（pull + up --force-recreate）
	MethodComposeRemove        = "compose.remove"         // 删除编排：down -v + 删除本机文件
	MethodComposeUnmanage      = "compose.unmanage"       // 解除纳管：仅删除 Agent 工作区副本，绝不停止或移除容器
	MethodComposeBackup             = "compose.backup"               // 备份编排文件与关联数据卷清单
	MethodComposeBackupList         = "compose.backup.list"          // 列出编排在 Agent 本机的历史备份
	MethodComposeBackupDelete       = "compose.backup.delete"        // 删除指定历史备份
	MethodComposeBackupRestore      = "compose.backup.restore"       // 从历史备份恢复编排配置与可选数据卷
	MethodComposeBackupArchive      = "compose.backup.archive"       // 分片读取历史备份的 tar.gz 归档供 Hub 流式下载
	MethodComposeBackupImportInit   = "compose.backup.import.init"   // 初始化上传历史备份归档（.tar.gz）会话
	MethodComposeBackupImportChunk  = "compose.backup.import.chunk"  // 分片写入上传的历史备份归档
	MethodComposeBackupImportCommit = "compose.backup.import.commit" // 校验并解包已上传备份归档，可选立即恢复
	MethodComposeBackupImportAbort  = "compose.backup.import.abort"  // 中断上传并清理临时归档会话
	MethodComposeConfigRead    = "compose.config.read"    // 读取 Agent 工作区当前落盘的 compose.yml 与 .env（漂移对比用）
	MethodComposeLogs          = "compose.logs"           // 查看某个服务的日志
	MethodComposePS            = "compose.ps"             // 查看该编排下的容器状态

	// 外部编排的显式纳管（用户主动导入）。
	//
	// 与 compose.up 的区别是**语义**，不是实现便利：
	//   - preview 只读，回答"能不能导入、为什么不能"；
	//   - adopt 只落盘，**绝不 up/down/pull**——
	//     外部项目正在跑生产负载，导入不应该顺带改动它。
	// 两者都只依据引擎容器标签与本地工作区状态判断，
	// 不读取宿主机上的任何配置文件（Agent 在容器内本就读不到）。
	MethodComposePreview = "compose.preview" // 预检：能否导入某个已发现的外部编排
	MethodComposeAdopt   = "compose.adopt"   // 导入：把外部编排显式纳管（只落盘，不启动）

	// 镜像传输：拉取 / 导出 / 导入（跨 Agent 迁移的字节搬运）。
	//
	// ============================ 为什么是分块 RPC ============================
	//
	// 镜像归档是几百 MB 到几 GB 的二进制。控制连接是**信令通道**：
	// 单条入站消息上限 8 MiB、单条写超时 10 秒、出站队列仅 32 条。
	// 把归档塞进一个 JSON 信封（base64 还会再膨胀 33%）必然先在几十 MB 处
	// 撞上这三条限制，而且首次失败的现场是"连接被断开"，
	// 排查起来会误以为是网络问题。
	//
	// 因此字节走**分块 RPC**：每块 ≤ 256 KiB，单块远低于消息上限，
	// 也远小于任何合理的内存预算。好处是：
	//   - Agent 侧**永远不把整个归档读进内存**（流式落盘 / 流式读出）；
	//   - 每块天然可重试，断线只需重发当前块；
	//   - **不新增入站端口**，保持 Agent 反连 Hub 的既有网络形态
	//     （Agent 在 NAT 后面，任何"让 Hub 连 Agent"的方案都不成立）。
	//
	// ============================ 任务生命周期 ============================
	//
	//	pull / save / load.begin  →  返回 task（pending → running → 终态）
	//	chunk.put（load 方向）    →  按 offset 幂等追加
	//	chunk.get（save 方向）    →  按 offset 读一块
	//	load.commit               →  校验后异步 load，返回 task
	//	task.status               →  轮询进度（也可由 Agent 主动推）
	//	task.cancel / task.release → 取消 / 释放资源
	//
	// 任务只绑定**当前 Agent 的管理器**：task_id 由 Agent 自己生成，
	// 因此 release/cancel 只可能作用于本进程创建的任务，
	// 不存在"凭外部 id 操作别人的任务"这种越权路径。
	MethodImagePull        = "image.pull"         // 从公共 registry 拉取镜像
	MethodImageSave        = "image.save"         // 导出镜像为归档（Agent 侧落盘）
	MethodImageLoadBegin   = "image.load.begin"   // 开始一次导入：声明大小与校验和
	MethodImageChunkPut    = "image.chunk.put"    // 上传一块归档字节（load 方向）
	MethodImageLoadCommit  = "image.load.commit"  // 提交导入：校验后异步 load
	MethodImageChunkGet    = "image.chunk.get"    // 读取一块归档字节（save 方向）
	MethodImageTaskStatus  = "image.task.status"  // 查询任务进度
	MethodImageTaskCancel  = "image.task.cancel"  // 取消任务
	MethodImageTaskRelease = "image.task.release" // 释放任务占用的临时归档

	// 可复用归档导出（编排迁移用）。
	//
	// 与上面 image.save 的分工：
	//   - image.save 产出的是**任务内**归档，任务结束即按 TTL 消失；
	//   - image.archive.* 产出的归档由 ExportID 独立持有，
	//     能在任务结束后继续被读取，直到显式 close 或过期。
	//
	// 迁移流程因此可以"先导出、再规划、最后拉取"，不必把整段
	// 迁移塞进一个任务的生存期内。
	MethodImageArchiveExport   = "image.archive.export"    // 导出并持有归档，返回 ExportID
	MethodImageArchiveOpen     = "image.archive.open"      // 确认 ExportID 仍可用
	MethodImageArchiveChunkGet = "image.archive.chunk.get" // 按 offset 读取持有中的归档
	MethodImageArchiveClose    = "image.archive.close"     // 释放归档

	// 编排迁移（跨服务器）所需的数据卷与配置导入原语。
	//
	// 为什么卷不与镜像共用一套方法：镜像归档要"持有到显式关闭"
	// （迁移先导出、再规划、最后拉取），卷归档是"导出即可读、读完即释放"。
	// 两者生命周期不同，硬合并会逼其中一方接受不需要的复杂度。
	//
	// 但两者**结构同构**（export/open/chunk.get/close ↔ begin/chunk.put/commit），
	// 因此 Hub 侧可以只换方法名就复用同一套完整性校验。
	MethodVolumeArchiveExport   = "volume.archive.export"
	MethodVolumeArchiveOpen     = "volume.archive.open"
	MethodVolumeArchiveChunkGet = "volume.archive.chunk.get"
	MethodVolumeArchiveClose    = "volume.archive.close"
	MethodVolumeImportBegin     = "volume.import.begin"
	MethodVolumeImportChunkPut  = "volume.import.chunk.put"
	MethodVolumeImportCommit    = "volume.import.commit"
	MethodVolumeImportStatus    = "volume.import.status"
	MethodVolumeImportCancel    = "volume.import.cancel"
	MethodComposeMigrationPlan  = "compose.migration.plan"
	MethodComposeImport         = "compose.import"
)

// Hub → Agent 的本地通道方法名（Agent 内部 CLI 复用同一套处理器）。
// 这些字符串就是上面的方法名本身：Agent 的处理器注册表不区分请求来自
// Hub 连接还是本地 CLI，离线自治才能与在线行为完全一致，不存在两套实现。
const (
	LocalMethodContainerList    = MethodContainerList
	LocalMethodContainerStart   = MethodContainerStart
	LocalMethodContainerStop    = MethodContainerStop
	LocalMethodContainerRestart = MethodContainerRestart
	LocalMethodContainerRemove  = MethodContainerRemove
	LocalMethodContainerLogs    = MethodContainerLogs
	// 重建同样是"本地 CLI 与在线通道共用一套处理器"的能力，
	// 因此必须给本地别名，否则离线模式会报方法不存在。
	LocalMethodContainerRecreate = MethodContainerRecreate
	// 容器内执行命令同样是"本地 CLI 与在线通道共用一套处理器"。
	// 不给别名的话，离线 CLI 会报方法不存在，而它恰恰是排障时最需要的能力之一。
	LocalMethodContainerExec = MethodContainerExec
	LocalMethodRuntimeInfo   = MethodRuntimeInfo

	LocalMethodImageList     = MethodImageList
	LocalMethodImageRemove   = MethodImageRemove
	LocalMethodImageTag      = MethodImageTag
	LocalMethodNetworkList       = MethodNetworkList
	LocalMethodNetworkCreate     = MethodNetworkCreate
	LocalMethodNetworkRemove     = MethodNetworkRemove
	LocalMethodNetworkConnect    = MethodNetworkConnect
	LocalMethodNetworkDisconnect = MethodNetworkDisconnect
	LocalMethodVolumeList    = MethodVolumeList
	LocalMethodVolumeCreate  = MethodVolumeCreate
	LocalMethodVolumeRemove  = MethodVolumeRemove

	LocalMethodComposeList    = MethodComposeList
	LocalMethodComposeUp      = MethodComposeUp
	LocalMethodComposeDown    = MethodComposeDown
	LocalMethodComposeStop    = MethodComposeStop
	LocalMethodComposeRestart = MethodComposeRestart
	LocalMethodComposePull    = MethodComposePull
	LocalMethodComposeRebuild = MethodComposeRebuild
	LocalMethodComposeRemove        = MethodComposeRemove
	LocalMethodComposeUnmanage      = MethodComposeUnmanage
	LocalMethodComposeBackup             = MethodComposeBackup
	LocalMethodComposeBackupList         = MethodComposeBackupList
	LocalMethodComposeBackupDelete       = MethodComposeBackupDelete
	LocalMethodComposeBackupRestore      = MethodComposeBackupRestore
	LocalMethodComposeBackupArchive      = MethodComposeBackupArchive
	LocalMethodComposeBackupImportInit   = MethodComposeBackupImportInit
	LocalMethodComposeBackupImportChunk  = MethodComposeBackupImportChunk
	LocalMethodComposeBackupImportCommit = MethodComposeBackupImportCommit
	LocalMethodComposeBackupImportAbort  = MethodComposeBackupImportAbort
	LocalMethodComposeConfigRead    = MethodComposeConfigRead
	LocalMethodComposeLogs          = MethodComposeLogs
	LocalMethodComposePS            = MethodComposePS

	LocalMethodComposePreview = MethodComposePreview
	LocalMethodComposeAdopt   = MethodComposeAdopt

	// 镜像传输同样走同一套处理器：本地 CLI 也能导出/导入，
	// 与在线行为逐字节一致（决策 D-05）。
	LocalMethodImagePull        = MethodImagePull
	LocalMethodImageSave        = MethodImageSave
	LocalMethodImageLoadBegin   = MethodImageLoadBegin
	LocalMethodImageChunkPut    = MethodImageChunkPut
	LocalMethodImageLoadCommit  = MethodImageLoadCommit
	LocalMethodImageChunkGet    = MethodImageChunkGet
	LocalMethodImageTaskStatus  = MethodImageTaskStatus
	LocalMethodImageTaskCancel  = MethodImageTaskCancel
	LocalMethodImageTaskRelease = MethodImageTaskRelease

	// 可复用归档：本地 CLI 同样可用（离线迁移时尤其有用）。
	LocalMethodImageArchiveExport   = MethodImageArchiveExport
	LocalMethodImageArchiveOpen     = MethodImageArchiveOpen
	LocalMethodImageArchiveChunkGet = MethodImageArchiveChunkGet
	LocalMethodImageArchiveClose    = MethodImageArchiveClose

	// 编排迁移原语：本地 CLI 同样可用（离线迁移时尤其有用）。
	LocalMethodVolumeArchiveExport   = MethodVolumeArchiveExport
	LocalMethodVolumeArchiveOpen     = MethodVolumeArchiveOpen
	LocalMethodVolumeArchiveChunkGet = MethodVolumeArchiveChunkGet
	LocalMethodVolumeArchiveClose    = MethodVolumeArchiveClose
	LocalMethodVolumeImportBegin     = MethodVolumeImportBegin
	LocalMethodVolumeImportChunkPut  = MethodVolumeImportChunkPut
	LocalMethodVolumeImportCommit    = MethodVolumeImportCommit
	LocalMethodVolumeImportStatus    = MethodVolumeImportStatus
	LocalMethodVolumeImportCancel    = MethodVolumeImportCancel
	LocalMethodComposeMigrationPlan  = MethodComposeMigrationPlan
	LocalMethodComposeImport         = MethodComposeImport

	// Kubernetes / K3s 集群管理原语。
	//
	// 仅在运行时为 kubernetes（含 K3s）时注册，与 Docker/Podman 方法完全隔离。
	MethodK8sClusterSummary   = "k8s.cluster.summary"
	MethodK8sNodeList         = "k8s.node.list"
	MethodK8sNodeCordon       = "k8s.node.cordon"
	MethodK8sNodeDrain        = "k8s.node.drain"
	MethodK8sNodeDelete       = "k8s.node.delete"
	MethodK8sNodeLabels       = "k8s.node.labels"
	MethodK8sWorkloadList     = "k8s.workload.list"
	MethodK8sWorkloadGet      = "k8s.workload.get"
	MethodK8sWorkloadScale    = "k8s.workload.scale"
	MethodK8sWorkloadRestart  = "k8s.workload.restart"
	MethodK8sWorkloadSetImage = "k8s.workload.set_image"
	MethodK8sPodList          = "k8s.pod.list"
	MethodK8sPodGet           = "k8s.pod.get"
	MethodK8sPodLogs          = "k8s.pod.logs"
	MethodK8sPodDelete        = "k8s.pod.delete"
	MethodK8sPodExec          = "k8s.pod.exec"
	MethodK8sPodTerminalOpen  = "k8s.pod.terminal.open"
	MethodK8sServiceList      = "k8s.service.list"
	MethodK8sIngressList      = "k8s.ingress.list"
	MethodK8sConfigMapList    = "k8s.configmap.list"
	MethodK8sConfigMapGet     = "k8s.configmap.get"
	MethodK8sSecretList       = "k8s.secret.list"
	MethodK8sSecretGet        = "k8s.secret.get"
	MethodK8sPVCList          = "k8s.pvc.list"
	MethodK8sEventList        = "k8s.event.list"
	MethodK8sApply            = "k8s.apply"
	MethodK8sStackResources   = "k8s.stack.resources"
	MethodK8sStackDelete      = "k8s.stack.delete"
	MethodK8sAdoptCandidates  = "k8s.stack.adopt_candidates"
	MethodK8sAdoptPreview     = "k8s.stack.adopt_preview"
	MethodK8sAdoptLabel       = "k8s.stack.adopt_label"
)
