package stacks

import (
	"net/http/httptest"
	"testing"
)

func TestValidateBackupID(t *testing.T) {
	for _, bad := range []string{"", "..", "../foo", "a/b", ".env", "bad..id"} {
		if err := validateBackupID(bad); err == nil {
			t.Errorf("非法 backupID %q 应返回错误", bad)
		}
	}
	for _, good := range []string{"20260401-120000", "20260401-120000-2", "snap_1.0"} {
		if err := validateBackupID(good); err != nil {
			t.Errorf("合法 backupID %q 不应报错: %v", good, err)
		}
	}
}

func TestBackupArchiveWriterHeaders(t *testing.T) {
	rec := httptest.NewRecorder()
	w := &backupArchiveWriter{w: rec, filename: "demo-20260401-120000.tar.gz", size: 5}
	if _, err := w.Write([]byte("hello")); err != nil {
		t.Fatal(err)
	}
	if rec.Header().Get("Cache-Control") != "no-store" {
		t.Fatalf("应带 Cache-Control: no-store，实际 %q", rec.Header().Get("Cache-Control"))
	}
	if rec.Header().Get("Content-Type") != "application/gzip" {
		t.Fatalf("Content-Type 不符: %q", rec.Header().Get("Content-Type"))
	}
	if rec.Header().Get("Content-Disposition") != `attachment; filename="demo-20260401-120000.tar.gz"` {
		t.Fatalf("Content-Disposition 不符: %q", rec.Header().Get("Content-Disposition"))
	}
	if rec.Header().Get("Content-Length") != "5" {
		t.Fatalf("Content-Length 不符: %q", rec.Header().Get("Content-Length"))
	}
	if rec.Body.String() != "hello" {
		t.Fatalf("响应体不符: %q", rec.Body.String())
	}
}
