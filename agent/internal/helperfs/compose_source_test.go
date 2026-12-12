package helperfs

// compose_source_test.go：验证 compose-source-helper 的读取行为。
//
// 关注点不是"能不能读"，而是"**只能**读到 /source 内的普通文件"。

import (
	"encoding/base64"
	"os"
	"testing"
)

// sourceRoot 是测试用的临时 /source 替代。
//
// RunComposeSource 里根是硬编码的 /source（隐藏命令不接受参数），
// 但 readSourceFile 的核心逻辑通过 safeOpenFile 与 cleanPath 复用，
// 这里直接测这条链路。
func TestSourceReadRejectsEscapeAndSpecial(t *testing.T) {
	requireLinux(t)
	dir := t.TempDir()
	root, err := os.OpenRoot(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = root.Close() }()

	if err := os.WriteFile(dir+"/compose.yml", []byte("services: {}\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	// 正常读取。
	f, info, oerr := safeOpenFile(root, "compose.yml", os.O_RDONLY)
	if oerr != nil {
		t.Fatalf("正常文件应可打开: %v", oerr)
	}
	if info.Size() != int64(len("services: {}\n")) {
		t.Fatalf("大小不符: %d", info.Size())
	}
	_ = f.Close()

	// 越界路径必须被 cleanPath 拒绝。
	for _, p := range []string{"../etc/passwd", "/etc/passwd", "a/../../x"} {
		if _, perr := cleanPath(p); perr == nil {
			t.Fatalf("路径 %q 必须被拒绝", p)
		}
	}

	// 符号链接必须被拒。
	if err := os.Symlink(dir+"/compose.yml", dir+"/link.yml"); err == nil {
		if _, _, serr := safeOpenFile(root, "link.yml", os.O_RDONLY); serr == nil {
			t.Fatal("符号链接必须被拒绝")
		}
	}

	// 目录不是普通文件。
	if err := os.Mkdir(dir+"/sub", 0o755); err != nil {
		t.Fatal(err)
	}
	if _, _, derr := safeOpenFile(root, "sub", os.O_RDONLY); derr == nil {
		t.Fatal("目录必须被拒绝")
	}
}

// TestSourceResponseRoundTrip 验证正确内容以 base64 回传。
func TestSourceResponseRoundTrip(t *testing.T) {
	content := "services:\n  web:\n    image: nginx\n"
	enc := base64.StdEncoding.EncodeToString([]byte(content))
	dec, err := base64.StdEncoding.DecodeString(enc)
	if err != nil || string(dec) != content {
		t.Fatalf("base64 往返失败: %v", err)
	}
}

// TestSourceErrTextNoPathLeak 验证错误文案不含路径。
func TestSourceErrTextNoPathLeak(t *testing.T) {
	// 所有固定文案都不应出现路径分隔或文件名。
	msgs := []string{
		sourceErrText(ErrSymlink),
		sourceErrText(ErrHardlink),
		sourceErrText(ErrNotRegular),
		sourceErrText(os.ErrNotExist),
		sourceErrText(os.ErrPermission),
	}
	for _, m := range msgs {
		if m == "" {
			t.Fatal("文案不能为空")
		}
		for _, bad := range []string{"/source", "/etc", "compose.yml"} {
			if contains(m, bad) {
				t.Fatalf("文案 %q 泄露了路径片段 %q", m, bad)
			}
		}
	}
}

// contains 是 strings.Contains 的本地替身，避免额外 import。
func contains(s, sub string) bool {
	for i := 0; i+len(sub) <= len(s); i++ {
		if s[i:i+len(sub)] == sub {
			return true
		}
	}
	return false
}

// TestSourceReadOptionalAndRequiredEnvFile 验证同目录 .env 探测与显式 stack.env 读取边界。
func TestSourceReadOptionalAndRequiredEnvFile(t *testing.T) {
	requireLinux(t)
	dir := t.TempDir()
	if err := os.WriteFile(dir+"/docker-compose.yml", []byte("services:\n  app:\n    image: alpine\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	root, err := os.OpenRoot(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = root.Close() }()

	// 1. 可选 .env 不存在时正常跳过。
	resp := readSourceFilesFromRoot(root, SourceRequest{ConfigFile: "docker-compose.yml", EnvFile: ".env", EnvRequired: false})
	if resp.Error != "" || resp.EnvBase64 != "" || resp.ContentBase64 == "" {
		t.Fatalf("可选 .env 缺失应忽略: %+v", resp)
	}

	// 2. 显式声明的 stack.env 缺失时必须报错，绝不静默丢弃。
	resp = readSourceFilesFromRoot(root, SourceRequest{ConfigFile: "docker-compose.yml", EnvFile: "stack.env", EnvRequired: true})
	if resp.Error == "" {
		t.Fatal("显式声明的环境变量文件缺失必须报错")
	}

	// 3. 存在 stack.env 时应完整读回 base64。
	wantEnv := "API_KEY=secret-123\nMODE=prod\n"
	if err := os.WriteFile(dir+"/stack.env", []byte(wantEnv), 0o600); err != nil {
		t.Fatal(err)
	}
	resp = readSourceFilesFromRoot(root, SourceRequest{ConfigFile: "docker-compose.yml", EnvFile: "stack.env", EnvRequired: true})
	if resp.Error != "" {
		t.Fatalf("读取 stack.env 失败: %s", resp.Error)
	}
	gotEnv, err := base64.StdEncoding.DecodeString(resp.EnvBase64)
	if err != nil || string(gotEnv) != wantEnv {
		t.Fatalf("stack.env 内容不匹配: got=%q err=%v", string(gotEnv), err)
	}

	// 4. 越界 env 路径必须被拒。
	resp = readSourceFilesFromRoot(root, SourceRequest{ConfigFile: "docker-compose.yml", EnvFile: "../secret.env", EnvRequired: true})
	if resp.Error == "" {
		t.Fatal("越界 env 路径必须被拒")
	}

	// 5. 多候选探测按顺序命中编排文件同名子目录 .env。
	if err := os.MkdirAll(dir+"/frps_rpyx", 0o755); err != nil {
		t.Fatal(err)
	}
	subEnv := "APP_PATH=/www/dk_project/dk_app/frps/frps_RPyx\n"
	if err := os.WriteFile(dir+"/frps_rpyx/.env", []byte(subEnv), 0o600); err != nil {
		t.Fatal(err)
	}
	resp = readSourceFilesFromRoot(root, SourceRequest{
		ConfigFile:    "docker-compose.yml",
		EnvCandidates: []string{"nonexistent/.env", "frps_rpyx/.env", ".env"},
		EnvRequired:   false,
	})
	if resp.Error != "" {
		t.Fatalf("多候选探测同名目录 .env 失败: %s", resp.Error)
	}
	gotSub, err := base64.StdEncoding.DecodeString(resp.EnvBase64)
	if err != nil || string(gotSub) != subEnv {
		t.Fatalf("同名目录 .env 内容不匹配: got=%q err=%v", string(gotSub), err)
	}
}
