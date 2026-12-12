package runtime

import (
	"os"
	"path/filepath"
	"reflect"
	"testing"
)

func TestDefaultEnvCandidates(t *testing.T) {
	// 1. 自定义编排名（如宝塔 frps_rpyx.yml）：同名子目录 .env 优先于工作目录根 .env
	got := defaultEnvCandidates("frps_rpyx.yml", "frps_rpyx")
	want := []string{"frps_rpyx/.env", ".env"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("自定义编排文件候选顺序不符: got=%v want=%v", got, want)
	}

	// 2. 子目录里的标准编排文件（frps_RPyx/docker-compose.yml）：同目录 .env 优先，再尝试同名子目录与根 .env
	got2 := defaultEnvCandidates("frps_RPyx/docker-compose.yml", "frps_rpyx")
	if len(got2) < 2 || got2[0] != "frps_RPyx/.env" || got2[len(got2)-1] != ".env" {
		t.Fatalf("子目录编排文件候选顺序异常: got=%v", got2)
	}

	// 3. 根目录标准编排文件（docker-compose.yml）：优先同目录 .env，兼容项目同名子目录 .env
	got3 := defaultEnvCandidates("docker-compose.yml", "frps_rpyx")
	want3 := []string{".env", "frps_rpyx/.env"}
	if !reflect.DeepEqual(got3, want3) {
		t.Fatalf("标准编排文件候选顺序不符: got=%v want=%v", got3, want3)
	}
}

func TestTryReadComposeSourceInPlaceFindsSameNamedDirEnv(t *testing.T) {
	dir := t.TempDir()
	cfg := "services:\n  frps:\n    image: snowdreamtech/frps:${VERSION}\n"
	env := "VERSION=0.61.1\nAPP_PATH=/www/dk_project/dk_app/frps/frps_RPyx\n"

	if err := os.WriteFile(filepath.Join(dir, "frps_rpyx.yml"), []byte(cfg), 0o644); err != nil {
		t.Fatal(err)
	}
	sub := filepath.Join(dir, "frps_rpyx")
	if err := os.MkdirAll(sub, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(sub, ".env"), []byte(env), 0o600); err != nil {
		t.Fatal(err)
	}

	cands := defaultEnvCandidates("frps_rpyx.yml", "frps_rpyx")
	data, ok, err := tryReadComposeSourceInPlace(dir, "frps_rpyx.yml", cands, false)
	if err != nil || !ok {
		t.Fatalf("原地读取应成功: ok=%v err=%v", ok, err)
	}
	if data.Content != cfg || data.EnvContent != env || !data.InPlaceAccessible {
		t.Fatalf("读取结果不匹配: %+v", data)
	}
}
