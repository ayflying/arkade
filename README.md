<p align="center">
  <img src="docs/assets/logo.svg" alt="Arkade Logo" width="88" height="88" />
</p>

<h1 align="center">Arkade（容器方舟）</h1>

<p align="center">
  <strong>轻量、自托管的多服务器容器与 Kubernetes / K3s 管理平台</strong><br />
  内置本机执行 · 远程反向代理 · 离线自治 · 编排双份同步 · 跨节点迁移 · 原生 MCP 接入
</p>

<p align="center">
  <code>当前版本：0.27.1</code> · <code>Go 1.24 + Vue 3 + PostgreSQL</code> · <code>Apache-2.0</code>
</p>

<p align="center">
  <img src="docs/assets/arkade-demo.gif" alt="Arkade 界面功能演示（已脱敏）" width="100%" />
</p>

---

## 这是什么

**Arkade（中文名：容器方舟）** 是一个面向多节点与混合环境设计的自托管容器和集群管理平台，统一覆盖 **Docker / Podman 单机容器与 Compose 编排** 以及 **Kubernetes / K3s 集群管理**，无需在被管服务器暴露入站端口，也不要求每台机器都能访问公网镜像仓库。

它采用 **「Hub 默认内置本机执行 + 远程服务器部署轻量 Agent」** 的主从架构：

- **主程序（Hub）**：提供 Web 控制面、用户与用户组权限隔离、OIDC 单点登录、主机与容器监控告警、编排托管与版本历史、镜像仓库统一凭据、跨节点迁移协调及 AI MCP 接口；默认在进程内复用 `agent/embedded` 包直接管理本机容器，无需额外起一个本地 Agent 容器。
- **代理程序（Agent）**：部署在远程受管服务器或 Kubernetes / K3s 集群中，通过 WebSocket 主动反向连接 Hub，负责容器与 Compose 编排执行、K8s 资源与 YAML 编排操作、存储卷文件管理以及镜像与数据卷搬运。

本机内置执行面固定标识为 `agent-local`，工作目录为 `/data/local`，与设置主密钥共用单个 `/data` 数据卷。若只想运行纯控制面，可设置 `LOCAL_ENABLED=false` 或配置 `local.enabled=false` 后重启 Hub 并移除容器 socket 挂载。Hub 使用 PostgreSQL 作为唯一业务数据库，详见 [内置本机执行](docs/21-embedded-local.md)。

## 核心特性

| 模块 | 能力说明 |
| --- | --- |
| **本机内置、远程反连** | Hub 默认内置本机执行面；远程 Agent 主动反向连接 Hub，服务器无需暴露入站端口，穿透 NAT / 内网防火墙 |
| **多引擎与 K8s / K3s 支持** | 同时支持 Docker、Podman 以及原生 Kubernetes / K3s 集群管理（节点、工作负载扩缩容/换镜像/重启、Pod 日志与终端、网络/配置存储及多文档 YAML 编排） |
| **离线自治与批量升级** | 远程 Agent 断网失联时仍可通过本地 CLI 管理容器与 Compose 编排；支持在服务器列表一键更新远程 Agent 及自更新安全重试 |
| **编排双份与实时同步** | Compose YAML、`.env` 与 `profiles` 在 Hub 与节点双份托管；服务器直接修改编排文件可自动同步回 Hub，支持历史版本回滚与一键备份还原 |
| **既有项目无缝纳管** | 自动发现外部部署工具或手工运行的 Compose 项目，支持多候选目录 `.env` 探测、原路径原地接管与无损解除纳管 |
| **跨服务器完整迁移** | 配置 + 镜像 + 数据卷一体化跨节点迁移，内置架构/磁盘/端口/同名冲突预检、可选停源一致性及失败残留一键清理 |
| **主机与容器可观测** | 多列主机监控卡片、24h~30d 每小时资源与流量聚合曲线、容器 7 天历史指标、实时增量日志（SSE）、交互式 PTY 终端、OTLP/HTTP 热上报与多渠道告警 |
| **镜像仓库统一授权** | Hub 集中加密保存多套公有/私有 OCI 镜像仓库凭据并支持前缀映射，拉取镜像或部署编排时按次短期下发、Agent 侧零落盘 |
| **AI 原生管理（MCP）** | 内置 Streamable HTTP MCP 服务端，按用户隔离密钥与权限，提供 38 个精简核心工具（覆盖 Compose、容器、镜像、网络、卷及 K8s / K3s） |
| **企业级权限与安全** | 本地账号 + OIDC 登录、多用户与用户组三档权限（查看/操作/管理）、全量写操作审计与反向代理无关的 CSRF 双重防线 |

