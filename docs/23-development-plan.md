# 23 开发与修复计划（基于 v0.2.0 审计）

> 制定日期：2026-12-01  
> 基线版本：`0.2.0`（分支 `master`，提交 `c5c0713`）  
> 文档状态：**P0 ~ P3 主线能力与多项后续增强均已陆续交付并持续发布至 `0.27.2`**（含镜像仓库统一授权、编排备份/定时备份与上传还原、历史版本回滚与服务器实时同步、跨服务器迁移预检、实时日志 SSE 与交互式 PTY 终端、OTLP/HTTP 遥测、多主机监控与每小时聚合曲线、原路径接管与无损解除、Compose profiles、一键更新、精简 MCP 与原生 Kubernetes / K3s 集群管理）。本文作为早期基线演进记录保留，最新交付状态请以 [04 路线图与交付状态](04-roadmap.md) 为准。

## 1. 背景与目标

基于对当前代码库（`protocol/`、`hub/`、`agent/`、`web/`、`deploy/`、`docs/`）的全面只读核验，当前工程静态检查与单元测试状态良好，但存在若干影响**容器化生产部署正确性、跨站安全边界、审计完整性及离线/Podman 兼容性**的真实缺陷，同时对照 [02 功能规格](02-features.md) 与 [04 路线图](04-roadmap.md) 仍有数项核心主线能力尚未补齐。

本计划将后续工作拆分为 **4 个阶段（P0 ~ P3）**，遵循以下原则：

1. **先止血再扩功能**：优先修复容器化部署下必然触发的卷备份/迁移路径错配、审计漏登与安全边界缺口。
2. **复用优先、模块短小**：遵循代码规范，共用逻辑统一收敛（如容器运行时命令封装、卷归档流式传输），避免重复实现，并借迭代顺带拆分超过 400~600 行的重文件。
3. **版本发布口径一致**：遵循根目录 [AGENTS.md](../AGENTS.md) 约定——仅修复发布执行一次 `python scripts/bump-version.py`（补丁号 +1，如 `0.2.0 → 0.2.1`）；包含新功能的批次次版本号 +1 补丁归零（如 `0.2.1 → 0.3.0`）。
4. **真实验证分层**：本机仅跑 Go 单测、前端类型检查与契约测试（本机不跑 Docker 构建与容器测试）；容器化部署、真实 Docker 守护进程及数据库级回归统一在 243 测试服与 CI 完成，各项验收分别报告、互不替代。

---

## 2. 阶段总览与发布规划

| 阶段 | 定位 | 预计版本形态 | 核心交付 |
| --- | --- | --- | --- |
| **P0** | 生产级 Bug 修复与安全/审计加固 | 补丁版本（如 `0.2.1`） | 容器化卷备份/卷迁移修复、审计路由补全、CSRF 防护对齐、Hub WebSocket 限流与超时 |
| **P1** | 兼容性完善、工程清理与文档对齐 | 补丁或随 P0 合并 | 去除硬编码 `docker` 与 `alpine:3.20` 强依赖、修复前端菜单高亮、清理死代码与文档漂移 |
| **P2** | 原始规格主线补齐 | 次版本（如 `0.3.0` / `0.4.0`） | 镜像仓库统一授权、编排备份闭环（列表/下载/恢复/清理）、编排漂移 Diff 与版本回滚、迁移预检增强 |
| **P3** | 运维体验与能力扩展（按需排期） | 后续次版本 | 单机资源创建（网络/卷/标签/容器）、实时流式日志与交互终端、离线 CLI 补齐、监控/通知与批量操作扩展 |

---

## 3. P0：高危 Bug 修复与安全/审计止血（优先执行）

### P0-1 修复容器化部署下「编排卷备份」与「跨服务器卷迁移」路径错配

