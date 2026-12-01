package compose

import (
	"encoding/base64"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// TestPrepareTempDockerConfigAndCleanup 验证临时 DOCKER_CONFIG 正确写入并在清理后无任何残留。
func TestPrepareTempDockerConfigAndCleanup(t *testing.T) {
	dir, cleanup, err := prepareTempDockerConfig([]RegistryAuth{
		{ServerAddress: "docker.io", Username: "hubuser", Password: "hubpass"},
		{ServerAddress: "harbor.internal:8443", Username: "robot", Password: "tok"},
	})
	if err != nil {
		t.Fatalf("创建临时配置目录失败: %v", err)
	}
	if dir == "" {
		t.Fatal("应返回非空临时目录")
	}

	raw, err := os.ReadFile(filepath.Join(dir, "config.json"))
	if err != nil {
		t.Fatalf("读取临时 config.json 失败: %v", err)
	}
	var parsed struct {
		Auths map[string]struct {
			Auth string `json:"auth"`
		} `json:"auths"`
	}
	if err := json.Unmarshal(raw, &parsed); err != nil {
		t.Fatalf("解析 config.json 失败: %v", err)
	}
	wantHub := base64.StdEncoding.EncodeToString([]byte("hubuser:hubpass"))
	if got := parsed.Auths["https://index.docker.io/v1/"].Auth; got != wantHub {
		t.Fatalf("Docker Hub auth 不符: got=%q want=%q", got, wantHub)
	}
	wantHarbor := base64.StdEncoding.EncodeToString([]byte("robot:tok"))
	if got := parsed.Auths["harbor.internal:8443"].Auth; got != wantHarbor {
		t.Fatalf("Harbor auth 不符: got=%q want=%q", got, wantHarbor)
	}

	// 验证环境变量覆盖不污染旧切片
	base := []string{"PATH=/usr/bin", "DOCKER_CONFIG=/root/.docker"}
	next := withDockerConfigEnv(base, dir)
	if base[1] != "DOCKER_CONFIG=/root/.docker" {
		t.Fatal("不应原地修改原环境切片")
	}
	joined := strings.Join(next, "\n")
	if strings.Contains(joined, "/root/.docker") || !strings.Contains(joined, "DOCKER_CONFIG="+dir) {
		t.Fatalf("DOCKER_CONFIG 未正确替换: %v", next)
	}

	// 清理后目录应完全消失
	cleanup()
	if _, err := os.Stat(dir); !os.IsNotExist(err) {
		t.Fatalf("cleanup 后临时目录仍存在: err=%v", err)
	}
}
