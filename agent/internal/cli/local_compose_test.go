package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"flag"
	"io"
	"strings"
	"testing"

	"arkade/agent/internal/handler"
	"arkade/protocol/envelope"
)

// withFakeLocalRegistry 替换 prepareLocalFn，使单测不依赖真实容器套接字，
// 同时完整覆盖参数解析、协议信封编码、注册表派发与输出格式化。
func withFakeLocalRegistry(t *testing.T, reg *handler.Registry) {
	t.Helper()
	orig := prepareLocalFn
	prepareLocalFn = func(args []string, stderr io.Writer, extraFlag func(*flag.FlagSet)) (*localSetup, *parsedArgs, int, bool) {
		fs := flag.NewFlagSet("local-test", flag.ContinueOnError)
		fs.SetOutput(stderr)
		_ = fs.String("c", "", "配置文件路径")
		if extraFlag != nil {
			extraFlag(fs)
		}
		pa, err := parseArgs(fs, args)
		if err != nil {
			return nil, nil, exitUsage, false
		}
		return &localSetup{registry: reg}, pa, exitOK, true
	}
	t.Cleanup(func() {
		prepareLocalFn = orig
	})
}

func TestParseArgsDoubleDashPreservesCommandFlags(t *testing.T) {
	fs := flag.NewFlagSet("exec", flag.ContinueOnError)
	user := fs.String("u", "", "user")
	pa, err := parseArgs(fs, []string{"-u", "root", "web", "--", "ls", "-la", "-u", "/tmp"})
	if err != nil {
		t.Fatalf("parseArgs 失败: %v", err)
	}
	if *user != "root" {
		t.Fatalf("user = %q，期望 root", *user)
	}
	wantPos := []string{"web", "ls", "-la", "-u", "/tmp"}
	if strings.Join(pa.Positional, "|") != strings.Join(wantPos, "|") {
		t.Fatalf("Positional = %v，期望 %v", pa.Positional, wantPos)
	}
}

func TestLocalContainerRestartRemoveAndExec(t *testing.T) {
	reg := handler.NewRegistry()

	var gotRestart envelope.ContainerOpPayload
	reg.Register(envelope.LocalMethodContainerRestart, func(_ context.Context, payload []byte) (any, error) {
		_ = json.Unmarshal(payload, &gotRestart)
		return envelope.ContainerOpResult{ContainerID: "abc123", State: "running"}, nil
	})

	var gotRemove envelope.ContainerOpPayload
	reg.Register(envelope.LocalMethodContainerRemove, func(_ context.Context, payload []byte) (any, error) {
		_ = json.Unmarshal(payload, &gotRemove)
		return envelope.ContainerOpResult{ContainerID: "abc123", State: "removed"}, nil
	})

	var gotExec envelope.ContainerExecPayload
	reg.Register(envelope.LocalMethodContainerExec, func(_ context.Context, payload []byte) (any, error) {
		_ = json.Unmarshal(payload, &gotExec)
		return envelope.ContainerExecResult{
			ExitCode:  7,
			Stdout:    "hello out\n",
			Stderr:    "warn err\n",
			Truncated: true,
		}, nil
	})

	withFakeLocalRegistry(t, reg)

	// 1. restart
	var out, errOut bytes.Buffer
	if code := Main([]string{"restart", "web"}, &out, &errOut); code != exitOK {
		t.Fatalf("restart 退出码 = %d，stderr=%q", code, errOut.String())
	}
	if gotRestart.ContainerID != "web" || !strings.Contains(out.String(), "abc123") {
		t.Fatalf("restart 载荷或输出异常: payload=%+v out=%q", gotRestart, out.String())
	}

	// 2. rm --force --volumes
	out.Reset()
	errOut.Reset()
	if code := Main([]string{"rm", "web", "--force", "--volumes"}, &out, &errOut); code != exitOK {
		t.Fatalf("rm 退出码 = %d，stderr=%q", code, errOut.String())
	}
	if gotRemove.ContainerID != "web" || !gotRemove.Force || !gotRemove.RemoveVolumes {
		t.Fatalf("rm 载荷异常: %+v", gotRemove)
	}

	// 3. exec 透传退出码、stdout/stderr 分流与截断提示
	out.Reset()
	errOut.Reset()
	code := Main([]string{"exec", "-u", "1000", "-w", "/app", "-t", "15", "web", "--", "sh", "-c", "ls -la"}, &out, &errOut)
	if code != 7 {
		t.Fatalf("exec 应透传容器退出码 7，实际 = %d", code)
	}
	if gotExec.ContainerID != "web" || gotExec.User != "1000" || gotExec.WorkDir != "/app" || gotExec.TimeoutSec != 15 {
		t.Fatalf("exec 选项未正确映射: %+v", gotExec)
	}
	if strings.Join(gotExec.Command, " ") != "sh -c ls -la" {
		t.Fatalf("exec 命令向量异常: %v", gotExec.Command)
	}
	if out.String() != "hello out\n" {
		t.Fatalf("stdout = %q", out.String())
	}
	if !strings.Contains(errOut.String(), "warn err") || !strings.Contains(errOut.String(), "截断") {
		t.Fatalf("stderr 应包含命令错误输出与截断提示: %q", errOut.String())
	}

	// 4. exec 缺少命令时返回用法错误
	out.Reset()
	errOut.Reset()
	if code := Main([]string{"exec", "web"}, &out, &errOut); code != exitUsage {
		t.Fatalf("exec 缺命令应返回 exitUsage，实际 = %d", code)
	}
}

