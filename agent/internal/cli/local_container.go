package cli

import (
	"context"
	"flag"
	"fmt"
	"io"
	"time"

	"arkade/protocol/envelope"
)

// printContainerTable 复用容器列表的表格输出，供 `ps` 与 `compose ps` 共用，
// 保证两者列顺序与空状态文案完全一致。
func printContainerTable(stdout io.Writer, containers []envelope.ContainerSummary, emptyMsg string) {
	if len(containers) == 0 {
		fmt.Fprintln(stdout, emptyMsg)
		return
	}
	tw := newTabWriter(stdout)
	fmt.Fprintln(tw, "CONTAINER ID\tIMAGE\tSTATE\tSTATUS\tPORTS\tNAMES")
	for _, c := range containers {
		fmt.Fprintf(tw, "%s\t%s\t%s\t%s\t%s\t%s\n",
			c.ID, c.Image, c.State, c.Status, emptyDash(c.Ports), c.Name)
	}
	_ = tw.Flush()
}

// cmdRestart 实现 `arkade-agent restart <id|name>`：本地重启容器。
func cmdRestart(args []string, stdout, stderr io.Writer) int {
	setup, pa, code, ok := prepareLocalFn(args, stderr, nil)
	if !ok {
		return code
	}

	ref := pa.First()
	if ref == "" {
		fmt.Fprintln(stderr, "错误: 需要容器 ID 或名称，例如: arkade-agent restart web")
		return exitUsage
	}

	ctx, cancel := context.WithTimeout(context.Background(), localTimeout)
	defer cancel()

	payload := envelope.ContainerOpPayload{ContainerID: ref}
	resp, err := callLocal(ctx, setup.registry, envelope.LocalMethodContainerRestart, payload)
	if err != nil {
		return reportError(stderr, err)
	}

	var res envelope.ContainerOpResult
	if derr := envelope.DecodePayload(resp, &res); derr != nil {
		fmt.Fprintf(stderr, "错误: 解析重启结果失败: %v\n", derr)
		return exitFail
	}
	if res.State == "" {
		fmt.Fprintf(stdout, "重启: %s 指令已提交\n", ref)
		return exitOK
	}
	fmt.Fprintf(stdout, "重启: %s 当前状态 %s\n", displayRef(res.ContainerID, ref), res.State)
	return exitOK
}

// cmdRemove 实现 `arkade-agent rm <id|name> [--force] [--volumes]`：本地删除容器。
//
// 安全边界：默认不强制删除运行中容器、默认不删匿名卷，必须显式传入 --force / --volumes。
func cmdRemove(args []string, stdout, stderr io.Writer) int {
	force := false
	volumes := false
	setup, pa, code, ok := prepareLocalFn(args, stderr, func(fs *flag.FlagSet) {
		fs.BoolVar(&force, "force", false, "强制删除运行中的容器")
		fs.BoolVar(&force, "f", false, "同 --force")
		fs.BoolVar(&volumes, "volumes", false, "同时删除容器关联的匿名数据卷")
		fs.BoolVar(&volumes, "v", false, "同 --volumes")
	})
	if !ok {
		return code
	}

	ref := pa.First()
	if ref == "" {
		fmt.Fprintln(stderr, "错误: 需要容器 ID 或名称，例如: arkade-agent rm web [--force] [--volumes]")
		return exitUsage
	}

	ctx, cancel := context.WithTimeout(context.Background(), localTimeout)
	defer cancel()

	payload := envelope.ContainerOpPayload{
		ContainerID:   ref,
		Force:         force,
		RemoveVolumes: volumes,
	}
	resp, err := callLocal(ctx, setup.registry, envelope.LocalMethodContainerRemove, payload)
	if err != nil {
		return reportError(stderr, err)
	}

	var res envelope.ContainerOpResult
	if derr := envelope.DecodePayload(resp, &res); derr != nil {
		fmt.Fprintf(stderr, "错误: 解析删除结果失败: %v\n", derr)
		return exitFail
	}
	fmt.Fprintf(stdout, "删除: %s 已删除\n", displayRef(res.ContainerID, ref))
	return exitOK
}

// cmdExec 实现 `arkade-agent exec <id|name> [-u user] [-w workdir] [-t 30] -- <cmd...>`。
//
// 与在线模式的 container.exec 共用同一套非交互执行器：
//   - 命令向量原样执行，不经过本地 shell 解析；
//   - stdout 与 stderr 分路输出，便于脚本管道处理；
//   - 返回容器内命令的退出码（超时时返回 1 并向 stderr 给出提示）。
func cmdExec(args []string, stdout, stderr io.Writer) int {
	var user, workdir string
	timeoutSec := 30
	setup, pa, code, ok := prepareLocalFn(args, stderr, func(fs *flag.FlagSet) {
		fs.StringVar(&user, "u", "", "执行身份（用户名或 UID，默认使用镜像配置）")
		fs.StringVar(&workdir, "w", "", "容器内工作目录（默认使用镜像配置）")
		fs.IntVar(&timeoutSec, "t", 30, "命令执行超时秒数（默认 30）")
	})
	if !ok {
		return code
	}

	if len(pa.Positional) < 2 {
		fmt.Fprintln(stderr, "错误: 需要容器 ID/名称与待执行命令，例如: arkade-agent exec web -- ls -la /tmp")
		return exitUsage
	}
	if timeoutSec <= 0 {
		fmt.Fprintln(stderr, "错误: -t 必须是正整数（秒）")
		return exitUsage
	}

	ref := pa.Positional[0]
	command := pa.Positional[1:]

	// 上下文超时留出余量，确保 Agent 侧的业务超时能先返回结构化 TimedOut 结果。
	ctxTimeout := time.Duration(timeoutSec)*time.Second + 15*time.Second
	if ctxTimeout < localTimeout {
		ctxTimeout = localTimeout
	}
	ctx, cancel := context.WithTimeout(context.Background(), ctxTimeout)
	defer cancel()

	payload := envelope.ContainerExecPayload{
		ContainerID: ref,
		Command:     command,
		User:        user,
		WorkDir:     workdir,
		TimeoutSec:  timeoutSec,
	}
	resp, err := callLocal(ctx, setup.registry, envelope.LocalMethodContainerExec, payload)
	if err != nil {
		return reportError(stderr, err)
	}

	var res envelope.ContainerExecResult
	if derr := envelope.DecodePayload(resp, &res); derr != nil {
		fmt.Fprintf(stderr, "错误: 解析执行结果失败: %v\n", derr)
		return exitFail
	}
	if res.Stdout != "" {
		fmt.Fprint(stdout, res.Stdout)
	}
	if res.Stderr != "" {
		fmt.Fprint(stderr, res.Stderr)
	}
	if res.Truncated {
		fmt.Fprintln(stderr, "提示: 命令输出超过单次返回上限，已截断。")
	}
	if res.TimedOut {
		fmt.Fprintf(stderr, "错误: 命令执行超时（耗时 %dms），容器内进程可能仍在后台运行。\n", res.DurationMs)
		return exitFail
	}
	return res.ExitCode
}
