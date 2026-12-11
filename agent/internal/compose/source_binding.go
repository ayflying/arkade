package compose

// source_binding.go 管理「外部原路径原地接管」的绑定元数据。
//
// 当目标外部编排（例如宝塔 /www/server/panel/data/compose/ollama）在 Agent 容器内
// 以相同路径同路径挂载且可读写时，Arkade 不再复制 compose.yml 到
// <data_dir>/stacks/<name>/compose.yml，而是只在 <data_dir>/stacks/<name>/ 下
// 写入一个轻量绑定文件 .arkade-source.json，指向原目录与原文件名。
//
// 这样带来三个好处：
//  1. docker compose 始终在原目录原地执行，容器标签里的 config_files / working_dir
//     与宝塔完全一致，两边无缝共存；
//  2. 相对路径挂载（./data:/data）、外部 env_file、configs 等无需搬家即可正常使用；
//  3. 解除纳管（Unbind）或删除绑定记录时，只删 .arkade-source.json 所在的 Arkade
//     控制目录，绝不误删用户宿主机的原始编排目录及其 ./data 数据目录。

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

const sourceBindingFileName = ".arkade-source.json"

// SourceBinding 描述一个已纳管编排的外部原地目录绑定。
type SourceBinding struct {
	// Dir 是宿主机与 Agent 容器内一致的编排工作目录绝对路径。
	Dir string `json:"dir"`
	// ConfigFile 是相对于 Dir 的编排文件名（例如 docker-compose.yaml 或 compose.yml）。
	ConfigFile string `json:"config_file"`
	// EnvFile 是相对于 Dir 的环境变量文件名（默认 .env，也可为 stack.env）。
	EnvFile string `json:"env_file,omitempty"`
}

// normalizeSourceBinding 校验并规范化绑定参数，防路径穿越。
func normalizeSourceBinding(b SourceBinding) (SourceBinding, error) {
	dir := filepath.Clean(strings.TrimSpace(b.Dir))
	if dir == "" || !filepath.IsAbs(dir) {
		return SourceBinding{}, fmt.Errorf("原地接管目录必须是绝对路径")
	}
	cfgRel, err := cleanRelativeFile(b.ConfigFile, "编排文件")
	if err != nil {
		return SourceBinding{}, err
	}
	envRel := strings.TrimSpace(b.EnvFile)
	if envRel == "" {
		envRel = envFileName
	} else {
		envRel, err = cleanRelativeFile(envRel, "环境变量文件")
		if err != nil {
			return SourceBinding{}, err
		}
	}
	return SourceBinding{
		Dir:        dir,
		ConfigFile: cfgRel,
		EnvFile:    envRel,
	}, nil
}

// cleanRelativeFile 确保配置/环境文件位于工作目录内部（禁止绝对路径与 .. 逃逸）。
func cleanRelativeFile(raw, label string) (string, error) {
	p := strings.TrimSpace(raw)
	if p == "" {
		return "", fmt.Errorf("%s路径不能为空", label)
	}
	if filepath.IsAbs(p) || strings.HasPrefix(p, "/") || strings.HasPrefix(p, `\`) {
		return "", fmt.Errorf("%s必须位于编排目录之内", label)
	}
	cleaned := filepath.Clean(p)
	if cleaned == "." || cleaned == ".." || strings.HasPrefix(cleaned, ".."+string(filepath.Separator)) {
		return "", fmt.Errorf("%s路径不合法", label)
	}
	return cleaned, nil
}

// stackDir 返回 Arkade 管理区内该项目的控制目录（<data_dir>/stacks/<name>）。
// 无论项目是复制到工作区还是原地绑定，该目录都唯一标识项目已被 Arkade 纳管。
func (w *Workspace) stackDir(name string) (string, error) {
	n, err := cleanName(name)
	if err != nil {
		return "", err
	}
	return w.safeJoin(w.stacksDir(), n)
}

// SourceBinding 读取项目的原地目录绑定；未绑定或绑定文件非法时返回 false。
func (w *Workspace) SourceBinding(name string) (SourceBinding, bool) {
	dir, err := w.stackDir(name)
	if err != nil {
		return SourceBinding{}, false
	}
	raw, err := os.ReadFile(filepath.Join(dir, sourceBindingFileName))
	if err != nil {
		return SourceBinding{}, false
	}
	var b SourceBinding
	if err := json.Unmarshal(raw, &b); err != nil {
		return SourceBinding{}, false
	}
	norm, err := normalizeSourceBinding(b)
	if err != nil {
		return SourceBinding{}, false
	}
	return norm, true
}

// IsBound 判断该项目是否处于外部原地目录绑定模式。
func (w *Workspace) IsBound(name string) bool {
	_, ok := w.SourceBinding(name)
	return ok
}

// CanBindSource 判断外部编排目录与配置文件是否在当前进程内同路径可读写，
// 且不在 Arkade 自己的 stacks 目录下（避免循环自绑定）。
func (w *Workspace) CanBindSource(workDir, configRel, envRel string) (SourceBinding, bool) {
	b, err := normalizeSourceBinding(SourceBinding{
		Dir:        workDir,
		ConfigFile: configRel,
		EnvFile:    envRel,
	})
	if err != nil {
		return SourceBinding{}, false
	}
	if absStacks, serr := filepath.Abs(w.stacksDir()); serr == nil {
		if absDir, derr := filepath.Abs(b.Dir); derr == nil {
			if rel, rerr := filepath.Rel(absStacks, absDir); rerr == nil &&
				rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
				return SourceBinding{}, false
			}
		}
	}
	cfgPath := filepath.Join(b.Dir, b.ConfigFile)
	info, err := os.Stat(cfgPath)
	if err != nil || info.IsDir() {
		return SourceBinding{}, false
	}
	// 用 O_RDWR 打开一次立即关闭：无临时文件、跨平台，直接证明文件真实存在且可读写。
	f, err := os.OpenFile(cfgPath, os.O_RDWR, 0)
	if err != nil {
		return SourceBinding{}, false
	}
	_ = f.Close()
	return b, true
}

// BindSource 为项目写入原地目录绑定元数据（原子写盘）。
func (w *Workspace) BindSource(name string, b SourceBinding) error {
	norm, err := normalizeSourceBinding(b)
	if err != nil {
		return err
	}
	dir, err := w.stackDir(name)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return fmt.Errorf("创建编排控制目录失败: %w", err)
	}
	data, err := json.MarshalIndent(norm, "", "  ")
	if err != nil {
		return fmt.Errorf("序列化原地绑定信息失败: %w", err)
	}
	target := filepath.Join(dir, sourceBindingFileName)
	tmp := commitTempName(target)
	if err := os.WriteFile(tmp, append(data, '\n'), 0o644); err != nil {
		return fmt.Errorf("写入原地绑定信息失败: %w", err)
	}
	if err := os.Rename(tmp, target); err != nil {
		_ = os.Remove(tmp)
		return fmt.Errorf("保存原地绑定信息失败: %w", err)
	}
	return nil
}

// Unbind 移除 Arkade 控制目录（<data_dir>/stacks/<name>）。
// 对于复制到工作区的项目，会删除工作区副本；对于原地绑定项目，仅删除绑定元数据，
// 绝不触碰外部宿主机原目录及其中的配置文件或数据目录。
func (w *Workspace) Unbind(name string) error {
	dir, err := w.stackDir(name)
	if err != nil {
		return err
	}
	if err := os.RemoveAll(dir); err != nil {
		return fmt.Errorf("移除编排纳管记录失败: %w", err)
	}
	return nil
}
