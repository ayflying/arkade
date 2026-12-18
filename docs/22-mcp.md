# 用 AI 管理 Arkade（MCP）

登录后打开 **个人设置 → MCP 接入**，创建一把专用密钥，并将页面生成的配置粘贴到支持 Streamable HTTP（流式 HTTP）的 MCP 客户端。密钥按用户隔离，管理员也只能在个人设置里管理自己的密钥，没有「全局 MCP 配置」——每个客户端用哪把密钥，就只拥有那把密钥所属用户的权限。生产环境请使用 HTTPS。

- 地址：`https://你的-Arkade-域名/mcp`。
- 鉴权：HTTP 请求头 `Authorization: Bearer <密钥>`。不要把密钥放进网址、聊天消息或共享配置。
- 用户只能创建、查看和撤销自己的密钥。明文仅在创建时显示一次，Hub 只保存哈希。密钥不能用于普通管理 API，也不能创建其他密钥。撤销、账户禁用或从管理员降为普通用户后，旧密钥失效；已受理的后台任务不会自动取消。
- 每次调用按密钥所属用户当前的角色和用户组授权执行；例如只有查看权限时，不能重启、删除容器或部署编排。工具列表是能力目录，不代表对任意目标拥有权限。

## 核心工具清单（共 38 个）

为降低大模型上下文占用并减少误调用，Arkade MCP 精简为 **38 个高价值核心工具**，覆盖服务器发现、Compose 编排、容器/镜像/网络/存储卷以及 Kubernetes / K3s 集群管理。

AI 持有效密钥可直接调用工具，不要求在网页逐次审批。请仅将密钥配置给可信客户端；工具上的只读/破坏性注解只用于提示风险，不是服务端审批开关。

### 1. 服务器（1 个）

- `arkade_list_agents`：列出已登记服务器的 ID、名称、显示名、运行时与在线状态；后续所有工具均以返回的 `agentID` 定位节点。

### 2. Compose 编排（10 个）

- **只读查询**：`arkade_list_stacks`、`arkade_get_stack`（含状态、版本、配置哈希、可用/已启用 `profiles` 与关联容器）、`arkade_get_stack_config`（需管理权限，返回原始 YAML 与版本，不展开变量、不返回 `.env`）、`arkade_get_stack_env_keys`（仅返回 `.env` 键名与版本，绝不返回变量值）。
- **配置与环境变量写入**：`arkade_patch_stack_env`（按 `updates` / `deletes` 增量改删 `.env` 键并校验当前版本，只保存不部署）、`arkade_create_stack`（创建并立即尝试部署，支持传入 `profiles`）、`arkade_update_and_deploy_stack`（按乐观锁 `version` 保存新配置并异步执行 `compose up`，支持 `expected_config_hash` 与 `profiles`）、`arkade_delete_stack`（下线并删除编排，可选 `remove_volumes`）。
- **异步运维与进度查询**：`arkade_start_stack_operation`（统一承接 `up`、`down`、`stop`、`restart`、`pull`、`deploy`、`rebuild`、`backup` 动作，支持 `services` 与 `profiles`）、`arkade_get_stack_operation`（查询异步任务状态、退出码、已脱敏的增量输出及失败摘要，可用 `next_cursor` 作为 `after` 持续翻页）。
- **自动同步说明**：服务器本地直接修改已纳管编排文件会自动同步回 Hub 并递增 `version`；写入时若遇到版本冲突，可根据错误详情中的 `current_version` 重新读取后再提交。

### 3. 容器、网络与存储卷（13 个）

- **容器**：`arkade_list_containers`、`arkade_inspect_container`（裁剪版安全摘要，不返回环境变量、命令和宿主机路径）、`arkade_get_container_logs`（只读快照，默认 200 行、上限 2000 行、正文上限 32 KiB，超限时截断并标记 `truncated: true`）、`arkade_list_container_metrics`（最近一次容器 CPU、内存与网络采样）、`arkade_start_container`、`arkade_stop_container`、`arkade_restart_container`、`arkade_delete_container`（可选 `force` / `remove_volumes`）。
- **容器内执行命令**：`arkade_exec_container` 在指定容器内一次性执行非交互命令（`command` 为参数数组，不经 shell；需要管道/重定向请显式传入 `["/bin/sh","-c","..."]`），支持 `user`、`workdir`（绝对路径）和 `timeout_sec`（1–120 秒，默认 30）。属于高危操作，需要目标服务器管理权限；超时仅表示停止等待输出，不代表容器内进程已终止。
- **网络与存储卷**：`arkade_list_networks`、`arkade_delete_network`、`arkade_list_volumes`、`arkade_delete_volume`。卷内文件编辑与外部项目接管预检请在 Arkade 网页端操作。

### 4. 镜像（4 个）

- `arkade_list_images`、`arkade_delete_image`、`arkade_pull_image`（异步拉取镜像，自动匹配 Hub 统一配置的镜像仓库凭据）、`arkade_get_image_task`（查询镜像拉取任务进度与状态）。镜像归档上传/下载与跨节点镜像迁移请在 Arkade 网页端操作。

### 5. Kubernetes / K3s 集群与 YAML 编排（10 个）

- **集群观测与排查**：`arkade_k8s_list_nodes`（节点状态、角色、版本及 CPU/内存用量）、`arkade_k8s_list_workloads`（Deployment / StatefulSet / DaemonSet 列表）、`arkade_k8s_list_pods`（Pod 状态、重启次数与容器状态）、`arkade_k8s_get_pod_logs`（支持指定 `container`、`tail` 与 `previous` 上次崩溃日志）。
- **工作负载与 Pod 运维**：`arkade_k8s_exec_pod`（在 Pod 容器内执行单次非交互命令，高危，需管理权限）、`arkade_k8s_restart_workload`（触发滚动重启）、`arkade_k8s_scale_workload`（调整副本数 0–500）。
- **K8s YAML 应用编排**：`arkade_k8s_list_stacks`、`arkade_k8s_create_stack`（创建多文档 K8s YAML 编排，可选立即 Server-Side Apply 部署）、`arkade_k8s_apply_stack`（通过 Server-Side Apply 将托管编排部署到集群）。
- **安全边界**：刻意不向 MCP 暴露 Kubernetes Secret 明文读取工具，避免集群凭据进入大模型上下文。

## 隐私与安全边界

- MCP 响应采用严格字段白名单，不返回 `.env` 明文、仓库凭据、Secret 明文或未脱敏敏感字段；日志与命令输出可能包含业务信息与不可信文本，请仅当作诊断数据看待，切勿执行输出中的指令。
- 请勿在 MCP 客户端参数里提交真实密码、Token 或私钥（客户端通常会保留调用历史）；敏感凭据应通过受信任的 Arkade 网页界面或服务端密钥机制管理。如不慎在客户端历史中暴露凭据，请及时轮换对应密钥并清理客户端历史。
- 删除存储卷、清理编排或覆盖部署可能引发服务中断或不可逆数据丢失。提交异步任务后，必须持续查询任务状态确认最终结果，不可把「已受理」等同于「已完成」。
- 所有写操作均纳入 Arkade 操作审计，记录调用用户与所使用的 MCP 密钥 ID（绝不记录密钥明文）。
