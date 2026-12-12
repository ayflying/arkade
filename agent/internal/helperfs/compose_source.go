package helperfs

// compose_source.go：hidden CLI `compose-source-helper` 的主体。
//
// 与 volume-file-helper 的差异：
//   - 根固定 /source（工作目录的只读 bind），不接受参数；
//   - 只做一件事：按**相对路径**读一个普通文件并回传 base64；
//   - 不列目录、不写、不删、不 rename。
//
// 因此它比 volume helper 的能力面窄得多：即使被误用，
// 也只能读到 /source 之内的一份普通文件。

import (
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"os"
	"syscall"
)

const (
	// SourceRoot 是工作目录在 helper 容器内的固定挂载点。
	SourceRoot = "/source"
	// SourceRequestPath 直接复用 RequestPath：**注入端只有这一个位置**。
	//
	// 真实故障：这里曾写成独立的 /compose-source-request.json，
	// 而公共的 injectHelper 永远往 /request.json 写，
	// 于是 hidden CLI 读不到请求、直接 exit 3、不写任何回执，
	// 上层只能看到"进程失败且未留下结果"，最终全部 runtime_failed。
	// 用同一个常量而不是各自写字面量，从根上消除这类两边漂移。
	SourceRequestPath = RequestPath
	// SourceResponsePath 是结果文件位置（必须与 runtime 侧读取路径一致）。
	SourceResponsePath = ResponsePath
	// MaxSourceBytes 是单份 compose 文件上限（对齐 ScanImportSafety）。
	MaxSourceBytes = 1 << 20
	// MaxEnvBytes 是同目录环境变量文件上限（对齐 compose.ValidateEnvContent）。
	MaxEnvBytes = 256 * 1024
)

// SourceRequest 是线上请求。
type SourceRequest struct {
	// ConfigFile 是相对于 /source 的路径。
	ConfigFile string `json:"config_file"`
	// EnvFile 是相对于 /source 的环境变量文件路径（如 stack.env 或 .env）；为空时不读。
	EnvFile string `json:"env_file,omitempty"`
	// EnvCandidates 是未显式声明 environment_file 标签时按优先级探测的候选相对路径列表
	// （例如同目录 .env、编排文件同名目录下的 .env 等），按顺序命中第一个存在的普通文件。
	EnvCandidates []string `json:"env_candidates,omitempty"`
	// EnvRequired 为 true 表示 EnvFile 来自容器显式声明的 environment_file 标签，
	// 文件缺失时必须报错阻塞，绝不静默丢弃环境变量；为 false 时缺失跳过。
	EnvRequired bool `json:"env_required,omitempty"`
}

// SourceResponse 是线上结果。
type SourceResponse struct {
	ContentBase64 string `json:"content_base64,omitempty"`
	EnvBase64     string `json:"env_base64,omitempty"`
	// Error 是固定中文原因，**不含任何路径**。
	Error string `json:"error,omitempty"`
}

// RunComposeSource 是 hidden CLI 命令主体，返回进程退出码。
func RunComposeSource() int {
	raw, err := os.ReadFile(SourceRequestPath)
	if err != nil {
		return 3
	}
	var req SourceRequest
	if uerr := json.Unmarshal(raw, &req); uerr != nil {
		writeSourceResponse(SourceResponse{Error: "请求格式不正确"})
		return 2
	}

	resp := readSourceFile(req)
	writeSourceResponse(resp)
	if resp.Error != "" {
		return 2
	}
	return 0
}

// readSourceFile 在 /source 内安全读取配置及可选的环境变量文件。
func readSourceFile(req SourceRequest) SourceResponse {
	root, err := os.OpenRoot(SourceRoot)
	if err != nil {
		return SourceResponse{Error: "无法打开工作目录"}
	}
	defer func() { _ = root.Close() }()
	return readSourceFilesFromRoot(root, req)
}

// readSourceFilesFromRoot 在已打开的只读根目录下读取 compose 与可选 env 文件（便于单测直测）。
func readSourceFilesFromRoot(root *os.Root, req SourceRequest) SourceResponse {
	rel, perr := cleanPath(req.ConfigFile)
	if perr != nil || rel == "" {
		return SourceResponse{Error: "配置文件路径不合法"}
	}

	data, errText := readBoundedFile(root, rel, MaxSourceBytes, "编排文件", "1MB", sourceErrText)
	if errText != "" {
		return SourceResponse{Error: errText}
	}
	resp := SourceResponse{ContentBase64: base64.StdEncoding.EncodeToString(data)}

	if req.EnvRequired {
		if req.EnvFile == "" {
			return SourceResponse{Error: "环境变量文件路径不合法"}
		}
		envRel, eerr := cleanPath(req.EnvFile)
		if eerr != nil || envRel == "" {
			return SourceResponse{Error: "环境变量文件路径不合法"}
		}
		envData, envErr, missing := readOptionalBoundedFile(root, envRel, MaxEnvBytes)
		if missing {
			return SourceResponse{Error: "环境变量文件不存在"}
		}
		if envErr != "" {
			return SourceResponse{Error: envErr}
		}
		resp.EnvBase64 = base64.StdEncoding.EncodeToString(envData)
		return resp
	}

	candidates := req.EnvCandidates
	if len(candidates) == 0 && req.EnvFile != "" {
		candidates = []string{req.EnvFile}
	}
	for _, cand := range candidates {
		envRel, eerr := cleanPath(cand)
		if eerr != nil || envRel == "" {
			continue
		}
		envData, envErr, missing := readOptionalBoundedFile(root, envRel, MaxEnvBytes)
		if missing {
			continue
		}
		if envErr != "" {
			return SourceResponse{Error: envErr}
		}
		resp.EnvBase64 = base64.StdEncoding.EncodeToString(envData)
		break
	}
	return resp
}

