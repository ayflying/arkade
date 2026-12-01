package compose

import (
	"context"
	"testing"
)

func TestReadProjectConfigMissingAndPresent(t *testing.T) {
	mgr := NewManager(t.TempDir(), "")

	missing, err := mgr.ReadProjectConfig(context.Background(), "demo")
	if err != nil {
		t.Fatal(err)
	}
	if missing.Exists {
		t.Fatal("未落盘的项目 Exists 应为 false")
	}

	const yamlBody = "services:\n  web:\n    image: nginx:1.27\n"
	const envBody = "PORT=8080\n"
	if _, _, err := mgr.ws.CommitProject("demo", yamlBody, envBody); err != nil {
		t.Fatal(err)
	}

	got, err := mgr.ReadProjectConfig(context.Background(), "demo")
	if err != nil {
		t.Fatal(err)
	}
	if !got.Exists || !got.HasEnv {
		t.Fatalf("应返回 Exists=true 与 HasEnv=true，实际 %+v", got)
	}
	if got.Content != yamlBody || got.EnvContent != envBody {
		t.Fatalf("内容不匹配: %+v", got)
	}
	if got.ConfigHash != HashProject(yamlBody, envBody) {
		t.Fatalf("哈希不匹配: got=%s want=%s", got.ConfigHash, HashProject(yamlBody, envBody))
	}
}
