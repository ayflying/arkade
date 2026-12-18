package cli

import (
	"context"
	"flag"
	"fmt"
	"io"
	"os"
	"os/signal"
	"syscall"

	"arkade/agent/internal/config"
	"arkade/agent/internal/handler"
	"arkade/agent/internal/runtime"
)

// cmdRun 实现 `arkade-agent run`：服务模式，连回 Hub。
//
// 生命周期：
//
//	读配置 → 校验 → 建运行时 → 建注册表 → 建连接器 → 阻塞运行
//	收到 SIGINT/SIGTERM → 取消 context → 正常退出（systemd 依赖这个行为）
func cmdRun(args []string, stderr io.Writer) int {
	fs := flag.NewFlagSet("run", flag.ContinueOnError)
	fs.SetOutput(stderr)
	cfgPath := fs.String("c", "", "配置文件路径（可选，省略时使用默认值与环境变量）")
	if err := fs.Parse(args); err != nil {
		return exitUsage
	}

	cfg, err := config.Load(*cfgPath)
	if err != nil {
		fmt.Fprintf(stderr, "错误: %v\n", err)
		return exitFail
	}
	// 服务模式才需要 hub_url/token；本地命令刻意不做这项校验（见 config.Validate 注释）。
	if err := cfg.Validate(); err != nil {
		fmt.Fprintf(stderr, "错误: %v\n", err)
		return exitFail
	}

	log, err := newServiceLogger(cfg)
	if err != nil {
		fmt.Fprintf(stderr, "错误: %v\n", err)
		return exitFail
	}

	// 安全提醒：如果凭据是从配置文件里读到（而不是环境变量），说明令牌已经落盘，
	// 它会随配置文件一起被备份、复制、下发。这里不拒绝启动（那会让老部署突然起不来），
	// 但必须显式警告，否则这个坏习惯会一直悄悄存在。
	if config.TokenFromFile(*cfgPath) {
		log.Warn("安全提醒：检测到配置文件里写有 token，建议改为环境变量 AGENT_TOKEN 注入。" +
			"配置文件容易被备份或复制，明文令牌会随之扩散。")
	}

	rt, probeErr := createRuntime(cfg)
	if probeErr != nil {
		// 服务模式下不因为运行时探测失败就退出：Agent 仍应连上 Hub 并上报
		// "这台机器引擎不可用"，否则运维只能上机器看日志才知道原因。
		log.Warn("运行时探测失败，将以「无运行时」状态继续运行", "error", probeErr)
		rt = runtime.NewNone("")
	}
	info, _ := rt.Info(context.Background())
	if info.Kind == runtime.KindNone {
		log.Warn("本机未检测到 Docker / Podman，容器相关命令将返回 unsupported")
	} else {
		log.Info("运行时探测完成",
			"类型", string(info.Kind), "版本", info.Version,
			"端点", info.Endpoint, "rootless", info.Rootless)
	}

	// ============================ 生命周期上下文必须先就绪 ============================
	// systemd stop 发 SIGTERM，Ctrl+C 发 SIGINT，两者都走优雅退出。
	//
	// 它必须**先于**任何长任务子系统创建：编排镜像更新任务挂在它上面，
	// 若反过来（先建任务表、后建 ctx），任务表拿到的是 nil/Background，
	// 优雅退出时就不会取消正在跑的 compose 子进程，留下孤儿进程继续拉镜像。
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	// 注册表在服务模式与本地模式里都是同一份构造方式，见 localSetup。
	reg := handler.NewRegistry()
	if info.Kind == runtime.KindKubernetes {
		// Kubernetes 模式只注册 K8s 与运行时信息处理器，避免向 Hub 虚报 Docker Compose/镜像传输能力。
		handler.RegisterDefaultsFull(reg, rt, nil, nil, "", log)
	} else {
		composeMgr := buildComposeManager(cfg, rt)
		// 把 Agent 生命周期交给 compose：镜像更新任务据此随退出一起取消。
		if composeMgr != nil {
			composeMgr.RootCtx = ctx
		}
		// 镜像传输管理器与迁移临时区必须来自同一次 data_dir 判断，
		// 因此在这里一起取得，避免"镜像能传但卷不能迁"这种半可用状态。
		// 迁移的卷归档必须传临时区，否则注册表只会注册 compose.import，
		// 界面上能点迁移、跑到卷那一步才报"方法不存在"——那种失败很难归因。
		imageMgr, transferRoot := buildTransferManagers(cfg, rt)
		handler.RegisterDefaultsFull(reg, rt, composeMgr, imageMgr, transferRoot, log)
		if imageMgr != nil {
			go imageMgr.RunSweeper(ctx)
			defer imageMgr.Close()
		}
	}
	// 取消全部进行中的镜像更新任务（含其 compose 子进程）。
	// 注册在 Registry 上而不是单独 defer：这样任何持有 Registry 的
	// 部署路径（服务模式 / 本地模式）都会经过它，不会漏接线。
	defer reg.Close()

	// 仅独立运行的远端 Agent 注册自动卸载处理器：
	// 当管理员在 Hub 删除在线服务器时，自动清理 Agent 自身容器或 K8s 工作负载。
	handler.RegisterSelfUninstall(reg, rt, log)

	agent, err := buildLinkAgent(cfg, log, rt, reg)
	if err != nil {
		fmt.Fprintf(stderr, "错误: 构造连接器失败: %v\n", err)
		return exitFail
	}
	// 注册独立通道的交互式 PTY 终端能力（Docker 容器终端或 K8s Pod 终端），
	// 必须在 agent.Run 握手之前登记，以便 hello 能力清单诚实上报。
	handler.RegisterTerminal(reg, rt, agent.DialTerminal, ctx, log)

	// 后台回收本程序遗留的 helper 容器（volume 文件助手 / 编排配置助手）。
	//
	// 这些容器的正常删除写在请求的 defer 里，进程被重启或引擎短暂故障时
	// defer 不会执行，它们就会永久留在容器列表里（现场曾积累到几十个）。
	// 这里补一条只认自己标签与名字前缀的兜底回收，见 runtime/helper_reaper.go。
	if reaper, ok := rt.(interface {
		RunHelperReaper(context.Context, func(int, error))
	}); ok {
		go reaper.RunHelperReaper(ctx, func(removed int, err error) {
			if err != nil {
				log.Warn("回收残留 helper 容器未完全成功", "已删除", removed, "error", err)
				return
			}
			if removed > 0 {
				log.Info("已回收残留 helper 容器", "数量", removed)
			}
		})
	}

	log.Info("Agent 启动", "版本", Version, "hub", cfg.HubURL, "数据目录", cfg.DataDir)
	if err := agent.Run(ctx); err != nil {
		log.Error("连接循环异常退出", "error", err)
		return exitFail
	}
	log.Info("Agent 已停止")
	return exitOK
}
