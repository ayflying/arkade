// engine.go：执行引擎命令行（默认 docker，可换成 podman）的最小抽象与共用卷归档读写层。
//
// ============================ 为什么要分成 Output 与 Stream ============================
//
// 卷归档有两类完全不同的调用：
//   - 短命令（volume inspect / volume create / rm / ps）：输出只有几十字节，
//     收进内存最省事；
//   - 归档数据通道（tar -cf - / tar -xf -）：数据量可达上百 GB。
//     这类命令**绝不能**经过内存缓冲，否则一次备份就能把 Agent 撑爆。
//
// 因此 Output 用于前者，Stream 用于后者：后者把命令的 stdin 与 stdout
// 直接连到调用方的 Reader / Writer。
//
// ============================ 为什么不挂宿主目录 ============================
//
// 早期实现把"宿主目录"用 -v <目录>:/backup 挂进临时容器，再用容器内路径
// tar -cf /backup/x.tar 落盘。这在**裸机 Agent** 上成立，但 Agent 本身跑在
// 容器里时（deploy/docker）就全错了：传给引擎的是**容器内**路径
// （/opt/arkade/agent/transfers/...），宿主机上并没有这个目录，
// 引擎会新建它并把归档写到宿主机别处，容器内既读不到也删不掉。
//
// 改成 stdio 直通后，归档字节在 Agent 进程里流过：Agent 读写的是自己的
// 文件系统，路径解释只有一次，容器内 / 裸机两种情况都成立。
//
// 编排备份（compose/backup_volumes.go）与跨服务器迁移（archive.go / import_io.go）
// 共用此处的 ArchiveVolumeToFile / ExtractVolumeFromFile，确保两处拥有完全一致的
// --network none、--entrypoint tar、容器清理与限额语义。
package migrate

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"hash"
	"io"
	"os"
	"os/exec"
	"strings"
)

// defaultHelperImage 是未注入外部解析器时的默认临时容器镜像。
//
// 实际运行时优先通过 HelperImageResolver 获取（支持 HELPER_IMAGE 与本机自回退），
// 仅在独立单测或未接线场景下回退到此默认值。
const defaultHelperImage = "alpine:3.20"

// HelperImageResolver 解析可用于执行 tar 的本地辅助镜像引用或 ID。
type HelperImageResolver func(context.Context) (string, error)

// Engine 执行一条引擎命令。
type Engine interface {
	// Output 执行命令并返回合并输出，用于短命令。
	Output(ctx context.Context, args ...string) ([]byte, error)
	// Stream 执行命令，把 in 接到 stdin（为 nil 时不提供 stdin），
	// 把 stdout 直接写进 out，stderr 收进有界缓冲用于报错。
	Stream(ctx context.Context, in io.Reader, out io.Writer, args ...string) error
}

// ExecEngine 用真实子进程执行命令。
type ExecEngine struct {
	// Binary 是引擎命令行，空表示 docker。
	Binary string
	// Env 是子进程环境（必须已做脱敏，见 compose.Runner.environ）。
	Env []string
}

// NewExecEngine 构造真实执行器。
func NewExecEngine(binary string, env []string) *ExecEngine {
	return &ExecEngine{Binary: binary, Env: env}
}

// Output 实现 Engine。
func (e *ExecEngine) Output(ctx context.Context, args ...string) ([]byte, error) {
	cmd := exec.CommandContext(ctx, e.binary(), args...)
	cmd.Env = e.Env
	return cmd.CombinedOutput()
}

// Stream 实现 Engine。
func (e *ExecEngine) Stream(ctx context.Context, in io.Reader, out io.Writer, args ...string) error {
	cmd := exec.CommandContext(ctx, e.binary(), args...)
	cmd.Env = e.Env
	if in != nil {
		cmd.Stdin = in
	}
	cmd.Stdout = out
	var stderr limitedBuffer
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		if msg := stderr.String(); msg != "" {
			return fmt.Errorf("%w: %s", err, msg)
		}
		return err
	}
	return nil
}

func (e *ExecEngine) binary() string {
	if e == nil || e.Binary == "" {
		return "docker"
	}
	return e.Binary
}