func TestLocalComposeSubcommands(t *testing.T) {
	reg := handler.NewRegistry()

	reg.Register(envelope.LocalMethodComposeList, func(_ context.Context, _ []byte) (any, error) {
		return envelope.ComposeListResult{
			Projects: []envelope.ComposeProjectSummary{
				{Name: "app-a", Status: "running", Running: 2, Total: 2, ConfigHash: "11223344", Managed: true},
			},
			External: []envelope.ComposeProjectSummary{
				{Name: "ext-b", Status: "running", Running: 1, Total: 1, Managed: false},
			},
		}, nil
	})

	reg.Register(envelope.LocalMethodComposePS, func(_ context.Context, payload []byte) (any, error) {
		var p envelope.ComposeOpPayload
		_ = json.Unmarshal(payload, &p)
		return envelope.ContainerListResult{
			Containers: []envelope.ContainerSummary{
				{ID: "c1", Image: "nginx:alpine", State: "running", Status: "Up 1m", Name: p.Name + "-web-1"},
			},
		}, nil
	})

	reg.Register(envelope.LocalMethodComposeConfigRead, func(_ context.Context, payload []byte) (any, error) {
		var p envelope.ComposeConfigReadPayload
		_ = json.Unmarshal(payload, &p)
		return envelope.ComposeConfigReadResult{
			Name:       p.Name,
			Content:    "services:\n  web:\n    image: alpine:3.20\n",
			EnvContent: "FOO=bar\n",
			ConfigHash: "deadbeef",
		}, nil
	})

	var gotUp envelope.ComposeSpecPayload
	reg.Register(envelope.LocalMethodComposeUp, func(_ context.Context, payload []byte) (any, error) {
		_ = json.Unmarshal(payload, &gotUp)
		return envelope.ComposeOpResult{Name: gotUp.Name, Status: "running"}, nil
	})

	var gotDown envelope.ComposeOpPayload
	reg.Register(envelope.LocalMethodComposeDown, func(_ context.Context, payload []byte) (any, error) {
		_ = json.Unmarshal(payload, &gotDown)
		return envelope.ComposeOpResult{Name: gotDown.Name, Status: "stopped"}, nil
	})

	var gotStop envelope.ComposeOpPayload
	reg.Register(envelope.LocalMethodComposeStop, func(_ context.Context, payload []byte) (any, error) {
		_ = json.Unmarshal(payload, &gotStop)
		return envelope.ComposeOpResult{Name: gotStop.Name, Status: "partial"}, nil
	})

	var gotRestart envelope.ComposeOpPayload
	reg.Register(envelope.LocalMethodComposeRestart, func(_ context.Context, payload []byte) (any, error) {
		_ = json.Unmarshal(payload, &gotRestart)
		return envelope.ComposeOpResult{Name: gotRestart.Name, Status: "running"}, nil
	})

	var gotLogs envelope.ComposeLogsPayload
	reg.Register(envelope.LocalMethodComposeLogs, func(_ context.Context, payload []byte) (any, error) {
		_ = json.Unmarshal(payload, &gotLogs)
		return envelope.ComposeLogsResult{Lines: []string{"line-1", "line-2"}, Truncated: true}, nil
	})

	var gotBackup envelope.ComposeBackupPayload
	reg.Register(envelope.LocalMethodComposeBackup, func(_ context.Context, payload []byte) (any, error) {
		_ = json.Unmarshal(payload, &gotBackup)
		return envelope.ComposeBackupResult{
			Name:      gotBackup.Name,
			Path:      "/opt/arkade/agent/backups/app-a/20261202-100000",
			SizeBytes: 2048,
			Files:     []string{"compose.yml", "volumes/data.tar.gz"},
		}, nil
	})

	reg.Register(envelope.LocalMethodComposeBackupList, func(_ context.Context, _ []byte) (any, error) {
		return envelope.ComposeBackupListResult{
			Name: "app-a",
			Backups: []envelope.ComposeBackupRecord{
				{ID: "20261202-100000", Volumes: []string{"data"}, SizeBytes: 2048, Files: []string{"compose.yml"}, CreatedAt: 1700000000},
			},
		}, nil
	})

	withFakeLocalRegistry(t, reg)

	// compose ls
	var out, errOut bytes.Buffer
	if code := Main([]string{"compose", "ls"}, &out, &errOut); code != exitOK {
		t.Fatalf("compose ls 失败: code=%d stderr=%q", code, errOut.String())
	}
	if !strings.Contains(out.String(), "app-a") || !strings.Contains(out.String(), "managed") ||
		!strings.Contains(out.String(), "ext-b") || !strings.Contains(out.String(), "external") {
		t.Fatalf("compose ls 输出缺少已纳管或外部项目: %q", out.String())
	}

	// compose ps
	out.Reset()
	errOut.Reset()
	if code := Main([]string{"compose", "ps", "app-a"}, &out, &errOut); code != exitOK {
		t.Fatalf("compose ps 失败: code=%d stderr=%q", code, errOut.String())
	}
	if !strings.Contains(out.String(), "app-a-web-1") {
		t.Fatalf("compose ps 输出异常: %q", out.String())
	}

	// compose up（先读本地工作区配置，再提交 compose.up）
	out.Reset()
	errOut.Reset()
	if code := Main([]string{"compose", "up", "app-a"}, &out, &errOut); code != exitOK {
		t.Fatalf("compose up 失败: code=%d stderr=%q", code, errOut.String())
	}
	if gotUp.Name != "app-a" || gotUp.ContentHash != "deadbeef" || gotUp.EnvContent != "FOO=bar\n" {
		t.Fatalf("compose up 未透传本地工作区配置: %+v", gotUp)
	}

	// compose down --volumes
	out.Reset()
	errOut.Reset()
	if code := Main([]string{"compose", "down", "app-a", "--volumes"}, &out, &errOut); code != exitOK {
		t.Fatalf("compose down 失败: code=%d stderr=%q", code, errOut.String())
	}
	if !gotDown.RemoveVolumes || gotDown.Name != "app-a" {
		t.Fatalf("compose down 参数异常: %+v", gotDown)
	}

	// compose stop / restart 指定服务
	out.Reset()
	errOut.Reset()
	if code := Main([]string{"compose", "stop", "app-a", "web", "worker"}, &out, &errOut); code != exitOK {
		t.Fatalf("compose stop 失败: code=%d", code)
	}
	if strings.Join(gotStop.Services, ",") != "web,worker" {
		t.Fatalf("compose stop services 异常: %v", gotStop.Services)
	}

	out.Reset()
	errOut.Reset()
	if code := Main([]string{"compose", "restart", "app-a", "web"}, &out, &errOut); code != exitOK {
		t.Fatalf("compose restart 失败: code=%d", code)
	}
	if strings.Join(gotRestart.Services, ",") != "web" {
		t.Fatalf("compose restart services 异常: %v", gotRestart.Services)
	}

	// compose logs
	out.Reset()
	errOut.Reset()
	if code := Main([]string{"compose", "logs", "app-a", "-n", "50", "-s", "web"}, &out, &errOut); code != exitOK {
		t.Fatalf("compose logs 失败: code=%d", code)
	}
	if gotLogs.TailLines != 50 || gotLogs.Service != "web" || !strings.Contains(out.String(), "line-2") || !strings.Contains(errOut.String(), "截断") {
		t.Fatalf("compose logs 异常: payload=%+v out=%q err=%q", gotLogs, out.String(), errOut.String())
	}

	// compose backup --volumes
	out.Reset()
	errOut.Reset()
	if code := Main([]string{"compose", "backup", "app-a", "--volumes"}, &out, &errOut); code != exitOK {
		t.Fatalf("compose backup 失败: code=%d", code)
	}
	if !gotBackup.IncludeVolumes || !strings.Contains(out.String(), "2048") {
		t.Fatalf("compose backup 异常: payload=%+v out=%q", gotBackup, out.String())
	}

	// compose backups
	out.Reset()
	errOut.Reset()
	if code := Main([]string{"compose", "backups", "app-a"}, &out, &errOut); code != exitOK {
		t.Fatalf("compose backups 失败: code=%d", code)
	}
	if !strings.Contains(out.String(), "20261202-100000") || !strings.Contains(out.String(), "data") {
		t.Fatalf("compose backups 输出异常: %q", out.String())
	}

	// compose 无子命令 / 未知子命令
	out.Reset()
	errOut.Reset()
	if code := Main([]string{"compose"}, &out, &errOut); code != exitUsage {
		t.Fatalf("compose 无子命令应返回 exitUsage，实际 = %d", code)
	}
	if code := Main([]string{"compose", "nope"}, &out, &errOut); code != exitUsage {
		t.Fatalf("compose 未知子命令应返回 exitUsage，实际 = %d", code)
	}
}
