package compose

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"context"
	"encoding/base64"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

type fakeBackupEngine struct {
	streamCalls [][]string
	streamData  [][]byte
}

func (f *fakeBackupEngine) Output(_ context.Context, args ...string) ([]byte, error) {
	if len(args) > 0 && args[0] == "inspect" {
		return nil, errors.New("No such object")
	}
	return nil, nil
}

func (f *fakeBackupEngine) Stream(_ context.Context, in io.Reader, _ io.Writer, args ...string) error {
	f.streamCalls = append(f.streamCalls, append([]string(nil), args...))
	if in != nil {
		b, err := io.ReadAll(in)
		if err != nil {
			return err
		}
		f.streamData = append(f.streamData, b)
	}
	return nil
}

func TestBackupListIncludesNewAndLegacySortedNewestFirst(t *testing.T) {
	mgr := NewManager(t.TempDir(), "")
	if _, _, err := mgr.ws.CommitProject("demo", "services:\n  web:\n    image: nginx:1.27\n", "PORT=8080\n"); err != nil {
		t.Fatal(err)
	}

	// 制造一份旧版本备份目录（无 backup.json）。
	legacyDir := filepath.Join(mgr.ws.backupsDir(), "demo", "20260101-120000")
	if err := os.MkdirAll(legacyDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(legacyDir, composeFileName), []byte("services:\n  web:\n    image: nginx:1.25\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(legacyDir, "volume-demo_data.tar"), []byte("legacy-tar"), 0o600); err != nil {
		t.Fatal(err)
	}

	// 执行一次新版备份（写 backup.json）。
	if _, err := mgr.Backup(context.Background(), "demo", false); err != nil {
		t.Fatal(err)
	}

	list, err := mgr.ListBackups("demo")
	if err != nil {
		t.Fatal(err)
	}
	if len(list) != 2 {
		t.Fatalf("应列出 2 份备份，实际 %d", len(list))
	}
	// 最新在前，legacy 在后。
	if list[1].ID != "20260101-120000" {
		t.Fatalf("旧备份应排在后面，实际 %+v", list)
	}
	if !list[0].HasEnv || list[0].ConfigHash == "" {
		t.Fatalf("新备份应记录 has_env 与 config_hash，实际 %+v", list[0])
	}
	if len(list[1].Volumes) != 1 || list[1].Volumes[0] != "demo_data" {
		t.Fatalf("旧备份应自动识别 volume-demo_data.tar，实际 %+v", list[1].Volumes)
	}
}

func TestBackupRetentionAutoPrunesOldest(t *testing.T) {
	t.Setenv("BACKUP_MAX_KEEP", "2")
	mgr := NewManager(t.TempDir(), "")
	if _, _, err := mgr.ws.CommitProject("app", "services:\n  web:\n    image: nginx\n", ""); err != nil {
		t.Fatal(err)
	}

	for _, id := range []string{"20260101-010000", "20260102-010000", "20260103-010000"} {
		dir := filepath.Join(mgr.ws.backupsDir(), "app", id)
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, composeFileName), []byte("services:\n  web:\n    image: nginx\n"), 0o644); err != nil {
			t.Fatal(err)
		}
	}

	// 新建一份备份，触发自动裁剪（只保留最新 2 份）。
	if _, err := mgr.Backup(context.Background(), "app", false); err != nil {
		t.Fatal(err)
	}
	list, err := mgr.ListBackups("app")
	if err != nil {
		t.Fatal(err)
	}
	if len(list) != 2 {
		t.Fatalf("裁剪后应剩余 2 份备份，实际 %d: %+v", len(list), list)
	}
	for _, item := range list {
		if item.ID == "20260101-010000" || item.ID == "20260102-010000" {
			t.Fatalf("最老备份 %s 应已被裁剪", item.ID)
		}
	}
}

func TestBackupIDValidationRejectsTraversal(t *testing.T) {
	for _, bad := range []string{"", "..", "../etc", "a/b", "a\\b", ".hidden", "foo..bar"} {
		if err := ValidateBackupID(bad); err == nil {
			t.Errorf("非法 backupID %q 应被拒绝", bad)
		}
	}
	for _, good := range []string{"20260401-120000", "20260401-120000-1", "v1.0_backup"} {
		if err := ValidateBackupID(good); err != nil {
			t.Errorf("合法 backupID %q 不应被拒绝: %v", good, err)
		}
	}
}

func TestBackupDeleteAndArchiveChunkRoundTrip(t *testing.T) {
	mgr := NewManager(t.TempDir(), "")
	if _, _, err := mgr.ws.CommitProject("svc", "services:\n  api:\n    image: alpine\n", "SECRET=hello\n"); err != nil {
		t.Fatal(err)
	}
	if _, err := mgr.Backup(context.Background(), "svc", false); err != nil {
		t.Fatal(err)
	}
	list, err := mgr.ListBackups("svc")
	if err != nil || len(list) != 1 {
		t.Fatalf("预期 1 份备份，实际 err=%v len=%d", err, len(list))
	}
	id := list[0].ID

	// 按很小的分片循环拉取完整 .tar.gz。
	var raw bytes.Buffer
	var offset int64
	for {
		chunk, cerr := mgr.ReadBackupArchiveChunk("svc", id, offset, 64)
		if cerr != nil {
			t.Fatal(cerr)
		}
		part, derr := base64.StdEncoding.DecodeString(chunk.DataBase64)
		if derr != nil {
			t.Fatal(derr)
		}
		raw.Write(part)
		offset += int64(len(part))
		if chunk.EOF {
			if offset != chunk.TotalBytes {
				t.Fatalf("读取字节数 %d 与 TotalBytes %d 不一致", offset, chunk.TotalBytes)
			}
			break
		}
	}

	// 解压验证 tar.gz 内容完整包含 compose.yml 与 .env。
	gz, err := gzip.NewReader(&raw)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = gz.Close() }()
	tr := tar.NewReader(gz)
	found := map[string]string{}
	for {
		hdr, terr := tr.Next()
		if terr == io.EOF {
			break
		}
		if terr != nil {
			t.Fatal(terr)
		}
		data, rerr := io.ReadAll(tr)
		if rerr != nil {
			t.Fatal(rerr)
		}
		found[filepath.Base(hdr.Name)] = string(data)
	}
	if !strings.Contains(found[composeFileName], "image: alpine") {
		t.Fatalf("归档缺少 compose.yml 内容: %+v", found)
	}
	if found[envFileName] != "SECRET=hello\n" {
		t.Fatalf("归档缺少 .env 内容: %+v", found)
	}

	// 删除备份后列表应为空。
	if err := mgr.DeleteBackup(context.Background(), "svc", id); err != nil {
		t.Fatal(err)
	}
	after, err := mgr.ListBackups("svc")
	if err != nil || len(after) != 0 {
		t.Fatalf("删除后应无备份，实际 err=%v len=%d", err, len(after))
	}
}