- **现状问题**：
  - 官方部署 [deploy/docker/hub-compose.yml](../deploy/docker/hub-compose.yml) 与 [deploy/docker/agent-compose.yml](../deploy/docker/agent-compose.yml) 使用 Docker 具名卷挂载数据目录（`arkade-hub-data -> /data`、`arkade-agent-data -> /opt/arkade/agent`）。
  - 当前 `agent/internal/compose/backup.go`（L318-L330）、`agent/internal/compose/migrate/archive.go`（L216-L226）与 `agent/internal/compose/migrate/import_io.go`（L186-L190）均直接把容器内路径通过 `-v <容器内路径>:/backup` 传给宿主机 Docker 守护进程，导致宿主机挂载的是宿主机路径而非具名卷：
    - 卷备份把 `.tar` 写到了宿主机目录并泄漏，容器内读不到 `.tar` 却误报成功；
    - 卷迁移导出在 `hashFile(tarPath)` 报错找不到文件；
    - 卷迁移导入时临时容器看到空目录导致 `tar -xf` 失败。
- **技术方案**：
  - **不再把容器内本地路径作为宿主机 `-v` 绑定挂载传给临时容器**，抽出一套公共的「卷归档读写辅助层」（供 `compose/backup.go` 与 `compose/migrate` 复用，消除两处重复实现）：
    - **导出/备份**：临时容器只挂载目标具名卷（`-v <卷名>:/from:ro`），执行 `tar -cf - -C /from .` 将归档流输出到 `stdout`，由 Agent/Hub 进程直接流式落盘到容器内目标文件（同时支持流式计算 SHA-256 与上限截断，避免写爆磁盘）。
    - **导入恢复**：临时容器只挂载目标具名卷（`-v <卷名>:/to`），Agent/Hub 进程将容器内已校验的 `archive.tar` 通过 `stdin` 流式喂给 `tar -xf - -C /to`（`run -i --rm --network none`）。
  - 保留已有的随机容器名、归属标签校验、超时取消与失败清理语义。
  - **边界**：不改变现有对外协议方法名与分块传输协议；同步顺带拆小 `backup.go`（当前 529 行），将卷发现、卷打包、manifest 生成拆分为独立小文件。
- **涉及文件**：
  - `agent/internal/compose/backup.go`（拆分重构）
  - `agent/internal/compose/migrate/archive.go`、`helper.go`、`import_io.go`
  - 新增共用流式卷 tar 辅助模块（如 `agent/internal/compose/volumetar/` 或复用 `agent/internal/compose/migrate/`）
- **验收标准**：
  - 单测覆盖：流式打包、大小超限中止、取消清理、stdin 解包错误传播与校验失败不写卷。
  - **243 测试服真实容器化验证（必测）**：使用容器化部署的 Hub（`agent-local` 具名卷）与远程容器化 Agent（具名卷），实测「含数据卷的编排备份」确认容器内卷目录真实落盘非空 `.tar` 且宿主机无泄漏文件；实测「跨容器化节点编排迁移（含卷 + 启动）」确认目标卷内容哈希与哨兵文件一致。

### P0-2 修复操作审计漏登与动作映射错配

- **现状问题**：
  - `PUT /api/monitor/config` 与 `POST /api/monitor/test` 未在 `hub/internal/httpx/audit_routes.go` 与 `hub/internal/audit/actions.go` 登记，生产环境被记录为 `unknown.PUT` / `unknown.POST`。
  - `TestEveryMutatingRouteHasAuditAction` 未捕获此问题，因为 `router_test.go` 的 `newTestEnv` 未注入 `MonitorService` / `MonitorEngine`，导致监控路由在测试中被跳过。
  - `audit/actions.go` 已定义 `ActionStackMigrate`（`迁移容器编排`），但 `audit_routes.go` 仍将 `/api/agents/{agentID}/stacks/{name}/migrate` 误映射为 `ActionStackAction`。
