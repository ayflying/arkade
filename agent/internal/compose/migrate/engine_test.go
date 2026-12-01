package migrate

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

type streamEngineFunc struct {
	output func(ctx context.Context, args ...string) ([]byte, error)
	stream func(ctx context.Context, in io.Reader, out io.Writer, args ...string) error
}

func (s streamEngineFunc) Output(ctx context.Context, args ...string) ([]byte, error) {
	return s.output(ctx, args...)
}

func (s streamEngineFunc) Stream(ctx context.Context, in io.Reader, out io.Writer, args ...string) error {
	return s.stream(ctx, in, out, args...)
}

// TestArchiveVolumeToFileEnforcesLimitDuringStream 验证超限时边写边中止，不写满磁盘并清理半截文件。
func TestArchiveVolumeToFileEnforcesLimitDuringStream(t *testing.T) {
	dest := filepath.Join(t.TempDir(), "vol.tar")
	var ctxCanceled bool
	var capturedArgs []string

	eng := streamEngineFunc{
		output: func(ctx context.Context, args ...string) ([]byte, error) {
			if len(args) > 0 && args[0] == "inspect" {
				return []byte(strings.TrimPrefix(args[len(args)-1], "arkade-migrate-")), nil
			}
			return nil, nil
		},
		stream: func(ctx context.Context, in io.Reader, out io.Writer, args ...string) error {
			capturedArgs = append([]string(nil), args...)
			// 写入两块，每块 8 字节；上限 10 字节，第二块应立刻触发超限与取消。
			if _, err := out.Write([]byte("12345678")); err != nil {
				return err
			}
			_, err := out.Write([]byte("abcdefgh"))
			ctxCanceled = ctx.Err() != nil
			return err
		},
	}

	_, _, err := ArchiveVolumeToFile(t.Context(), eng, "custom/helper:1", "demo_vol", dest, 10)
	if !errors.Is(err, ErrVolumeArchiveTooLarge) {
		t.Fatalf("应返回 ErrVolumeArchiveTooLarge，实际 %v", err)
	}
	if !ctxCanceled {
		t.Fatal("超限时应立即取消临时容器上下文")
	}
	if _, statErr := os.Stat(dest); !os.IsNotExist(statErr) {
		t.Fatalf("超限失败后应删除半截归档文件，statErr=%v", statErr)
	}
	joined := strings.Join(capturedArgs, " ")
	for _, want := range []string{"--network none", "--entrypoint tar", "custom/helper:1", "-v demo_vol:/from:ro"} {
		if !strings.Contains(joined, want) {
			t.Fatalf("命令参数缺少 %q，实际: %s", want, joined)
		}
	}
}

// TestArchiveVolumeToFileComputesHashInSinglePass 验证流式落盘与单遍 SHA-256 一致。
func TestArchiveVolumeToFileComputesHashInSinglePass(t *testing.T) {
	dest := filepath.Join(t.TempDir(), "vol.tar")
	payload := []byte("hello-streaming-volume-archive")
	fd := &fakeDocker{payload: payload}

	gotSHA, gotSize, err := ArchiveVolumeToFile(t.Context(), funcEngineOf(fd.run), "my/agent:0.2.1", "v1", dest, 1024)
	if err != nil {
		t.Fatalf("打包失败: %v", err)
	}
	sum := sha256.Sum256(payload)
	wantSHA := hex.EncodeToString(sum[:])
	if gotSHA != wantSHA || gotSize != int64(len(payload)) {
		t.Fatalf("hash/size 不符：got=(%s,%d) want=(%s,%d)", gotSHA, gotSize, wantSHA, len(payload))
	}
	raw, err := os.ReadFile(dest)
	if err != nil || string(raw) != string(payload) {
		t.Fatalf("落盘内容不符: err=%v got=%q", err, string(raw))
	}
}

// TestFuncEngineStreamPreservesStderrOnError 验证测试假引擎失败时保留 stderr 诊断信息。
func TestFuncEngineStreamPreservesStderrOnError(t *testing.T) {
	eng := funcEngineOf(func(ctx context.Context, args ...string) ([]byte, error) {
		return []byte("tar: write error: No space left on device"), errors.New("exit status 1")
	})
	err := eng.Stream(t.Context(), nil, io.Discard, "run")
	if err == nil || !strings.Contains(err.Error(), "No space left") {
		t.Fatalf("应保留 stderr 文本，实际: %v", err)
	}
	if msg := filterImportError(err, err.Error()); !strings.Contains(msg, "磁盘空间不足") {
		t.Fatalf("应映射为磁盘空间不足，实际: %q", msg)
	}
}

// TestExporterAndImporterUseCustomHelperImageResolver 验证自定义辅助镜像解析器生效。
func TestExporterAndImporterUseCustomHelperImageResolver(t *testing.T) {
	exp, fd := newTestExporter(t, []byte("tar-data"))
	exp.SetHelperImageResolver(func(ctx context.Context) (string, error) {
		return "sha256:self-agent-image", nil
	})
	if _, err := exp.Export(t.Context(), "v_custom", "demo"); err != nil {
		t.Fatalf("导出失败: %v", err)
	}
	if len(fd.calls) != 1 || !strings.Contains(strings.Join(fd.calls[0], " "), "sha256:self-agent-image") {
		t.Fatalf("导出未使用解析出的辅助镜像: %v", fd.calls)
	}

	imp, ifd := newTestImporter(t)
	imp.SetHelperImageResolver(func(ctx context.Context) (string, error) {
		return "sha256:self-hub-image", nil
	})
	data := []byte("import-tar-data")
	snap, _, err := imp.Begin(t.Context(), "v_target", "demo", int64(len(data)), sha(data), "")
	if err != nil {
		t.Fatalf("begin 失败: %v", err)
	}
	putAll(t, imp, snap.TaskID, data)
	if _, err := imp.Commit(t.Context(), snap.TaskID, sha(data)); err != nil {
		t.Fatalf("commit 失败: %v", err)
	}
	if len(ifd.calls) != 1 || !strings.Contains(strings.Join(ifd.calls[0], " "), "sha256:self-hub-image") {
		t.Fatalf("导入未使用解析出的辅助镜像: %v", ifd.calls)
	}
}
