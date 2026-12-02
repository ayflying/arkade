package cli

import (
	"context"
	"flag"
	"fmt"
	"io"
	"strings"
	"time"

	"arkade/protocol/envelope"
)

// composeLocalTimeout 是离线编排动作的超时上限。
// up/down/backup 可能涉及镜像拉取或大卷打包，因此比单容器操作更宽裕。
const composeLocalTimeout = 10 * time.Minute

const composeUsage = `用法：
  arkade-agent compose ls                              列出本机已纳管与外部发现的编排
  arkade-agent compose ps      <name>                  查看指定编排的容器状态
  arkade-agent compose up      <name>                  按本地工作区配置启动或更新编排
  arkade-agent compose down    <name> [--volumes]      下线编排（默认保留数据卷）
  arkade-agent compose stop    <name> [service...]     停止编排或指定服务
  arkade-agent compose restart <name> [service...]     重启编排或指定服务
  arkade-agent compose logs    <name> [-n 200] [-s s]  查看编排日志
  arkade-agent compose backup  <name> [--volumes]      为编排创建本地备份
  arkade-agent compose backups <name>                  查看编排的本地备份历史

说明：
  所有子命令均支持 -c <config.toml>，与在线模式共用同一套 compose 处理器；
  外部发现的项目只读展示，up/down/stop/restart/backup 仅作用于本机已纳管工作区。
`

// cmdCompose 实现 `arkade-agent compose <subcommand> ...` 离线编排子命令族。
func cmdCompose(args []string, stdout, stderr io.Writer) int {
	if len(args) == 0 {
		fmt.Fprint(stdout, composeUsage)
		return exitUsage
	}
	sub, rest := args[0], args[1:]
	switch sub {
	case "ls", "list":
		return cmdComposeList(rest, stdout, stderr)
	case "ps":
		return cmdComposePS(rest, stdout, stderr)
	case "up":
		return cmdComposeUp(rest, stdout, stderr)
	case "down":
		return cmdComposeDown(rest, stdout, stderr)
	case "stop":
		return cmdComposeServiceOp(rest, stdout, stderr, "stop", "停止", envelope.LocalMethodComposeStop)
	case "restart":
		return cmdComposeServiceOp(rest, stdout, stderr, "restart", "重启", envelope.LocalMethodComposeRestart)
	case "logs":
		return cmdComposeLogs(rest, stdout, stderr)
	case "backup":
		return cmdComposeBackup(rest, stdout, stderr)
	case "backups":
		return cmdComposeBackups(rest, stdout, stderr)
	case "help", "-h", "--help":
		fmt.Fprint(stdout, composeUsage)
		return exitOK
	default:
		fmt.Fprintf(stderr, "未知 compose 子命令: %s\n\n%s", sub, composeUsage)
		return exitUsage
	}
}

// cmdComposeList 列出本机工作区已纳管编排与外部发现的编排。
func cmdComposeList(args []string, stdout, stderr io.Writer) int {
	setup, _, code, ok := prepareLocalFn(args, stderr, nil)
	if !ok {
		return code
	}

	ctx, cancel := context.WithTimeout(context.Background(), localTimeout)
	defer cancel()

	resp, err := callLocal(ctx, setup.registry, envelope.LocalMethodComposeList, nil)
	if err != nil {
		return reportError(stderr, err)
	}

	var res envelope.ComposeListResult
	if derr := envelope.DecodePayload(resp, &res); derr != nil {
		fmt.Fprintf(stderr, "错误: 解析编排列表失败: %v\n", derr)
		return exitFail
	}

	if len(res.Projects) == 0 && len(res.External) == 0 {
		fmt.Fprintln(stdout, "本机没有已纳管或外部发现的编排项目。")
		return exitOK
	}

	tw := newTabWriter(stdout)
	fmt.Fprintln(tw, "NAME\tSCOPE\tSTATUS\tRUNNING\tCONFIG HASH")
	for _, p := range res.Projects {
		fmt.Fprintf(tw, "%s\tmanaged\t%s\t%d/%d\t%s\n",
			p.Name, emptyDash(p.Status), p.Running, p.Total, emptyDash(p.ConfigHash))
	}
	for _, p := range res.External {
		fmt.Fprintf(tw, "%s\texternal\t%s\t%d/%d\t-\n",
			p.Name, emptyDash(p.Status), p.Running, p.Total)
	}
	_ = tw.Flush()
	return exitOK
}