- **技术方案**：
  - 在 `hub/internal/audit/actions.go` 补充监控配置修改（`monitor.config.update`）与测试通知（`monitor.test`）常量及中文标签。
  - 在 `hub/internal/httpx/audit_routes.go` 注册 `/api/monitor/config`（PUT）与 `/api/monitor/test`（POST），并将 `/api/agents/{agentID}/stacks/{name}/migrate` 修正为 `audit.ActionStackMigrate`。
  - 加固 `TestEveryMutatingRouteHasAuditAction`：在路由覆盖检查中注入完整的 `MonitorService`、`MonitorEngine`、`StackMigrate` 与所有可选模块，杜绝任何条件装配路由逃逸守卫测试。
- **验收标准**：
  - CI 真实 PostgreSQL 环境下 `hub/internal/httpx` 与 `hub/internal/audit` 全部测试通过。
  - 在 243 测试服实际保存一次监控配置、触发一次测试通知、发起一次迁移，核验 `/api/audit` 返回准确中文动作名且无 `unknown.*` 记录。

### P0-3 对齐并补强 CSRF 跨站写请求防护

- **现状问题**：
  - `hub/internal/httpx/csrf.go` 停用 Origin 校验后，注释与现实脱节：`bodyguard.go` 未拒绝 `text/plain` 或空体 POST，也未强制自定义请求头；仅依赖 `SameSite=Lax` 无法防护同根域下的兄弟子域攻击。
- **技术方案**：
  - 引入**不依赖反代 HTTP/HTTPS 协议头**的双重防线（仅作用于 Cookie 认证的写请求 `POST/PUT/PATCH/DELETE`，不影响 Bearer Token 的 `/mcp`、`/agent/connect` 及 OIDC GET 回调）：
    1. **Fetch Metadata 校验**：若请求携带 `Sec-Fetch-Site` 头且值为 `cross-site`（或非 `same-origin` / `none`；可根据需要决定是否拒绝 `same-site` 子域），直接返回 `403`。
    2. **自定义请求头防线**：前端统一请求封装 `web/src/api/request.ts`（含 `XMLHttpRequest` 上传路径）默认附带非简单请求头（例如 `X-Arkade-Request: 1`）；服务端对浏览器写请求要求携带该自定义头或合法的 `Content-Type: application/json`（流式镜像上传等接口使用自定义头）。
  - 清理 `csrf.go` 的死代码与误导注释，如实写清防线原理与反代边界。
- **涉及文件**：
  - `hub/internal/httpx/csrf.go`、`middleware.go`、`csrf_test.go`
  - `web/src/api/request.ts`、`web/src/api/imageTasks.ts`（检查 XHR 上传头）
- **验收标准**：
  - 后端测试覆盖：伪造 `Sec-Fetch-Site: cross-site` 拒绝、`text/plain` 无自定义头写请求拒绝、带合法自定义头在 HTTP 反代后正常登录与写操作、MCP/Agent Bearer 路径不受影响。
  - 243 测试服 HTTPS 反代环境下浏览器回归：登录、容器启停、镜像上传导入、退出登录全部正常。

### P0-4 补齐 Hub 侧 WebSocket 帧上限与写超时

- **现状问题**：
  - Hub 侧 `hub/internal/agentlink/server.go` 未设 `ws.SetReadLimit`，存在异常大帧 OOM 风险；`hub/internal/agentlink/connection.go` 的 `writeLoop` 未设 `SetWriteDeadline`，半开连接可能长时间阻塞写循环。
- **技术方案**：
  - 与 Agent 侧 `agent/internal/link/session.go` 对齐：握手及连接建立后统一设置 `SetReadLimit`（与协议 8 MiB 上限匹配，预留 JSON 信封冗余）；`writeLoop` 每次写入前设置 `SetWriteDeadline(time.Now().Add(writeWait))`（如 10 秒）。
  - 补充单元测试验证超大帧断连与慢消费写超时自动关闭连接。
- **验收标准**：
  - `hub/internal/agentlink` 全量单元测试与 `-race`（CI Linux）通过。

---