// ArchiveVolumeToFile 用临时容器将具名卷打包为 tar 流并落盘到 destPath。
//
// 同时做三件事：
//  1. 以 --entrypoint tar 覆盖镜像入口，兼容 alpine:3.20、arkade-agent、arkade-hub 及自定义辅助镜像；
//  2. 在流式写入期间同步计算 SHA-256，避免落盘后再完整重读一次大文件；
//  3. 若 maxBytes > 0，超过上限时立即中止写入并取消临时容器，防止打满磁盘。
//
// 失败时会删除半截归档文件（但若发生 ErrHelperCleanup，调用方可据此保留现场目录）。
func ArchiveVolumeToFile(
	ctx context.Context,
	engine Engine,
	helperImage, volume, destPath string,
	maxBytes int64,
) (sha256Hex string, size int64, err error) {
	if engine == nil {
		engine = NewExecEngine("", nil)
	}
	if strings.TrimSpace(helperImage) == "" {
		helperImage = defaultHelperImage
	}

	f, ferr := os.OpenFile(destPath, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, 0o600)
	if ferr != nil {
		return "", 0, fmt.Errorf("创建归档文件失败: %w", ferr)
	}

	runCtx, cancel := context.WithCancel(ctx)
	defer cancel()

	w := &limitedHashWriter{
		dst:    f,
		hasher: sha256.New(),
		limit:  maxBytes,
		cancel: cancel,
	}

	// 只挂具名卷为只读 /from，绝不挂任何宿主机路径。
	runErr := runArchiveHelper(runCtx, engine, nil, w,
		"--entrypoint", "tar",
		"-v", volume+":/from:ro",
		helperImage,
		"-cf", "-", "-C", "/from", ".")
	closeErr := f.Close()

	if w.exceeded {
		_ = os.Remove(destPath)
		if errors.Is(runErr, ErrHelperCleanup) {
			return "", 0, errors.Join(ErrVolumeArchiveTooLarge, ErrHelperCleanup)
		}
		return "", 0, ErrVolumeArchiveTooLarge
	}
	if runErr != nil {
		if !errors.Is(runErr, ErrHelperCleanup) {
			_ = os.Remove(destPath)
		}
		return "", 0, runErr
	}
	if closeErr != nil {
		_ = os.Remove(destPath)
		return "", 0, fmt.Errorf("写入归档文件失败: %w", closeErr)
	}
	return hex.EncodeToString(w.hasher.Sum(nil)), w.written, nil
}

// ExtractVolumeFromFile 将本地已校验的 tar 文件通过 stdin 流式解包到目标具名卷。
//
// 同样使用 --entrypoint tar + -i，不挂载任何宿主机目录，确保容器内/裸机部署一致。
func ExtractVolumeFromFile(
	ctx context.Context,
	engine Engine,
	helperImage, volume, srcPath string,
) error {
	if engine == nil {
		engine = NewExecEngine("", nil)
	}
	if strings.TrimSpace(helperImage) == "" {
		helperImage = defaultHelperImage
	}

	f, err := os.Open(srcPath)
	if err != nil {
		return fmt.Errorf("读取归档文件失败: %w", err)
	}
	runErr := runArchiveHelper(ctx, engine, f, nil,
		"--entrypoint", "tar",
		"-v", volume+":/to",
		helperImage,
		"-xf", "-", "-C", "/to")
	// 必须先关闭句柄再返回，Windows 上未关闭的文件无法被调用方清理删除。
	closeErr := f.Close()
	if runErr != nil {
		return runErr
	}
	if closeErr != nil {
		return fmt.Errorf("关闭归档文件失败: %w", closeErr)
	}
	return nil
}

// limitedHashWriter 边写盘边算 SHA-256，并在超过上限时立即切断流与子进程。
type limitedHashWriter struct {
	dst      io.Writer
	hasher   hash.Hash
	limit    int64
	written  int64
	exceeded bool
	cancel   context.CancelFunc
}

func (w *limitedHashWriter) Write(p []byte) (int, error) {
	if w.exceeded {
		return 0, ErrVolumeArchiveTooLarge
	}
	if w.limit > 0 && w.written+int64(len(p)) > w.limit {
		w.exceeded = true
		if w.cancel != nil {
			w.cancel()
		}
		return 0, ErrVolumeArchiveTooLarge
	}
	n, err := w.dst.Write(p)
	if n > 0 {
		w.written += int64(n)
		_, _ = w.hasher.Write(p[:n])
	}
	return n, err
}

// limitedBuffer 只保留尾部，避免 tar 的告警把内存吃光。
type limitedBuffer struct{ buf bytes.Buffer }

const maxStderrBytes = 8 << 10

func (b *limitedBuffer) Write(p []byte) (int, error) {
	b.buf.Write(p)
	if b.buf.Len() > maxStderrBytes {
		data := b.buf.Bytes()
		kept := append([]byte(nil), data[len(data)-maxStderrBytes:]...)
		b.buf.Reset()
		b.buf.Write(kept)
	}
	return len(p), nil
}

func (b *limitedBuffer) String() string {
	return string(bytes.TrimSpace(b.buf.Bytes()))
}

// funcEngine 把一个纯函数适配成 Engine。
//
// 保留它是因为测试大量用"按 argv 分支的假引擎"来模拟 docker：
// 成功时把返回字节当作 stdout 写入 out；失败时把返回字节拼进错误文本，
// 与 ExecEngine.Stream 透传 stderr 的语义保持一致。
type funcEngine struct {
	fn func(ctx context.Context, args ...string) ([]byte, error)
}

func (f funcEngine) Output(ctx context.Context, args ...string) ([]byte, error) {
	return f.fn(ctx, args...)
}

func (f funcEngine) Stream(ctx context.Context, in io.Reader, out io.Writer, args ...string) error {
	data, err := f.fn(ctx, args...)
	if err != nil {
		if msg := strings.TrimSpace(string(data)); msg != "" {
			return fmt.Errorf("%w: %s", err, msg)
		}
		return err
	}
	if out != nil && len(data) > 0 {
		if _, werr := out.Write(data); werr != nil {
			return werr
		}
	}
	return nil
}

// funcEngineOf 把"按 argv 分支的假引擎"适配成 Engine。
func funcEngineOf(fn func(ctx context.Context, args ...string) ([]byte, error)) Engine {
	return funcEngine{fn: fn}
}