func TestBackupRestoreConfigAndVolumeSafety(t *testing.T) {
	mgr := NewManager(t.TempDir(), "")
	const oldYAML = "services:\n  db:\n    image: postgres:16\n"
	const oldEnv = "POSTGRES_PASSWORD=oldpass\n"
	const newYAML = "services:\n  db:\n    image: postgres:17\n"
	if _, _, err := mgr.ws.CommitProject("pg", newYAML, "POSTGRES_PASSWORD=newpass\n"); err != nil {
		t.Fatal(err)
	}

	// 准备一份带数据卷归档的备份。
	id := "20260301-080000"
	bdir := filepath.Join(mgr.ws.backupsDir(), "pg", id)
	if err := os.MkdirAll(bdir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(bdir, composeFileName), []byte(oldYAML), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(bdir, envFileName), []byte(oldEnv), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(bdir, "volume-pg_data.tar"), []byte("TAR-PAYLOAD"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := writeBackupMeta(bdir, backupMeta{
		ID:             id,
		Name:           "pg",
		CreatedAt:      1772352000,
		Volumes:        []string{"pg_data"},
		VolumeArchives: map[string]string{"pg_data": "volume-pg_data.tar"},
		HasEnv:         true,
		ConfigHash:     HashProject(oldYAML, oldEnv),
	}); err != nil {
		t.Fatal(err)
	}

	// 1. 未确认必须拒绝。
	if _, err := mgr.RestoreBackup(context.Background(), "pg", id, BackupRestoreOptions{Confirmation: false}); err == nil {
		t.Fatal("未确认恢复应被拒绝")
	}

	// 2. 运行中恢复数据卷但未勾选 StopBeforeRestore 必须拒绝。
	mgr.runningCountOverride = func(context.Context, string) (int, error) { return 1, nil }
	stopped := false
	mgr.stopOverride = func(context.Context, string) error {
		stopped = true
		return nil
	}
	eng := &fakeBackupEngine{}
	mgr.migrationEngineOverride = eng
	mgr.SetHelperImageResolver(func(context.Context) (string, error) { return "arkade-agent:local", nil })

	if _, err := mgr.RestoreBackup(context.Background(), "pg", id, BackupRestoreOptions{
		RestoreVolumes:    true,
		StopBeforeRestore: false,
		Confirmation:      true,
	}); err == nil || !strings.Contains(err.Error(), "运行中的容器") {
		t.Fatalf("运行中且未允许停服时应拒绝恢复数据卷，实际: %v", err)
	}
	if stopped || len(eng.streamCalls) != 0 {
		t.Fatal("被拒绝的恢复不应调用停服或解包引擎")
	}

	// 3. 勾选 StopBeforeRestore 后先停服、再通过 ExtractVolumeFromFile 解包、再原子写回配置。
	res, err := mgr.RestoreBackup(context.Background(), "pg", id, BackupRestoreOptions{
		RestoreVolumes:    true,
		StopBeforeRestore: true,
		Confirmation:      true,
	})
	if err != nil {
		t.Fatalf("合法恢复不应失败: %v", err)
	}
	if !stopped {
		t.Fatal("恢复数据卷前应先停止编排")
	}
	if len(eng.streamCalls) != 1 {
		t.Fatalf("应调用一次卷解包，实际 %d 次", len(eng.streamCalls))
	}
	joinedArgs := strings.Join(eng.streamCalls[0], " ")
	for _, want := range []string{"--network none", "--entrypoint tar", "-v pg_data:/to", "arkade-agent:local", "-xf - -C /to"} {
		if !strings.Contains(joinedArgs, want) {
			t.Fatalf("解包命令缺少 %q，实际: %s", want, joinedArgs)
		}
	}
	if string(eng.streamData[0]) != "TAR-PAYLOAD" {
		t.Fatalf("传入解包 stdin 的字节不匹配: %q", string(eng.streamData[0]))
	}
	if res.ConfigHash != HashProject(oldYAML, oldEnv) {
		t.Fatalf("恢复后哈希不匹配: got=%s want=%s", res.ConfigHash, HashProject(oldYAML, oldEnv))
	}
	gotCfg, err := mgr.ws.Read("pg")
	if err != nil || gotCfg != oldYAML {
		t.Fatalf("工作区 compose.yml 未恢复: err=%v got=%q", err, gotCfg)
	}
	gotEnv, err := mgr.ws.ReadEnv("pg")
	if err != nil || gotEnv != oldEnv {
		t.Fatalf("工作区 .env 未恢复: err=%v got=%q", err, gotEnv)
	}
}
