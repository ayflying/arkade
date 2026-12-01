package compose

// backup_files.go 负责编排备份的本地文件复制、统计与 compose 命令预检。

import (
	"context"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
)

// copyProjectFiles 把项目目录下的文件复制到备份目录（不含子目录）。
//
// 为什么跳过子目录：目录里可能有 build 上下文或挂载的数据目录，
// 递归复制会把几 GB 的数据卷进备份，而用户要的是"配置备份"。
// 卷内容另有 IncludeVolumes 通道，职责分开更清楚。
func copyProjectFiles(srcDir, destDir string) ([]string, error) {
	entries, err := os.ReadDir(srcDir)
	if err != nil {
		return nil, fmt.Errorf("读取编排目录失败: %w", err)
	}
	copied := make([]string, 0, len(entries))
	for _, e := range entries {
		if e.IsDir() {
			continue
		}
		name := e.Name()
		// 跳过写入过程中的临时文件（见 workspace.Write 的原子写）。
		if strings.HasSuffix(name, ".tmp") {
			continue
		}
		src := filepath.Join(srcDir, name)
		dst := filepath.Join(destDir, name)
		if err := copyFile(src, dst); err != nil {
			return nil, err
		}
		copied = append(copied, name)
	}
	sort.Strings(copied)
	return copied, nil
}

// copyFile 复制单个文件。
func copyFile(src, dst string) error {
	in, err := os.Open(src)
	if err != nil {
		return fmt.Errorf("打开 %s 失败: %w", filepath.Base(src), err)
	}
	defer func() { _ = in.Close() }()

	info, err := in.Stat()
	if err != nil {
		return fmt.Errorf("读取 %s 信息失败: %w", filepath.Base(src), err)
	}
	out, err := os.OpenFile(dst, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, info.Mode().Perm())
	if err != nil {
		return fmt.Errorf("创建 %s 失败: %w", filepath.Base(dst), err)
	}
	if _, err := io.Copy(out, in); err != nil {
		_ = out.Close()
		return fmt.Errorf("复制 %s 失败: %w", filepath.Base(src), err)
	}
	if err := out.Close(); err != nil {
		return fmt.Errorf("关闭 %s 失败: %w", filepath.Base(dst), err)
	}
	return nil
}

// checkComposeAvailable 确认 compose 子命令可用（复用已配置的引擎可执行文件）。
func (m *Manager) checkComposeAvailable(ctx context.Context) error {
	checkCtx, cancel := context.WithTimeout(ctx, TimeoutShort)
	defer cancel()
	cmd := exec.CommandContext(checkCtx, m.runner.binary(), "compose", "version")
	cmd.Env = m.runner.environ()
	if out, err := cmd.CombinedOutput(); err != nil {
		return fmt.Errorf("compose 不可用（%v）：%s", err, truncate(string(out)))
	}
	return nil
}

// sanitizeFileName 把卷名转成安全的文件名片段。
//
// 卷名来自引擎（可能含点、斜杠以外的大部分字符），但备份文件名要落盘，
// 保守起见只保留字母数字与 -_.
func sanitizeFileName(s string) string {
	var b strings.Builder
	for _, r := range s {
		switch {
		case r >= 'a' && r <= 'z', r >= 'A' && r <= 'Z', r >= '0' && r <= '9',
			r == '-', r == '_', r == '.':
			b.WriteRune(r)
		default:
			b.WriteRune('_')
		}
	}
	return b.String()
}

// collectFiles 统计备份目录下的文件清单与总大小（不递归子目录）。
func collectFiles(dir string) ([]string, int64, error) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil, 0, fmt.Errorf("统计备份内容失败: %w", err)
	}
	files := make([]string, 0, len(entries))
	var total int64
	for _, e := range entries {
		if e.IsDir() {
			continue
		}
		info, ierr := e.Info()
		if ierr != nil {
			continue
		}
		files = append(files, e.Name())
		total += info.Size()
	}
	sort.Strings(files)
	return files, total, nil
}