// cmdComposePS 查看指定编排下的容器列表。
func cmdComposePS(args []string, stdout, stderr io.Writer) int {
	setup, pa, code, ok := prepareLocalFn(args, stderr, nil)
	if !ok {
		return code
	}

	name := pa.First()
	if name == "" {
		fmt.Fprintln(stderr, "错误: 需要编排项目名，例如: arkade-agent compose ps myapp")
		return exitUsage
	}

	ctx, cancel := context.WithTimeout(context.Background(), localTimeout)
	defer cancel()

	resp, err := callLocal(ctx, setup.registry, envelope.LocalMethodComposePS, envelope.ComposeOpPayload{Name: name})
	if err != nil {
		return reportError(stderr, err)
	}

	var res envelope.ContainerListResult
	if derr := envelope.DecodePayload(resp, &res); derr != nil {
		fmt.Fprintf(stderr, "错误: 解析编排容器列表失败: %v\n", derr)
		return exitFail
	}
	printContainerTable(stdout, res.Containers, fmt.Sprintf("编排 %s 当前没有容器。", name))
	return exitOK
}

// cmdComposeUp 读取本地工作区当前 compose.yml 与 .env 后，走统一 compose.up 处理器启动。
//
// 为什么先调 compose.config.read 再调 compose.up：
// 避免在 CLI 里直接拼接磁盘路径或重写一套 compose up 逻辑，继续保持"离线与在线共用同一注册表"的约定。
func cmdComposeUp(args []string, stdout, stderr io.Writer) int {
	setup, pa, code, ok := prepareLocalFn(args, stderr, nil)
	if !ok {
		return code
	}

	name := pa.First()
	if name == "" {
		fmt.Fprintln(stderr, "错误: 需要编排项目名，例如: arkade-agent compose up myapp")
		return exitUsage
	}

	ctx, cancel := context.WithTimeout(context.Background(), composeLocalTimeout)
	defer cancel()

	cfgResp, err := callLocal(ctx, setup.registry, envelope.LocalMethodComposeConfigRead, envelope.ComposeConfigReadPayload{Name: name})
	if err != nil {
		return reportError(stderr, err)
	}
	var cfgRes envelope.ComposeConfigReadResult
	if derr := envelope.DecodePayload(cfgResp, &cfgRes); derr != nil {
		fmt.Fprintf(stderr, "错误: 解析本地编排配置失败: %v\n", derr)
		return exitFail
	}

	resp, err := callLocal(ctx, setup.registry, envelope.LocalMethodComposeUp, envelope.ComposeSpecPayload{
		Name:        name,
		Content:     cfgRes.Content,
		EnvContent:  cfgRes.EnvContent,
		ContentHash: cfgRes.ConfigHash,
	})
	if err != nil {
		return reportError(stderr, err)
	}
	return printComposeOpResult(stdout, stderr, "启动", name, resp)
}

