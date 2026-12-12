package compose

import (
	"os"
	"path/filepath"
	"testing"
)

func TestScanImportSafetyWithEnvAllowsBaotaAppPath(t *testing.T) {
	btCompose := `services:
  frps_RPyx:
    image: snowdreamtech/frps:${VERSION}
    deploy:
      resources:
        limits:
          cpus: ${CPUS}
          memory: ${MEMORY_LIMIT}
    network_mode: host
    restart: always
    volumes:
      - ${APP_PATH}/data/frps.toml:/etc/frp/frps.toml
      - ${APP_PATH}/data/ssl:/etc/frp/ssl
    labels:
      createdBy: "bt_apps"
`
	btEnv := `VERSION=0.61.1
CPUS=1
MEMORY_LIMIT=512M
APP_PATH=/www/dk_project/dk_app/frps/frps_RPyx
`
	// 1. 有 .env 且 APP_PATH 为绝对路径：必须放行
	if got := ScanImportSafetyWithEnv(btCompose, btEnv); len(got) != 0 {
		t.Fatalf("宝塔编排携带明确绝对路径 APP_PATH 时应放行，实际阻塞: %+v", got)
	}

	// 2. 缺少 .env 时仍必须阻塞
	if got := ScanImportSafetyWithEnv(btCompose, ""); len(got) != 2 {
		t.Fatalf("缺少 .env 时应阻塞 2 处挂载源插值，实际 %d: %+v", len(got), got)
	}

	// 3. APP_PATH 为相对路径时必须阻塞
	if got := ScanImportSafetyWithEnv(btCompose, "APP_PATH=./local\n"); len(got) != 2 {
		t.Fatalf("APP_PATH 展开为相对路径时必须阻塞，实际 %+v", got)
	}

	// 4. APP_PATH 含路径穿越 .. 时必须阻塞
	if got := ScanImportSafetyWithEnv(btCompose, "APP_PATH=/www/dk_project/../etc\n"); len(got) != 2 {
		t.Fatalf("APP_PATH 含 .. 时必须阻塞，实际 %+v", got)
	}

	// 5. 带引号、export 前缀与默认值语法均支持，且后定义覆盖前定义
	quotedEnv := "export APP_PATH=\"/tmp/old\"\nAPP_PATH='/www/dk_project/dk_app/frps/frps_RPyx'\n"
	if got := ScanImportSafetyWithEnv(btCompose, quotedEnv); len(got) != 0 {
		t.Fatalf("带引号与 export 的 .env 应正确解析并放行，实际阻塞: %+v", got)
	}

	// 6. 嵌套插值与反引号命令替换一律拒绝
	nestedCompose := "services:\n  app:\n    image: nginx\n    volumes:\n      - \"${A:-${B}}:/data\"\n      - \"`pwd`/x:/y\"\n"
	if got := ScanImportSafetyWithEnv(nestedCompose, "A=/abs\nB=/abs2\n"); len(got) != 2 {
		t.Fatalf("嵌套插值与反引号必须继续阻塞，实际 %+v", got)
	}
}

func TestResolveInPlaceEnvRelSupportsSameNamedDir(t *testing.T) {
	// 场景 1：宝塔编排文件 frps_rpyx.yml，.env 位于同名目录 frps_rpyx/.env
	dir1 := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir1, "frps_rpyx.yml"), []byte("services: {}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	sub1 := filepath.Join(dir1, "frps_rpyx")
	if err := os.MkdirAll(sub1, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(sub1, ".env"), []byte("APP_PATH=/www/frps\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if got := resolveInPlaceEnvRel(dir1, "frps_rpyx.yml", "frps_rpyx"); got != filepath.Join("frps_rpyx", ".env") {
		t.Fatalf("应优先命中编排文件同名目录 .env，实际 %q", got)
	}

	// 场景 2：编排文件位于子目录 frps_RPyx/docker-compose.yml，.env 位于同目录 frps_RPyx/.env
	dir2 := t.TempDir()
	sub2 := filepath.Join(dir2, "frps_RPyx")
	if err := os.MkdirAll(sub2, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(sub2, "docker-compose.yml"), []byte("services: {}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(sub2, ".env"), []byte("APP_PATH=/www/frps\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if got := resolveInPlaceEnvRel(dir2, filepath.Join("frps_RPyx", "docker-compose.yml"), "frps_rpyx"); got != filepath.Join("frps_RPyx", ".env") {
		t.Fatalf("应命中编排文件同目录 .env，实际 %q", got)
	}
}