## 4. P1：兼容性完善、工程清理与文档对齐

### P1-1 消除硬编码 `docker` 与 `alpine:3.20` 强依赖

- **现状问题**：
  - `backup.go` 4 处和 `compose/migrate/archive.go` 默认执行器硬编码 `"docker"`，Podman 节点不可用。
  - 卷文件管理、外部编排读取、卷备份与卷迁移均写死要求宿主机本地已有 `alpine:3.20`，新部署或离线机器无法开箱即用。
- **技术方案**：
  - 将 `backup.go` 与 `compose/migrate` 的所有引擎命令统一收敛到已探测的运行时执行器（`m.runner.binary()` + 净化环境变量）。
  - 增加可配置的辅助镜像参数（如 `HELPER_IMAGE` / `helper_image`），并支持合理的本地镜像回退策略（待确认：是否允许在本地缺失 `alpine:3.20` 时自动探测并使用当前运行中的 `arkade-agent` / `arkade-hub` 镜像——两者本身基于 `alpine:3.20` 且已自带 `tar` 与静态二进制，离线节点 100% 本地存在）。
- **验收标准**：
  - 单测验证自定义 `HELPER_IMAGE` 与运行时命令分派（Docker / Podman）。
  - 243 测试服验证移除/无 `alpine:3.20` 场景下的辅助容器工作流（若采用自身镜像回退策略）。

### P1-2 修复前端菜单高亮缺失 & 清理死代码与空目录

- **变更项**：
  - 在 `web/src/layouts/menuConfig.ts` 的 `ROUTE_TO_MENU_KEY` 补齐：
    - `'agent-container-detail': 'agent-containers'`
    - `'agent-volume-files': 'agent-volumes'`
  - 删除确认无引用的旧外部编排死代码（先通过 CodeGraph 与 grep 复核所有测试及引用）：
    - `web/src/views/ExternalStackDetailView.vue`
    - `web/src/components/external/ExternalStackOverview.vue`
    - `web/src/components/external/ExternalStackLogs.vue`
    - `web/src/components/external/ExternalStackContainers.vue`
  - 删除空目录 `hub/internal/dbbackup`。
  - 清理本地未跟踪的临时调试文件 `_panic.log`（`config.local.enroll.toml` 由用户决定是否保留）。
- **验收标准**：
  - `vue-tsc --noEmit` 与全部前端契约测试通过，补充菜单高亮契约用例验证容器详情页和存储卷文件页的高亮状态。

### P1-3 同步项目文档与编号治理

- **变更项**：
  - 更新 [README.md](../README.md) 的「项目状态」「核心特性」「文档索引」，如实反映 `0.2.x` 已交付能力与当前真实边界。
  - 更新 [docs/04-roadmap.md](04-roadmap.md) 交付状态表，与当前实现对齐并指向本文档。
  - 保持已有文档外链稳定，后续新文档按递增编号（`23+`）不再撞号。

---

## 5. P2：原始核心规格补齐（下一阶段主线功能）

### P2-1 镜像仓库统一授权（02 规格第 5 节）

- **目标**：在 Hub 集中配置各镜像仓库账号/令牌，受管节点拉取私有镜像（独立拉取 & Compose 拉取/部署）时无需逐台服务器手工 `docker login`。
- **关键设计**：
  - **数据存储**：新增 PG 迁移表 `image_registries`（仓库地址、类型/别名、用户名、采用现有主密钥 `settings.key` 加密的密文密码/令牌、镜像前缀映射规则、创建/更新时间）；遵循管理权限（`admin`）控制读写，密文永不回显前端与审计。
  - **短期凭据分发（不落盘 Agent）**：
    - 独立镜像拉取：Hub 按目标镜像匹配仓库凭据，仅在当次 `image.pull` 请求载荷中通过受控加密通道下发一次性 `X-Registry-Auth`；Agent 仅在内存透传给 Docker/Podman `/images/create` 头，不写入磁盘与日志。
    - Compose 拉取/部署：Agent 通过临时内存级 `DOCKER_CONFIG` 目录（`0700`，执行完毕立即 `defer` 销毁，且不写入持久化工作区）或等效认证注入完成 `compose pull/up`，避免污染宿主机 `~/.docker/config.json`。
  - **凭据使用记录**：在审计表记录“谁在何时通过哪个仓库配置拉取了哪个镜像”（不记凭据本身）。
  - **前端界面**：在「系统设置」新增「镜像仓库」页签，支持增删改、连接测试（可选）与前缀映射配置。