// cmdComposeDown 下线编排（默认不删卷，需显式 --volumes / -v）。
func cmdComposeDown(args []string, stdout, stderr io.Writer) int {
	removeVolumes := false
	setup, pa, code, ok := prepareLocalFn(args, stderr, func(fs *flag.FlagSet) {
		fs.BoolVar(&removeVolumes, "volumes", false, "连带删除编排声明的命名数据卷（危险操作）")
		fs.BoolVar(&removeVolumes, "v", false, "同 --volumes")
	})
	if !ok {
		return code
	}

	name := pa.First()
	if name == "" {
		fmt.Fprintln(stderr, "错误: 需要编排项目名，例如: arkade-agent compose down myapp [--volumes]")
		return exitUsage
	}

	ctx, cancel := context.WithTimeout(context.Background(), composeLocalTimeout)
	defer cancel()

	resp, err := callLocal(ctx, setup.registry, envelope.LocalMethodComposeDown, envelope.ComposeOpPayload{
		Name:          name,
		RemoveVolumes: removeVolumes,
	})
	if err != nil {
		return reportError(stderr, err)
	}
	return printComposeOpResult(stdout, stderr, "下线", name, resp)
}

// cmdComposeServiceOp 共用 stop / restart 两个按项目或服务集合操作的子命令。
func cmdComposeServiceOp(args []string, stdout, stderr io.Writer, actionEN, actionCN, method string) int {
	setup, pa, code, ok := prepareLocalFn(args, stderr, nil)
	if !ok {
		return code
	}

	if len(pa.Positional) == 0 {
		fmt.Fprintf(stderr, "错误: 需要编排项目名，例如: arkade-agent compose %s myapp [service...]\n", actionEN)
		return exitUsage
	}
	name := pa.Positional[0]
	var services []string
	if len(pa.Positional) > 1 {
		services = pa.Positional[1:]
	}

	ctx, cancel := context.WithTimeout(context.Background(), composeLocalTimeout)
	defer cancel()

	resp, err := callLocal(ctx, setup.registry, method, envelope.ComposeOpPayload{
		Name:     name,
		Services: services,
	})
	if err != nil {
		return reportError(stderr, err)
	}
	return printComposeOpResult(stdout, stderr, actionCN, name, resp)
}

// cmdComposeLogs 查看编排日志（支持 -n 末尾行数与 -s 指定服务）。
func cmdComposeLogs(args []string, stdout, stderr io.Writer) int {
	lines := 200
	service := ""
	setup, pa, code, ok := prepareLocalFn(args, stderr, func(fs *flag.FlagSet) {
		fs.IntVar(&lines, "n", 200, "只显示末尾 N 行（默认 200，上限 5000）")
		fs.StringVar(&service, "s", "", "只查看指定服务的日志")
	})
	if !ok {
		return code
	}

	name := pa.First()
	if name == "" {
		fmt.Fprintln(stderr, "错误: 需要编排项目名，例如: arkade-agent compose logs myapp -n 100")
		return exitUsage
	}
	if lines <= 0 {
		fmt.Fprintln(stderr, "错误: -n 必须是正整数")
		return exitUsage
	}

	ctx, cancel := context.WithTimeout(context.Background(), localTimeout)
	defer cancel()

	resp, err := callLocal(ctx, setup.registry, envelope.LocalMethodComposeLogs, envelope.ComposeLogsPayload{
		Name:      name,
		Service:   service,
		TailLines: lines,
	})
	if err != nil {
		return reportError(stderr, err)
	}

	var res envelope.ComposeLogsResult
	if derr := envelope.DecodePayload(resp, &res); derr != nil {
		fmt.Fprintf(stderr, "错误: 解析编排日志失败: %v\n", derr)
		return exitFail
	}
	if len(res.Lines) == 0 {
		fmt.Fprintln(stdout, "（该编排暂无日志）")
		return exitOK
	}
	for _, line := range res.Lines {
		fmt.Fprintln(stdout, line)
	}
	if res.Truncated {
		fmt.Fprintln(stderr, "提示: 日志已按行数上限截断，可用 -n 调整（上限 5000）")
	}
	return exitOK
}

