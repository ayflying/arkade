package compose

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func buildTestTarGz(t *testing.T, entries map[string][]byte) []byte {
	t.Helper()
	var buf bytes.Buffer
	gz := gzip.NewWriter(&buf)
	tw := tar.NewWriter(gz)
	for name, data := range entries {
		hdr := &tar.Header{
			Name: name,
			Mode: 0o644,
			Size: int64(len(data)),
		}
		if err := tw.WriteHeader(hdr); err != nil {
			t.Fatal(err)
		}
		if _, err := tw.Write(data); err != nil {
			t.Fatal(err)
		}
	}
	if err := tw.Close(); err != nil {
		t.Fatal(err)
	}
	if err := gz.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func uploadArchiveChunks(t *testing.T, mgr *Manager, name string, raw []byte, chunkSize int) string {
	t.Helper()
	initRes, err := mgr.InitBackupImport(name, int64(len(raw)))
	if err != nil {
		t.Fatalf("InitBackupImport 失败: %v", err)
	}
	for off := 0; off < len(raw); off += chunkSize {
		end := off + chunkSize
		if end > len(raw) {
			end = len(raw)
		}
		got, err := mgr.WriteBackupImportChunk(initRes.ImportID, int64(off), raw[off:end])
		if err != nil {
			t.Fatalf("WriteBackupImportChunk(offset=%d) 失败: %v", off, err)
		}
		if got != int64(end) {
			t.Fatalf("received = %d, want %d", got, end)
		}
	}
	return initRes.ImportID
}

func TestBackupImportRestoreNewStackAndVolumeRemap(t *testing.T) {
	mgr := NewManager(t.TempDir(), "")
	eng := &fakeBackupEngine{}
	mgr.migrationEngineOverride = eng
	mgr.SetHelperImageResolver(func(context.Context) (string, error) { return "alpine:3.20", nil })
	mgr.runningCountOverride = func(context.Context, string) (int, error) { return 0, nil }

	metaJSON, _ := json.Marshal(backupMeta{
		ID:             "20261208-100000",
		Name:           "blog",
		CreatedAt:      1765188000,
		Volumes:        []string{"blog_db", "shared_assets"},
		VolumeArchives: map[string]string{"blog_db": "volume-blog_db.tar", "shared_assets": "volume-shared_assets.tar"},
		HasEnv:         true,
	})
	composeBody := "services:\n  web:\n    image: nginx:1.27\nvolumes:\n  db: {}\n"
	envBody := "DB_PASS=secret\n"
	archive := buildTestTarGz(t, map[string][]byte{
		"blog-20261208-100000/backup.json":              metaJSON,
		"blog-20261208-100000/compose.yml":              []byte(composeBody),
		"blog-20261208-100000/.env":                     []byte(envBody),
		"blog-20261208-100000/volume-blog_db.tar":       []byte("DB-TAR-PAYLOAD"),
		"blog-20261208-100000/volume-shared_assets.tar": []byte("SHARED-PAYLOAD"),
	})

	// 换名恢复为 blog2：原 blog_db 应自动映射为 blog2_db，外部共享卷 shared_assets 保持不变。
	importID := uploadArchiveChunks(t, mgr, "blog2", archive, 128)
	res, err := mgr.CommitBackupImport(context.Background(), "blog2", importID, BackupImportCommitOptions{
		RestoreNow:        true,
		RestoreVolumes:    true,
		StopBeforeRestore: true,
		Confirmation:      true,
	})
	if err != nil {
		t.Fatalf("CommitBackupImport 失败: %v", err)
	}
	if !res.Restored {
		t.Fatalf("期望 restored=true")
	}
	if res.Content != composeBody || res.EnvContent != envBody {
		t.Fatalf("恢复内容不一致: content=%q env=%q", res.Content, res.EnvContent)
	}
	if len(res.RestoredVolumes) != 2 || res.RestoredVolumes[0] != "blog2_db" || res.RestoredVolumes[1] != "shared_assets" {
		t.Fatalf("卷重映射异常: %+v", res.RestoredVolumes)
	}
	if len(res.Warnings) == 0 || !strings.Contains(res.Warnings[0], "blog2_db") {
		t.Fatalf("换名恢复应提示卷名映射警告，实际 %+v", res.Warnings)
	}

	// 验证工作区已真正落盘。
	snap, err := mgr.ReadProjectConfig(context.Background(), "blog2")
	if err != nil || !snap.Exists || snap.Content != composeBody || snap.EnvContent != envBody {
		t.Fatalf("工作区读取失败: err=%v snap=%+v", err, snap)
	}

	// 验证临时上传目录已彻底清理。
	if _, serr := os.Stat(filepath.Join(mgr.importRootDir(), importID)); !os.IsNotExist(serr) {
		t.Fatalf("临时上传会话目录未被清理: %v", serr)
	}

	// 验证历史备份列表已入库。
	list, err := mgr.ListBackups("blog2")
	if err != nil || len(list) != 1 || list[0].ID != res.Backup.ID {
		t.Fatalf("历史备份列表异常: err=%v list=%+v", err, list)
	}
}

func TestBackupImportOnlyStoreWithoutRestore(t *testing.T) {
	mgr := NewManager(t.TempDir(), "")
	archive := buildTestTarGz(t, map[string][]byte{
		"compose.yml": []byte("services:\n  api:\n    image: alpine:3.20\n"),
	})
	importID := uploadArchiveChunks(t, mgr, "svc", archive, 256)
	res, err := mgr.CommitBackupImport(context.Background(), "svc", importID, BackupImportCommitOptions{
		RestoreNow: false,
	})
	if err != nil {
		t.Fatalf("仅导入备份失败: %v", err)
	}
	if res.Restored {
		t.Fatalf("RestoreNow=false 时不应标记 restored")
	}
	if mgr.ws.Exists("svc") {
		t.Fatalf("RestoreNow=false 时不应创建编排工作区")
	}
}

func TestBackupImportRejectsUnsafeArchivesAndBadChunks(t *testing.T) {
	mgr := NewManager(t.TempDir(), "")

	// 1. 缺少 compose.yml
	noCompose := buildTestTarGz(t, map[string][]byte{"demo/readme.txt": []byte("hello")})
	id1 := uploadArchiveChunks(t, mgr, "demo", noCompose, 64)
	if _, err := mgr.CommitBackupImport(context.Background(), "demo", id1, BackupImportCommitOptions{}); err == nil {
		t.Fatalf("缺少 compose.yml 应被拒绝")
	}

	// 2. 路径穿越 ../evil
	traversal := buildTestTarGz(t, map[string][]byte{"../evil": []byte("boom")})
	id2 := uploadArchiveChunks(t, mgr, "demo", traversal, 64)
	if _, err := mgr.CommitBackupImport(context.Background(), "demo", id2, BackupImportCommitOptions{}); err == nil {
		t.Fatalf("路径穿越归档应被拒绝")
	}

	// 3. symlink 拒绝
	var symBuf bytes.Buffer
	gz := gzip.NewWriter(&symBuf)
	tw := tar.NewWriter(gz)
	_ = tw.WriteHeader(&tar.Header{Name: "demo/link", Typeflag: tar.TypeSymlink, Linkname: "/etc/passwd"})
	_ = tw.Close()
	_ = gz.Close()
	id3 := uploadArchiveChunks(t, mgr, "demo", symBuf.Bytes(), 64)
	if _, err := mgr.CommitBackupImport(context.Background(), "demo", id3, BackupImportCommitOptions{}); err == nil {
		t.Fatalf("包含 symlink 的归档应被拒绝")
	}

	// 4. 分片偏移错乱
	initRes, err := mgr.InitBackupImport("demo", 10)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := mgr.WriteBackupImportChunk(initRes.ImportID, 5, []byte("12345")); err == nil {
		t.Fatalf("offset 不匹配应被拒绝")
	}
	_ = mgr.AbortBackupImport(initRes.ImportID)
}
