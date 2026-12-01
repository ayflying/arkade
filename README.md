# Arkade（容器方舟）

> 一个不受 Portainer 局限的容器管理平台：主从架构、多引擎兼容、离线自治、迁移与镜像同步。

## 这是什么

Arkade（中文名：容器方舟）是一个用于管理多台服务器上容器的平台。它参考 Portainer 的使用方式，但不绑定 Docker，也不要求每台机器都能连外网。

它采用「Hub 默认内置本机执行，远程服务器部署 Agent」的架构：

- **主程序（Hub）**：提供 Web 界面、用户鉴权、服务器管理、编排下发、镜像仓库凭据集中配置与迁移任务编排；默认还在进程内管理本机容器。内置执行复用 Agent 的公开 embedded 包，经内部 Registry 调用，不另起本地 WebSocket 连接、不创建本机接入 Token。
- **代理程序（Agent）**：只需部署在远程受管服务器上，主动反向连接 Hub，执行该服务器的容器操作、编排文件落盘及镜像与数据卷搬运。同机不必再部署一个独立 Agent。

本机固定标识为 `agent-local`，容器工作目录为 `/data/local`，与设置主密钥共用单个 `/data` 卷。只想运行控制面时，可设置 `LOCAL_ENABLED=false` 或配置 `local.enabled=false` 后重启 Hub，并移除容器 socket 挂载。Hub 仍必须连接 PostgreSQL。详见 [内置本机执行](<docs/21-embedded-local.md>)。

## 核心特性

| 特性 | 说明 |
| --- | --- |
| 本机内置、远程代理 | Hub 默认复用 Agent 执行能力管理本机；远程服务器由独立 Agent 执行 |
| 远程反向连接 | 远程 Agent 主动连接 Hub，服务器不需要暴露入站端口，内网/NAT 后可管 |
| 远程离线自治 | Hub 失联时，远程 Agent 仍可通过本地 CLI 操作所在服务器的容器与编排；内置执行随 Hub 停止 |
| 编排双份 | 编排文件在主程序与 Agent 本地各存一份，主程序挂了服务器仍能自跑 |
| 接管既有容器 | 支持接管宝塔等外部工具部署的容器与编排，并保留来源标记 |
| 容器迁移 | 配置 + 镜像 + 数据卷一起迁移，支持预检、断点续传、校验与回滚 |
| 本地镜像同步 | 无外网仓库的服务器之间，可手动点对点同步本地镜像 |
| 仓库统一授权 | 主程序集中配置镜像仓库凭据，各 Agent 无需逐台登录 |
| 多引擎兼容 | 设计上兼容 Docker / Podman / containerd 等运行时（分期接入） |

## 技术栈

| 层 | 选型 | 理由 |
| --- | --- | --- |
| 主程序 Hub | Go | 容器生态 SDK 成熟，单二进制部署，流式传输顺手 |
| 代理程序 Agent | Go | 静态交叉编译，丢到任意服务器即可运行，无 glibc 依赖 |
| 前端 | Vue 3 + Vite + TypeScript + Pinia | 与既有项目栈一致，开发效率高 |
| 通信 | 本机进程内 Registry；远程 WebSocket + 消息信封 | 本机不绕网络；远程反向连接穿 NAT/反代友好 |

### 为什么不是 Rust

这个工程的核心负载是 I/O（转发 Docker API、搬运镜像层、读写数据卷），语言层的性能不构成瓶颈；而容器生态的现成 SDK、静态单二进制分发、流式管道写法都是 Go 的强项。Rust 更适合局部替换（高频采集、加密校验类 sidecar），不适合作主载体。详见 [docs/01-architecture.md](docs/01-architecture.md)。

## 文档索引

- [01 架构设计](docs/01-architecture.md) — 主从拓扑、连接协议、状态模型、安全边界
- [02 功能规格](docs/02-features.md) — 编排双份、接管、迁移、镜像同步、仓库授权
- [03 技术选型](docs/03-tech-stack.md) — Go + Vue 的取舍与落地约定
- [04 路线图](docs/04-roadmap.md) — 分期计划与验收口径
- [05 已决策项](docs/05-decisions.md) — 已拍板的技术与范围决策（开发以此为准）
- [20 容器监控与通知](<docs/20-container-monitoring.md>) — 后台启用步骤、钉钉/SMTP、告警边界与主密钥备份
- [21 内置本机执行](<docs/21-embedded-local.md>) — 本机/远程拓扑、运行权限、开关与持久化
- [22 用 AI 管理 Arkade](<docs/22-mcp.md>) — MCP 密钥、客户端接入、可用运维工具与风险

