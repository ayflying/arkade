package compose

import (
	"context"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

// TestRebuildDoesNotPullImages 验证编排「重建」只执行 force-recreate，绝不先执行 docker compose pull。
//
// 跨平台运行（Windows 与 Linux 均有效），避免仅靠 Linux shell 脚本测试而在本机跳过回归校验。
func TestRebuildDoesNotPullImages(t *testing.T) {
	dir := t.TempDir()
	mgr := NewManager(filepath.Join(dir, "stacks"), "")
	if _, _, err := mgr.ws.CommitProject("demo", "services:\n  web:\n    image: nginx:latest\n", ""); err != nil {
		t.Fatal(err)
	}

	logFile := filepath.Join(dir, "docker-argv.log")
	mgr.runner.Binary = writeArgvLoggerDocker(t, dir, logFile)

	res, err := mgr.Rebuild(context.Background(), "demo")
	if err != nil {
		t.Fatalf("Rebuild 失败: %v", err)
	}
	if res.ExitCode != 0 {
		t.Fatalf("期望退出码 0，实际 %d，输出：%s", res.ExitCode, res.Output)
	}

	raw, err := os.ReadFile(logFile)
	if err != nil {
		t.Fatalf("读取假 docker 调用记录失败: %v", err)
	}
	lines := nonEmptyLines(string(raw))
	if len(lines) != 1 {
		t.Fatalf("重建应只执行 1 条 compose 命令（不能先 pull），实际执行 %d 条：%q", len(lines), lines)
	}

	cmd := lines[0]
	for _, want := range []string{"compose", "--project-name", "demo", "up", "-d", "--force-recreate", "--remove-orphans", "--pull", "missing"} {
		if !strings.Contains(cmd, want) {
			t.Fatalf("重建命令缺少 %q，实际：%q", want, cmd)
		}
	}
	if strings.Contains(cmd, " compose pull") || strings.HasSuffix(cmd, " pull") {
		t.Fatalf("重建不得执行 compose pull，实际：%q", cmd)
	}
}

func writeArgvLoggerDocker(t *testing.T, dir, logFile string) string {
	t.Helper()
	if runtime.GOOS == "windows" {
		p := filepath.Join(dir, "docker.cmd")
		body := "@echo off\r\necho %*>>\"" + logFile + "\"\r\necho ok\r\n"
		if err := os.WriteFile(p, []byte(body), 0o755); err != nil {
			t.Fatal(err)
		}
		return p
	}
	p := filepath.Join(dir, "docker")
	body := "#!/bin/sh\nprintf '%s\\n' \"$*\" >> \"" + logFile + "\"\necho ok\n"
	if err := os.WriteFile(p, []byte(body), 0o755); err != nil {
		t.Fatal(err)
	}
	return p
}

func nonEmptyLines(s string) []string {
	var out []string
	for _, line := range strings.Split(strings.ReplaceAll(s, "\r\n", "\n"), "\n") {
		if trimmed := strings.TrimSpace(line); trimmed != "" {
			out = append(out, trimmed)
		}
	}
	return out
}