- **边界（本次不做）**：不做镜像仓库服务端；不做匿名仓库扫描代理。
- **验收标准**：
  - 后端加密落库、密文脱敏、权限隔离、前缀匹配单元测试 + PG 集成测试通过。
  - 243 测试服验证对接真实私有仓库（或本地带鉴权测试 registry）完成独立镜像拉取与 Compose 部署，确认 Agent 磁盘无残留明文凭据。

### P2-2 编排备份闭环（列表 / 下载 / 恢复 / 保留清理）

- **目标**：补齐当前“只写盘不能管”的短板，使编排备份形成可用闭环。
- **关键设计**：
  - **协议扩展**：新增 `compose.backup.list`、`compose.backup.delete`、`compose.backup.restore` 及流式下载原语（复用现有分块下载机制，有界大小保护）。
  - **保留策略**：支持按项目设置最大保留份数/天数，备份完成后自动清理超期旧目录，防止磁盘被无限打满。
  - **恢复安全边界**：恢复前明确预览将覆盖的配置与卷清单，要求二次确认；涉及卷恢复时明确要求先停服务（或提供显式勾选停服恢复），拒绝在运行态静默覆盖数据卷；恢复过程复用 P0-1 的流式 tar 通道。
  - **前端界面**：在编排详情页新增「备份管理」面板（查看历史备份、大小、包含卷清单、下载、恢复、删除）。
- **验收标准**：
  - 243 测试服完成「备份 → 篡改/删除数据 → 恢复 → 校验内容还原」端到端闭环验证。

### P2-3 编排漂移 Diff 对比与配置版本历史/回滚

- **目标**：把现有的「哈希漂移告警」升级为可处理的运维闭环。
- **关键设计**：
  - **配置历史**：Hub 每次保存编排（YAML + `.env`）写入历史快照表（保留最近 N 个版本，如 20 版；`.env` 权限与现有 `manage` 隔离规则一致）。
  - **漂移对比与裁决**：当检测到 Hub 与 Agent 配置哈希不一致时，拉取 Agent 侧当前配置（需 `manage` 权限），前端并排展示 Diff 视图，由操作员人工选择「以 Hub 为准覆盖下发」或「采纳服务器版本回写 Hub」，绝不自动合并。
  - **版本回滚**：允许在历史列表中对比任意历史版本与当前版本，一键恢复为新版本保存（走现有 CAS 版本锁）。

### P2-4 跨服务器迁移增强（预检 / 一致性策略 / 残留清理）

- **目标**：拉齐 [02 规格第 4 节](02-features.md) 的关键生产护栏。
- **关键设计**：
  - **迁移前预检（Dry-run / Preflight）**：校验目标架构（`amd64/arm64` 是否匹配）、目标磁盘可用空间与待迁镜像/卷总大小的比对、目标端口占用冲突、目标同名项目/卷冲突，并在弹窗清晰呈现阻塞项与警告项。
  - **可选停源一致性**：迁移选项增加「迁移数据卷前先停止源编排」（默认关闭、含明确提示），给数据库/有状态服务提供一致性窗口。
  - **残留一键清理**：迁移中途失败产生 `Residual` 时，支持在任务结果页一键清理本次迁移新建的目标编排记录/卷/镜像（仅按本次归属标签精准清理，绝不误删已有资源）。

### P2-5 Compose 完整项目形态（按需分步）