## 技术栈

| 层 | 选型 | 理由 |
| --- | --- | --- |
| 主程序 Hub | Go (GoFrame) + PostgreSQL | 容器与 K8s 生态 SDK 成熟，单二进制交付，流式传输与版本化建表稳健 |
| 代理程序 Agent | Go | 静态交叉编译、无 glibc 依赖，支持 Docker / Podman / Kubernetes 运行时 |
| 前端 | Vue 3 + Vite + TypeScript + Pinia + Naive UI | 轻量响应式体验，内置 CodeMirror YAML 编辑器与 xterm 交互终端 |
| 通信 | 本机进程内 Registry；远程 WebSocket + 统一消息信封 | 本机零网络绕行；远程反向长连接穿透 NAT 与反向代理友好 |

## 文档索引

- [01 架构设计](docs/01-architecture.md) — 主从拓扑、连接协议、状态模型与安全边界
- [02 功能规格](docs/02-features.md) — 编排双份、既有项目接管、跨机迁移、镜像同步与仓库统一授权
- [03 技术选型](docs/03-tech-stack.md) — Go + Vue 的取舍与落地约定
- [04 路线图与交付状态](docs/04-roadmap.md) — 阶段交付状态、验证口径与演进边界
- [05 已决策项](docs/05-decisions.md) — 已拍板的技术与架构决策
- [20 容器监控与通知](docs/20-container-monitoring.md) — 监控采集、告警阈值、多渠道通知与主密钥备份
- [21 内置本机执行](docs/21-embedded-local.md) — 本机/远程拓扑、运行权限、开关与持久化
- [21 用户、设置与 OIDC](docs/21-users-settings-oidc.md) — 多用户、用户组授权与 OIDC 单点登录
- [22 用 AI 管理 Arkade（MCP）](docs/22-mcp.md) — 个人 MCP 密钥、客户端接入与 38 个核心运维工具说明
- [23 开发与演进计划](docs/23-development-plan.md) — 分阶段工程加固与迭代脉络

## 目录结构

```text
arkade/
├── README.md
├── VERSION            # 唯一发布版本源（不带 v）
├── docs/              # 架构、功能规格与运维文档（含 Logo 与演示资源）
├── protocol/          # 共享协议模块（信封、方法名、载荷定义，Hub 与 Agent 共用）
├── hub/               # 主程序（Go，控制面 + 内置本机执行面 + MCP）
├── agent/             # 代理程序（Go，部署在远程服务器或 K8s / K3s 集群）
├── web/               # 前端控制面（Vue 3 + TypeScript）
└── deploy/            # 容器编排模板与 systemd 部署清单
```

## 容器部署

提供三套仅使用 `image` 的官方编排模板（不包含 `build`）；常规参数直接写在编排中，密码与密钥放入 `.env`，无需手工维护 TOML。Hub 镜像已内置 Docker CLI 与 Compose；启用本机执行时，Hub 以 root 运行并挂载宿主 Docker socket，请仅授予受信任管理员访问权限。

- [仅 Hub](deploy/docker/hub-compose.yml)：默认内置本机执行，连接已有 PostgreSQL；单个 `arkade-hub-data` 卷挂载 `/data`（包含 `settings.key` 与本机工作目录 `local`）。纯控制面模式可将 `LOCAL_ENABLED` 设为 `false` 并移除 socket 挂载。
- [仅 Agent](deploy/docker/agent-compose.yml)：部署在远程受管服务器，填好 `HUB_URL` 与后台生成的专属 `AGENT_TOKEN` 即可反向接入。
- [Hub + PostgreSQL 合并编排](deploy/docker/combined-compose.yml)：单机一键拉起 Hub（含本机执行）与 PostgreSQL，各使用独立持久化数据卷。

> 两套 Hub 编排二选一，不要同时运行同名容器；日常备份请覆盖 PostgreSQL 数据库与 `/data` 卷，更新或重启时避免使用 `down -v`。

详细配置样例与 Agent 专属密钥生成步骤见 [容器部署说明](deploy/docker/README.md)；数据库初始化与恢复演练见 [PostgreSQL 部署与备份](docs/18-manual-goframe-deployment.md)。

