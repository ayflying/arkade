package compose

import (
	"context"
	"os"
	"path/filepath"
	"testing"
)

// TestManagerUnmanageRemovesWorkspaceWithoutRunningCompose 验证解除纳管只清理工作区目录，
// 绝不会调用底层 docker/compose 命令（即使 binary 指向不存在的路径也不会报错）。
func TestManagerUnmanageRemovesWorkspaceWithoutRunningCompose(t *testing.T) {
	dir := t.TempDir()
	mgr := NewManager(dir, "")
	// 故意指向不存在的二进制：如果 Unmanage 意外调用了 docker compose，测试会直接失败。
	mgr.SetBinary(filepath.Join(dir, "must-not-run-docker"))

	if _, err := mgr.ws.Write("demo", "services:\n  app:\n    image: alpine\n"); err != nil {
		t.Fatalf("写入测试编排失败: %v", err)
	}
	if _, _, err := mgr.ws.WriteEnv("demo", "FOO=bar\n"); err != nil {
		t.Fatalf("写入测试环境变量失败: %v", err)
	}
	projDir, err := mgr.ws.ProjectDir("demo")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(projDir); err != nil {
		t.Fatalf("工作区目录应存在: %v", err)
	}

	res, err := mgr.Unmanage(context.Background(), "demo")
	if err != nil {
		t.Fatalf("Unmanage 应成功: %v", err)
	}
	if res.ExitCode != 0 {
		t.Fatalf("Unmanage 退出码应为 0，实际 %d", res.ExitCode)
	}
	if _, err := os.Stat(projDir); !os.IsNotExist(err) {
		t.Fatalf("Unmanage 后工作区目录应被移除，实际 err=%v", err)
	}

	// 幂等：目录已不存在时再次 Unmanage 不应报错。
	if _, err := mgr.Unmanage(context.Background(), "demo"); err != nil {
		t.Fatalf("重复 Unmanage 应幂等成功: %v", err)
	}
}