// cmdComposeBackup 为指定编排创建本地备份，可选 --volumes 一并打包数据卷。
func cmdComposeBackup(args []string, stdout, stderr io.Writer) int {
	includeVolumes := false
	setup, pa, code, ok := prepareLocalFn(args, stderr, func(fs *flag.FlagSet) {
		fs.BoolVar(&includeVolumes, "volumes", false, "同时备份编排关联的数据卷内容")
	})
	if !ok {
		return code
	}

	name := pa.First()
	if name == "" {
		fmt.Fprintln(stderr, "错误: 需要编排项目名，例如: arkade-agent compose backup myapp [--volumes]")
		return exitUsage
	}

	ctx, cancel := context.WithTimeout(context.Background(), composeLocalTimeout)
	defer cancel()

	resp, err := callLocal(ctx, setup.registry, envelope.LocalMethodComposeBackup, envelope.ComposeBackupPayload{
		Name:           name,
		IncludeVolumes: includeVolumes,
	})
	if err != nil {
		return reportError(stderr, err)
	}

	var res envelope.ComposeBackupResult
	if derr := envelope.DecodePayload(resp, &res); derr != nil {
		fmt.Fprintf(stderr, "错误: 解析备份结果失败: %v\n", derr)
		return exitFail
	}
	fmt.Fprintf(stdout, "备份完成: %s\n", name)
	fmt.Fprintf(stdout, "  路径: %s\n", emptyDash(res.Path))
	fmt.Fprintf(stdout, "  大小: %d 字节（共 %d 个文件）\n", res.SizeBytes, len(res.Files))
	return exitOK
}

// cmdComposeBackups 列出指定编排在本机保留的历史备份记录。
func cmdComposeBackups(args []string, stdout, stderr io.Writer) int {
	setup, pa, code, ok := prepareLocalFn(args, stderr, nil)
	if !ok {
		return code
	}

	name := pa.First()
	if name == "" {
		fmt.Fprintln(stderr, "错误: 需要编排项目名，例如: arkade-agent compose backups myapp")
		return exitUsage
	}

	ctx, cancel := context.WithTimeout(context.Background(), localTimeout)
	defer cancel()

	resp, err := callLocal(ctx, setup.registry, envelope.LocalMethodComposeBackupList, envelope.ComposeBackupListPayload{Name: name})
	if err != nil {
		return reportError(stderr, err)
	}

	var res envelope.ComposeBackupListResult
	if derr := envelope.DecodePayload(resp, &res); derr != nil {
		fmt.Fprintf(stderr, "错误: 解析备份列表失败: %v\n", derr)
		return exitFail
	}
	if len(res.Backups) == 0 {
		fmt.Fprintf(stdout, "编排 %s 暂无本地备份。\n", name)
		return exitOK
	}

	tw := newTabWriter(stdout)
	fmt.Fprintln(tw, "BACKUP ID\tVOLUMES\tSIZE\tFILES\tCREATED AT")
	for _, b := range res.Backups {
		volFlag := "-"
		if len(b.Volumes) > 0 {
			volFlag = strings.Join(b.Volumes, ",")
		}
		created := "-"
		if b.CreatedAt > 0 {
			created = time.Unix(b.CreatedAt, 0).Format("2006-01-02 15:04:05")
		}
		fmt.Fprintf(tw, "%s\t%s\t%d\t%d\t%s\n",
			b.ID, volFlag, b.SizeBytes, len(b.Files), created)
	}
	_ = tw.Flush()
	return exitOK
}

// printComposeOpResult 统一输出编排写操作的执行结果。
func printComposeOpResult(stdout, stderr io.Writer, actionCN, name string, resp *envelope.Envelope) int {
	var res envelope.ComposeOpResult
	if derr := envelope.DecodePayload(resp, &res); derr != nil {
		fmt.Fprintf(stderr, "错误: 解析编排%s结果失败: %v\n", actionCN, derr)
		return exitFail
	}
	fmt.Fprintf(stdout, "%s编排 %s 完成，当前状态: %s\n", actionCN, name, emptyDash(res.Status))
	if out := strings.TrimSpace(res.Output); out != "" {
		fmt.Fprintln(stdout, out)
	}
	return exitOK
}