## 目录结构

```
arkade/
├── README.md
├── docs/              # 设计文档
├── protocol/          # 共享协议模块（信封、方法名、载荷定义，Hub 与 Agent 共用）
├── hub/               # 主程序（Go，控制面）
├── agent/             # 代理程序（Go，部署在被管服务器）
├── web/               # 前端（Vue 3）
└── deploy/            # 配置模板与 systemd 单元
```

## 容器部署

提供三套仅使用 `image` 的编排，不包含 `build`；普通参数直接写在编排中，只有密码、令牌使用 `.env`，不再要求挂载 TOML。Hub 镜像包含 Docker CLI 与 Compose；启用本机执行时，Hub 以 root 运行并挂载宿主 Docker socket，该权限近似宿主 root，必须只授予受信管理员。

- [仅 Hub](<deploy/docker/hub-compose.yml>)：默认内置本机执行，连接已有 PostgreSQL，不创建数据库服务或数据库卷。一个 `arkade-hub-data` 卷挂载 `/data`，包含 `settings.key` 与本机工作目录 `local`；socket 为 bind mount，不是第二个数据卷。须修改 PG 地址并确保容器网络可达；纯控制面可关闭本机执行并移除 socket。
- [仅 Agent](<deploy/docker/agent-compose.yml>)：部署在远程受管服务器。
- [Hub 本机执行 + PostgreSQL 合并编排](<deploy/docker/combined-compose.yml>)：Hub 与 PostgreSQL 两个容器，Hub 使用单个 `/data` 卷，数据库使用独立卷。

两套 Hub 编排二选一，不叠加启动同名容器。新安装不提供历史版本或多卷兼容流程；日常备份应覆盖数据库及 `/data`，不要用 `down -v` 删除需要保留的数据。

数据库仅支持 PostgreSQL，使用 GoFrame 官方驱动和版本化建表。数据库密码放对应凭据样例，PG 地址、用户名、库名直接写编排；PostgreSQL 数据与 Hub 的 OIDC 加密主密钥分别持久化。

配置样例及创建 Agent 专属密钥的步骤见 [容器部署说明](<deploy/docker/README.md>)。容器无需 TOML，生产固定镜像版本，更新前备份数据库与数据卷。架构见 [GoFrame 分层](<docs/17-goframe-migration.md>)，安装与恢复演练见 [PostgreSQL 部署与备份](<docs/18-manual-goframe-deployment.md>)。

Hub 新建登录会话默认有效 **30 天（2,592,000 秒）**。本地密码和 OIDC 登录都以管理后台的系统设置为准；TOML 的 `auth.session_ttl` 与环境变量 `SESSION_TTL` 只配置回退值，不覆盖数据库。升级仅将从未保存过系统设置的旧 24 小时默认值调至 30 天；已保存的设置（包括明确设为 24 小时）会保留。设置变更无需重启，只影响新登录，已有会话仍按原时间到期。

## 源码快速开始

前置：Go 1.24+、Node 20+、pnpm。

```bash
# 1. 构建前端
cd web && pnpm install && pnpm build

# 2. 准备 Hub 配置
cd ../hub && go build -o bin/arkade-hub ./cmd/hub
./bin/arkade-hub -init-config -c config.toml   # 生成模板后修改

# 3. 配置可用的 PostgreSQL DSN 后启动 Hub
# 默认内置本机执行；需本机 Docker/Compose 与相应权限
# 初始管理员密码必须显式提供，代码内无默认密码
INITIAL_PASS='你的初始管理员密码' ./bin/arkade-hub -c config.toml

# 4. 可选：仅在远程被管服务器构建并启动 Agent（Hub 本机不需要）
cd ../agent && go build -o bin/arkade-agent ./cmd/agent
./bin/arkade-agent run -c agent.toml

# 5. 浏览器打开 http://127.0.0.1:8080 ，用配置里的管理员账号登录
```

远程 Agent 与 Hub 失联时仍可通过该服务器的本地 CLI 管理（决策 D-05）。Hub 内置执行不等于一个独立离线守护进程：Hub 停止后其管理、采集与通知也会停止，已有容器是否继续运行由容器运行时与自身重启策略决定。远程 Agent 的命令示例：

