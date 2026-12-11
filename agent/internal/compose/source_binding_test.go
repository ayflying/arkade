package compose

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

type fakeLabelSource struct {
	items []ContainerLabels
}

func (f *fakeLabelSource) ListContainerLabels(_ context.Context) ([]ContainerLabels, error) {
	return f.items, nil
}

// TestInPlaceExternalAdoptLifecycle 验证当外部编排（如宝塔 docker-compose.yaml + .env）
// 在 Agent 进程内同路径可读写时：
//  1. Preview/Adopt 放行相对路径挂载与外部 env_file；
//  2. Adopt 只写 .arkade-source.json 绑定元数据，不复制到 stacks/<name>/compose.yml；
//  3. List/Status/Read/CommitProject/runnerFor 均原地作用在原目录与原文件名上；
//  4. Unmanage/Remove 只删除绑定元数据，绝不删除宿主机外部原目录与数据文件。
func TestInPlaceExternalAdoptLifecycle(t *testing.T) {
	agentData := t.TempDir()
	extDir := t.TempDir()

	composeYAML := "services:\n  app:\n    image: nginx:1.25\n    env_file:\n      - ./custom.env\n    volumes:\n      - ./data:/data\n"
	envText := "PORT=8080\n"
	extCfg := filepath.Join(extDir, "docker-compose.yaml")
	extEnv := filepath.Join(extDir, ".env")
	if err := os.WriteFile(extCfg, []byte(composeYAML), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(extEnv, []byte(envText), 0o600); err != nil {
		t.Fatal(err)
	}
	// 额外数据目录：模拟用户的 ./data 持久化目录，绝不能在 Unmanage/Remove 时被误删。
	dataMarker := filepath.Join(extDir, "data", "keep.txt")
	if err := os.MkdirAll(filepath.Dir(dataMarker), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(dataMarker, []byte("precious"), 0o644); err != nil {
		t.Fatal(err)
	}

	mgr := NewManager(agentData, "")
	mgr.applier = func(_ context.Context, _, _, _ string) PrecheckResult {
		return PrecheckResult{OK: true}
	}
	mgr.SetLabelSource(&fakeLabelSource{
		items: []ContainerLabels{
			{
				State: "running",
				Labels: map[string]string{
					labelComposeProject:     "bt-demo",
					labelComposeService:     "app",
					labelComposeWorkingDir:  extDir,
					labelComposeConfigFiles: extCfg,
				},
			},
		},
	})

	ctx := context.Background()
	prev, err := mgr.Preview(ctx, PreviewInput{
		Name:       "bt-demo",
		Content:    composeYAML,
		EnvContent: envText,
	})
	if err != nil {
		t.Fatalf("Preview 失败: %v", err)
	}
	if !prev.CanImport || len(prev.Blockers) != 0 {
		t.Fatalf("同路径原地接管应放行相对挂载与 env_file，实际 blockers=%v", prev.Blockers)
	}

	adopted, err := mgr.Adopt(ctx, AdoptInput{
		Name:       "bt-demo",
		Content:    composeYAML,
		EnvContent: envText,
		ExpectHash: HashProject(composeYAML, envText),
		Confirmed:  true,
	})
	if err != nil {
		t.Fatalf("Adopt 失败: %v", err)
	}
	if !adopted.Adopted || !adopted.EnvWritten {
		t.Fatalf("Adopt 返回异常: %+v", adopted)
	}

	// 不应把 compose.yml 复制到 Arkade 内部 stacks 目录，只应有绑定元数据。
	if _, err := os.Stat(filepath.Join(agentData, "stacks", "bt-demo", composeFileName)); !os.IsNotExist(err) {
		t.Fatalf("原地接管不应在 Arkade 工作区复制 compose.yml，实际 err=%v", err)
	}
	if !mgr.ws.IsBound("bt-demo") {
		t.Fatal("项目应处于原地绑定状态")
	}

	// 验证路径解析、Runner 参数与原地写回。
	gotCfg, err := mgr.ws.ComposePath("bt-demo")
	if err != nil || gotCfg != extCfg {
		t.Fatalf("ComposePath 应指向原文件 %s，实际 %s (err=%v)", extCfg, gotCfg, err)
	}
	r := mgr.runnerFor("bt-demo")
	if r.ConfigFile != extCfg || r.EnvFile != extEnv {
		t.Fatalf("runnerFor 应带上原文件路径: cfg=%q env=%q", r.ConfigFile, r.EnvFile)
	}
	argv := composeArgsWithFile("bt-demo", r.ConfigFile, r.EnvFile, "up", "-d")
	joined := strings.Join(argv, " ")
	if !strings.Contains(joined, "-f "+extCfg) {
		t.Fatalf("compose 命令应显式传入 -f 原编排文件，实际: %s", joined)
	}

	// 通过 Arkade 更新编排时应直接写回原 docker-compose.yaml。
	updatedYAML := strings.ReplaceAll(composeYAML, "nginx:1.25", "nginx:1.27")
	if _, _, err := mgr.ws.CommitProject("bt-demo", updatedYAML, envText); err != nil {
		t.Fatalf("CommitProject 原地写回失败: %v", err)
	}
	rawDisk, err := os.ReadFile(extCfg)
	if err != nil || string(rawDisk) != updatedYAML {
		t.Fatalf("原文件未被原地更新: got=%q err=%v", string(rawDisk), err)
	}

	// 解除纳管只移除绑定元数据，原目录、原配置与 ./data 必须完好无损。
	if _, err := mgr.Unmanage(ctx, "bt-demo"); err != nil {
		t.Fatalf("Unmanage 失败: %v", err)
	}
	if mgr.ws.IsBound("bt-demo") {
		t.Fatal("Unmanage 后不应仍处于绑定状态")
	}
	if _, err := os.Stat(extCfg); err != nil {
		t.Fatalf("Unmanage 不得删除外部原编排文件: %v", err)
	}
	if _, err := os.Stat(dataMarker); err != nil {
		t.Fatalf("Unmanage 不得删除外部 ./data 数据文件: %v", err)
	}
}