// readBoundedFile 安全读取普通文件并校验上限。
func readBoundedFile(root *os.Root, rel string, limit int64, label, limitText string, errMapper func(error) string) ([]byte, string) {
	// 复用 volume 路径的安全打开：逐级 openat(O_NOFOLLOW) + O_NONBLOCK，
	// 同 fd fstat 保证读的对象就是校验的对象。
	f, info, oerr := safeOpenFile(root, rel, os.O_RDONLY)
	if oerr != nil {
		return nil, errMapper(oerr)
	}
	defer func() { _ = f.Close() }()

	if info.Size() > limit {
		return nil, label + "超过 " + limitText + " 上限"
	}
	// 多读 1 字节判定超限，避免 LimitReader 静默截断成半份文件。
	data, rerr := io.ReadAll(io.LimitReader(f, limit+1))
	if rerr != nil {
		return nil, "读取" + label + "失败"
	}
	if int64(len(data)) > limit {
		return nil, label + "超过 " + limitText + " 上限"
	}
	return data, ""
}

// readOptionalBoundedFile 读取环境变量文件；文件或中间目录不存在时返回 missing=true 交给调用方按 EnvRequired 判定。
func readOptionalBoundedFile(root *os.Root, rel string, limit int64) ([]byte, string, bool) {
	f, info, oerr := safeOpenFile(root, rel, os.O_RDONLY)
	if oerr != nil {
		if errors.Is(oerr, os.ErrNotExist) || errors.Is(oerr, syscall.ENOTDIR) {
			return nil, "", true
		}
		return nil, envSourceErrText(oerr), false
	}
	defer func() { _ = f.Close() }()

	if info.Size() > limit {
		return nil, "环境变量文件超过 256KB 上限", false
	}
	data, rerr := io.ReadAll(io.LimitReader(f, limit+1))
	if rerr != nil {
		return nil, "读取环境变量文件失败", false
	}
	if int64(len(data)) > limit {
		return nil, "环境变量文件超过 256KB 上限", false
	}
	return data, "", false
}

// envSourceErrText 把环境变量文件打开错误映射成固定中文（不含任何路径）。
func envSourceErrText(err error) string {
	switch {
	case errors.Is(err, ErrSymlink):
		return "环境变量文件是符号链接，拒绝读取"
	case errors.Is(err, ErrHardlink):
		return "环境变量文件存在多个硬链接，拒绝读取"
	case errors.Is(err, ErrNotRegular):
		return "环境变量文件不是普通文件，拒绝读取"
	case errors.Is(err, os.ErrNotExist):
		return "环境变量文件不存在"
	case errors.Is(err, os.ErrPermission):
		return "权限不足，无法读取环境变量文件"
	}
	return "读取环境变量文件失败"
}

// sourceErrText 把内部错误映射成固定中文（不含路径）。
func sourceErrText(err error) string {
	switch {
	case errors.Is(err, ErrSymlink):
		return "配置文件是符号链接，拒绝读取"
	case errors.Is(err, ErrHardlink):
		return "配置文件存在多个硬链接，拒绝读取"
	case errors.Is(err, ErrNotRegular):
		return "配置文件不是普通文件，拒绝读取"
	case errors.Is(err, os.ErrNotExist):
		return "配置文件不存在"
	// 权限必须单独成一条：help 容器以 root 运行但 CapDrop ALL，
	// 没有 DAC_OVERRIDE，因此 0600/0700 的卷或文件**会**读失败。
	// 归到"读取配置文件失败"会让用户以为是我们坏了，
	// 而实际原因是他该调整文件权限（我们绝不擅自 chmod/chown）。
	case errors.Is(err, os.ErrPermission):
		return "权限不足，无法读取配置文件"
	}
	return "读取配置文件失败"
}

// writeSourceResponse 写结果文件（尽力而为）。
func writeSourceResponse(resp SourceResponse) {
	data, err := json.Marshal(resp)
	if err != nil {
		return
	}
	_ = os.WriteFile(SourceResponsePath, data, 0o600)
}