```bash
./arkade-agent ps                 # 列出本机容器
./arkade-agent start <id|name>
./arkade-agent stop <id|name>
./arkade-agent logs <id|name> -n 100
```

## 项目状态

当前已发布至 **`0.6.x`**，Hub + 内置本机执行面 + 远程 Agent + Web 控制面核心闭环均已实现并持续在真实 Docker 环境回归：

- **Hub 控制面**：本地账号与 OIDC 登录鉴权、多用户与用户组权限隔离、内置本机执行面（`agent-local`）、远程 Agent 专属密钥预建/重置/吊销、**镜像仓库统一授权**（多仓库加密存储、镜像前缀映射、按次短期分发与凭据使用审计）、**编排备份闭环**（历史备份列表/分片流式下载/带停服保护的数据卷恢复/自动保留清理）、**编排配置漂移 Diff 与历史版本回滚**（红绿行级 Diff、`.env` 键级脱敏对比、显式二选一漂移解决与最近 20 版一键回滚）、**跨服务器迁移增强**（架构/磁盘/端口/同名卷预检、可选停源一致性与失败残留一键清理）、操作审计（覆盖全部写接口）、容器资源实时指标与 7 天历史曲线、钉钉/邮件告警通知、按用户隔离的 MCP（Streamable HTTP）接入、PostgreSQL 版本化建表迁移器、SPA 托管、反向代理无关的 CSRF 双重防线（`Sec-Fetch-Site` + `X-Arkade-Request`）与 WebSocket 帧上限/写超时保护
- **本机边界**：`online` 仅表示进程内执行可用，不代表 Docker 健康；运行时为 `none` 时，各类资源列表可成功返回空集合，但不代表 Docker 没有资源或健康；监控、日志与实际控制不支持
- **Agent 执行面**：Docker / Podman 运行时抽象、反向连接 + 指数退避重连、心跳与快照、本地 CLI 离线自治、编排（Compose + `.env`）双份存储与流式卷备份、外部 Compose 发现与受限自动接管、存储卷文件管理、镜像拉取（内存透传 `X-Registry-Auth`）/导入/导出/跨节点迁移、Compose 短期临时 `DOCKER_CONFIG` 认证（用完即删，不落持久化目录）、跨服务器编排迁移（配置 + 镜像 + 流式数据卷）；支持通过 `HELPER_IMAGE` / `LOCAL_HELPER_IMAGE` 自定义辅助镜像，未显式配置且本地缺少 `alpine:3.20` 时自动回退容器自身镜像
- **前端界面**：仪表盘概览、服务器管理、容器列表/详情/日志/单次命令执行、编排列表/详情/新建/备份/跨服务器迁移、镜像/网络/存储卷及卷内文件管理、操作审计、用户/用户组、系统设置（基础/OIDC/监控/镜像仓库）与个人设置（含 MCP 密钥管理）

**后续主线规划**（详见 [docs/23-development-plan.md](docs/23-development-plan.md) 与 [docs/04-roadmap.md](docs/04-roadmap.md)）：编排备份列表与恢复闭环、编排漂移 Diff 与版本回滚、跨服务器迁移预检与残留清理、单机资源创建与实时流式日志/交互终端。

**已知边界**：部分场景（如容器化部署下的卷备份/迁移、Podman 完整回归、部分前端浏览器交互）仍需在真实 Linux/Docker 节点持续验收；Windows 开发机无 CGO 时 `go test -race` 依赖 CI Linux 环境执行。

## 命名说明

- **Arkade**：中文直译「方舟」，取其收纳万物、可托底之意。
- **容器方舟**：中文正式名，日常简称「方舟」。

## 许可证

本项目采用 [Apache License 2.0](LICENSE) 开源协议。

选择它的原因：Arkade 的目标是让人自己部署、自己改造、长期自托管，
Apache 2.0 既允许商用与闭源二次开发，也自带专利授权与商标条款，
比 MIT 更适合"要接进企业环境"的基础设施类项目。

再分发本项目时，请按协议要求保留 [NOTICE](NOTICE) 文件中的署名信息。

Copyright 2026 Arkade Authors

## 安全

发现安全问题请勿公开提交 Issue，请按 [SECURITY.md](SECURITY.md) 中的渠道私下报告。