- 评估并分步支持：`env_file` 外部文件引用、多文件 `-f` 叠加、随项目托管的小型配置文件（如 `conf.d/`）。此项涉及工作区多文件同步、联合哈希与大小限额，建议在 P2-1~P2-3 稳定后单独立项细化规格。

---

## 6. P3：运维体验与能力扩展（候选池，按需挑选）

| 编号 | 功能项 | 价值与范围说明 |
| --- | --- | --- |
| **P3-1** | **单机资源创建与基础编辑** | 新增：新建网络（驱动/子网/网关）、容器接入/断开网络、新建存储卷、镜像手动打标签（Tag）；按需评估是否增加独立容器创建表单（`docker run`）。 |
| **P3-2** | **实时流式日志与交互式终端** | 为容器/编排日志增加 WebSocket/SSE 增量流（替代高频轮询）；独立流式通道支持容器交互式 PTY 终端（与现有控制面信令通道隔离，避免撑爆出站队列）。 |
| **P3-3** | **Agent 离线本地 CLI 对齐** | 利用已注册的 `LocalMethod*` 处理器，在 `arkade-agent` CLI 补齐 `restart / rm / exec` 及 `compose ps / up / down / restart / logs`，让断网离线自治真正覆盖编排场景。 |
| **P3-4** | **监控与通知扩展** | 扩展 7 天历史指标支持按需纳入独立容器；增加宿主机 CPU/内存/磁盘历史趋势与磁盘满阈值告警；通知渠道新增通用 Webhook、企业微信、飞书。 |
| **P3-5** | **批量容器操作与能力协商** | 容器列表支持多选批量启停/重启/删除；前端基于 Agent 上报的 `Capabilities` 列表对旧版节点自动置灰并提示不支持的能力。 |
| **P3-6** | **定时任务与巡检** | 支持按 Cron 配置编排定时备份（结合 P2-2 保留策略）与定期巡检报告。 |
| **P3-7** | **重文件持续瘦身** | 将 450~640 行的核心前端视图/弹窗与 Go 引擎文件（`StackOperationModal.vue`、`ContainerListView.vue`、`ImageListView.vue`、`AgentListView.vue`、`monitor/engine.go` 等）按职责拆分为短小模块。 |

---

## 7. 开工前待确认事项

在正式动代码之前，请先确认以下 5 项边界决策：

1. **P0 + P1 是否合并为首轮修复批次（发布 `0.2.1`）？**  
   建议把 P0-1~P0-4 和 P1-1~P1-3 打包为一轮纯修复/加固发布（补丁号 +1），修完在 243 测试服完成容器化真机回归后再开启 P2 新功能。
2. **辅助容器镜像策略（P1-1）**：  
   当目标节点本地没有 `alpine:3.20` 时，是否允许默认回退使用当前运行的 `arkade-agent` / `arkade-hub` 同款镜像（天然基于 `alpine:3.20`、离线节点 100% 本地存在），同时保留 `HELPER_IMAGE` 显式覆盖项？
3. **CSRF 自定义请求头（P0-3）兼容性**：  
   除了网页前端与 MCP（Bearer 通道不受影响）之外，是否有外部脚本直接用 Cookie 调 Hub 写接口？若没有，启用 `Sec-Fetch-Site` + `X-Arkade-Request` 不会造成任何破坏性兼容问题。
4. **P2 功能排期优先级**：  
   在「镜像仓库统一授权（P2-1）」「编排备份闭环（P2-2）」「漂移 Diff 与版本回滚（P2-3）」「跨服务器迁移增强（P2-4）」四项中，确认最优先启动哪一项？
5. **P3 体验项取舍**：  
   「交互式 PTY 终端 + 实时流式日志（P3-2）」「单机网络/卷创建（P3-1）」「离线 CLI 补齐（P3-3）」「批量容器操作（P3-5）」中，哪些属于当前刚需、哪些继续后置？