Hub 新建登录会话默认有效 **30 天（2,592,000 秒）**，可在管理后台「系统设置」实时调整（无需重启，影响新登录）。

## 源码快速开始

前置环境：Go 1.24+、Node 20+、pnpm、PostgreSQL。

```bash
# 1. 构建前端静态资源
cd web && pnpm install && pnpm build

# 2. 构建并初始化 Hub 配置
cd ../hub && go build -o bin/arkade-hub ./cmd/hub
./bin/arkade-hub -init-config -c config.toml   # 按需填写 PostgreSQL DSN

# 3. 启动 Hub（初始管理员密码必须显式提供，代码内无默认密码）
INITIAL_PASS='你的初始管理员密码' ./bin/arkade-hub -c config.toml

# 4. 可选：在远程受管节点构建并启动 Agent（Hub 本机无需部署）
cd ../agent && go build -o bin/arkade-agent ./cmd/agent
./bin/arkade-agent run -c agent.toml

# 5. 浏览器访问 http://127.0.0.1:8080 登录控制面
```

远程 Agent 在与 Hub 失联期间，仍可直接在目标服务器通过本地 CLI 执行日常容器与 Compose 维护：

```bash
./arkade-agent ps                 # 列出本机容器
./arkade-agent start <id|name>
./arkade-agent stop <id|name>
./arkade-agent logs <id|name> -n 100
./arkade-agent compose ps <stack> # 查看本地编排状态
```

## 当前版本能力（`0.27.x`）

- **Hub 控制面**：本地账号与 OIDC 登录、多用户与用户组权限隔离、内置本机执行面（`agent-local`）、远程 Agent 专属密钥全生命周期管理与一键更新、镜像仓库统一加密授权（多仓库 + 前缀映射 + 短期按次分发 + 凭据审计）、编排配置版本历史回滚与实时同步、编排定时/手动备份及上传还原、跨服务器迁移预检与残留清理、多主机监控卡片与 24h~30d 每小时资源聚合曲线、容器 7 天历史指标、OTLP/HTTP 日志与指标热上报、多渠道告警通知（钉钉/企业微信/飞书/通用 Webhook/SMTP）、全量写操作审计、38 工具精简 MCP（含 K8s / K3s）及 PostgreSQL 版本化迁移器（29 表）。
- **Agent 执行面**：Docker / Podman / Kubernetes（K3s）运行时适配、反向 WebSocket 指数退避重连与在线能力协商、本地 CLI 离线自治、Compose（含 `.env` 与 `profiles`）双份存储与同路径原地接管/无损解除纳管、外部编排多候选目录 `.env` 自动探测、实时增量日志 SSE、隔离 PTY 交互终端、存储卷文件管理（含非 root 权限卷支持与辅助镜像回退）、镜像拉取/导入/导出/跨节点传输、容器网络热接入与断开、大镜像长耗时拉取保护与自更新助手安全清理重试。
- **Web 前端**：多主机监控仪表盘与每小时聚合曲线、服务器列表与一键更新、Docker/Podman 编排列表/详情（YAML 代码高亮、`.env` 编辑、Profiles、存储卷页签、备份管理、历史回滚、迁移弹窗）、容器列表/详情/实时日志/交互终端、镜像/网络/存储卷及卷内文件浏览器、Kubernetes / K3s 集群视图（应用编排、工作负载、容器组、集群节点、服务与路由、配置与存储）、操作审计、用户与用户组、系统设置（基础/OIDC/监控/遥测/镜像仓库）与个人设置（含 MCP 密钥管理）。
- **已知边界**：内置本机 `online` 仅表示进程内执行可用，不代表容器引擎健康；Podman 与特定 K8s 发行版细节仍需按宿主实际环境验证；Windows 本地开发机仅做单测与类型检查，容器级回归及多架构镜像构建统一在 Linux CI 环境完成。

## 命名说明

- **Arkade**：中文直译「方舟」，取其稳固承载、离线可托底之意。
- **容器方舟**：中文正式名称，日常简称「方舟」。

## 许可证

本项目采用 [Apache License 2.0](LICENSE) 开源协议，允许商用与二次开发并附带专利授权与商标条款。再分发时请按协议保留 [NOTICE](NOTICE) 文件中的署名信息。

Copyright 2026 Arkade Authors

## 安全

发现安全问题请勿公开提交 Issue，请按 [SECURITY.md](SECURITY.md) 中的渠道私下报告。
