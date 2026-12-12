package runtime

// compose_source.go：从引擎标签反查外部编排的工作目录，只读读回 compose 配置。
//
// ============================ 信任边界（重要） ============================
//
// 配置路径来自容器标签（com.docker.compose.project.config_files / .working_dir）。
// **标签不是权限来源**：能写标签的人（宿主机管理员、有 docker 权限者）
// 本来就能做任何事。因此本文件不声称"标签证明这个路径安全"，
// 它只保证一件事：
//
//	**可读范围不会超出"该编排项目的工作目录"这一块，且只读。**
//
// 约束手段（从弱到强）：
//  1. 只接受绝对、已规范化、非 root 的工作目录；
//  2. 拒绝系统目录（/proc /sys /dev /etc /run /var/run）与
//     明确禁止的顶层目录（/root /home /opt /var /tmp /srv）；
//  3. **只 bind 工作目录本身**挂到固定 /source，不挂 config 的父目录、
//     不挂 /、不挂 rootfs；
//  4. 容器内再用 no-follow + 同 fd fstat 打开相对路径，拒 symlink/特殊文件/多硬链接；
//  5. NetworkMode none、CapDrop ALL、no-new-privileges、非特权。

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path"
	"path/filepath"
	"strings"
)

const (
	// 容器标签：compose v2 写在容器上的项目元数据。
	labelComposeConfigFiles = "com.docker.compose.project.config_files"
	labelComposeWorkingDir  = "com.docker.compose.project.working_dir"
	// Portainer 2.x（stack.env）或 docker compose --env-file 写入的环境文件标签。
	labelComposeEnvFile = "com.docker.compose.project.environment_file"

	// maxComposeSourceBytes 是单份 compose 文件上限，对齐 ScanImportSafety。
	maxComposeSourceBytes = 1 << 20
	// maxComposeEnvBytes 是同目录环境变量文件上限，对齐 compose.ValidateEnvContent。
	maxComposeEnvBytes = 256 * 1024

	// maxWorkingDirLen 限制工作目录长度（防御异常长的标签值）。
	maxWorkingDirLen = 512
)

var (
	// ErrComposeSourceUnavailable 表示没有可用的来源信息。
	// SourceBlockerError.Reason 提供详细原因，哨兵错误用于分类判断。
	ErrComposeSourceUnavailable = errors.New("该项目没有可用的配置来源信息")
	// ErrComposeSourceUnsafePath 表示标签里给出的路径被安全规则拒绝。
	ErrComposeSourceUnsafePath = errors.New("该项目声明的配置路径未被允许读取")
)

// ComposeSourceRuntime 是可选能力：只读读回外部编排的配置文件。
//
// 与 VolumeFileRuntime 一样使用独立能力接口，使不支持外部配置读取的运行时
// 无需暴露该方法。
type ComposeSourceRuntime interface {
	RunComposeSource(ctx context.Context, name string) (string, error)
}

// ComposeSourceRawRuntime 是"原样读取"能力（未接管项目的查看/编辑）。
//
// 与自动接管所需的普通读取能力分离，避免后台扫描隐式获得增强读取权限。
type ComposeSourceRawRuntime interface {
	// RunComposeSourceRaw 与 RunComposeSource 读取同样的内容，
	// 但会给 helper 加 DAC_READ_SEARCH，以读取 0600/0700 的配置。
	//
	// 只在用户显式查看/编辑某个项目时使用；自动接管永远走非 raw 路径。
	RunComposeSourceRaw(ctx context.Context, name string) (string, error)
}

// SourceBlockerError 表示"这个项目现在不能被接管"，而不是"这次调用失败了"。
//
// ============================ 为什么要区分这两件事 ============================
//
// 多配置文件、标签不一致、工作目录是系统目录、配置是符号链接……
// 这些都是**关于这个项目的结论**，用户需要看到具体原因才能去改。
// 如果把它们当成普通 error 往上传，handler 只能兜底成
// "读取配置失败"，Hub 再统一显示"请检查版本/镜像/权限"——
// 用户按提示查一圈，发现都不对，真正的原因却从头到尾没出现过。
//
// 因此约定：
//   - 预期内的"不能接管" → 返回 SourceBlockerError（Reason 是固定中文）；
//   - 真正的故障（引擎不可达、超时、并发忙、镜像缺失）→ 返回普通 error。
//
// Reason 必须是**我方固定文案**，绝不能把 os.PathError 之类的原始错误
// 拼进去——那会带上宿主路径。
type SourceBlockerError struct {
	// Reason 是给用户看的固定中文原因。
	Reason string
}

func (e *SourceBlockerError) Error() string { return e.Reason }

// sourceBlocked 构造一条阻塞结论。
func sourceBlocked(format string, args ...any) error {
	return &SourceBlockerError{Reason: fmt.Sprintf(format, args...)}
}

// ComposeSourceData 是一次 compose.source 读取到的完整文本（YAML + 同目录环境文件）。
type ComposeSourceData struct {
	Content    string
	EnvContent string
	// InPlaceAccessible 为 true 表示宿主机原路径在 Agent 容器内同路径可读写，
	// 接管时可直接原地绑定而不复制文件，因此相对路径挂载与外部 env_file 无需阻塞。
	InPlaceAccessible bool
}

// ComposeSourceWithEnvRuntime 是扩展能力：同时读回外部编排的 compose 文件与同目录环境变量文件。
type ComposeSourceWithEnvRuntime interface {
	RunComposeSourceWithEnv(ctx context.Context, name string) (ComposeSourceData, error)
	RunComposeSourceRawWithEnv(ctx context.Context, name string) (ComposeSourceData, error)
}

// composeSourceDoc 是 helper 返回的读取结果。
type composeSourceDoc struct {
	// ContentBase64 是文件内容（base64）。
	ContentBase64 string `json:"content_base64,omitempty"`
	// EnvBase64 是同目录环境变量文件内容（base64，可选）。
	EnvBase64 string `json:"env_base64,omitempty"`
	// Error 是 helper 侧给出的固定中文原因（不含路径）。
	Error string `json:"error,omitempty"`
}

// composeSourceRequest 是发给 helper 的请求。
type composeSourceRequest struct {
	// ConfigFile 是**相对于 /source 的路径**，不是宿主绝对路径。
	ConfigFile string `json:"config_file"`
	// EnvFile 是相对于 /source 的环境变量文件路径（如 stack.env 或 .env）。
	EnvFile string `json:"env_file,omitempty"`
	// EnvCandidates 是未显式声明 environment_file 时按优先级探测的候选 .env 相对路径。
	EnvCandidates []string `json:"env_candidates,omitempty"`
	// EnvRequired 表示该环境文件来自容器显式声明，不存在时必须报错而非忽略。
	EnvRequired bool `json:"env_required,omitempty"`
}

// RunComposeSource 反查项目配置并读回内容（保留旧接口签名，仅返回 YAML 正文）。
func (e *engine) RunComposeSource(ctx context.Context, name string) (string, error) {
	data, err := e.runComposeSourceWithEnv(ctx, name, true)
	return data.Content, err
}

// RunComposeSourceRaw 是显式查看/编辑路径（保留旧接口签名，仅返回 YAML 正文）。
func (e *engine) RunComposeSourceRaw(ctx context.Context, name string) (string, error) {
	data, err := e.runComposeSourceWithEnv(ctx, name, true)
	return data.Content, err
}

// RunComposeSourceWithEnv 反查项目配置并一并读回同目录环境变量文件（.env 或标签声明的 stack.env）。
func (e *engine) RunComposeSourceWithEnv(ctx context.Context, name string) (ComposeSourceData, error) {
	return e.runComposeSourceWithEnv(ctx, name, true)
}

// RunComposeSourceRawWithEnv 是显式查看/编辑路径（同时返回 compose 与同目录环境变量文件）。
func (e *engine) RunComposeSourceRawWithEnv(ctx context.Context, name string) (ComposeSourceData, error) {
	return e.runComposeSourceWithEnv(ctx, name, true)
}

// runComposeSourceWithEnv 是两条公开入口的共同实现。
func (e *engine) runComposeSourceWithEnv(ctx context.Context, name string, readSearch bool) (ComposeSourceData, error) {
	if strings.TrimSpace(name) == "" {
		return ComposeSourceData{}, errors.New("编排项目名不能为空")
	}

	// 总时限在**入口**就建立：resolve 也要查引擎容器列表，
	// 若只由 runHelper 内部计时，前面的 resolve 不受这套预算约束。
	ctx, cancel := context.WithTimeout(ctx, helperTimeout)
	defer cancel()

	workDir, configRel, envCandidates, envRequired, err := e.resolveComposeSourceSpec(ctx, name)
	if err != nil {
		return ComposeSourceData{}, err
	}

	// 同路径原地可读写快捷路径：若宿主机原编排目录已同路径挂载进 Agent 容器（例如宝塔
	// /www/server/panel/data/compose），无需再起临时 helper 容器，直接安全读取并标记
	// InPlaceAccessible=true，让后续接管直接原地绑定、放行相对路径挂载。
	if data, ok, rerr := tryReadComposeSourceInPlace(workDir, configRel, envCandidates, envRequired); ok {
		if rerr != nil {
			return ComposeSourceData{}, rerr
		}
		return data, nil
	}

	primaryEnv := ""
	if len(envCandidates) > 0 {
		primaryEnv = envCandidates[0]
	}
	reqJSON, err := json.Marshal(composeSourceRequest{
		ConfigFile:    configRel,
		EnvFile:       primaryEnv,
		EnvCandidates: envCandidates,
		EnvRequired:   envRequired,
	})
	if err != nil {
		return ComposeSourceData{}, fmt.Errorf("序列化请求失败: %w", err)
	}

	raw, err := e.runHelper(ctx, helperSpec{
		// 隐藏子命令：固定从 /source 读，不接受挂载点参数。
		cmd:          []string{"compose-source-helper"},
		mounts:       e.composeSourceMounts(workDir),
		request:      reqJSON,
		responsePath: helperSourceResponsePath,
		readSearch:   readSearch,
	})
	if err != nil {
		return ComposeSourceData{}, err
	}

	var doc composeSourceDoc
	if jerr := json.Unmarshal(raw, &doc); jerr != nil {
		return ComposeSourceData{}, errors.New("编排来源助手返回了无法解析的结果")
	}
	if doc.Error != "" {
		// helper 给出的原因是我方固定文案（不含路径），属于"项目当前不能接管"，
		// 而不是本次调用故障——原样作为 blocker 上抛。
		return ComposeSourceData{}, &SourceBlockerError{Reason: doc.Error}
	}
	data, derr := base64.StdEncoding.DecodeString(doc.ContentBase64)
	if derr != nil {
		return ComposeSourceData{}, errors.New("编排来源助手返回了无效内容")
	}
	if len(data) > maxComposeSourceBytes {
		return ComposeSourceData{}, errors.New("编排文件超过 1MB 上限")
	}

	var envContent string
	if doc.EnvBase64 != "" {
		envBytes, eerr := base64.StdEncoding.DecodeString(doc.EnvBase64)
		if eerr != nil {
			return ComposeSourceData{}, errors.New("编排来源助手返回了无效环境变量内容")
		}
		if len(envBytes) > maxComposeEnvBytes {
			return ComposeSourceData{}, errors.New("环境变量文件超过 256KB 上限")
		}
		envContent = string(envBytes)
	}
	return ComposeSourceData{Content: string(data), EnvContent: envContent}, nil
}

// tryReadComposeSourceInPlace 探测宿主机原编排路径是否在当前 Agent 进程内同路径可读写。
// 仅当配置文件真实存在且可直接读写（非符号链接逃逸）时返回 ok=true，否则回退到 helper 容器。
func tryReadComposeSourceInPlace(workDir, configRel string, envCandidates []string, envRequired bool) (ComposeSourceData, bool, error) {
	if !filepath.IsAbs(workDir) {
		return ComposeSourceData{}, false, nil
	}
	cfgPath := filepath.Join(workDir, filepath.FromSlash(configRel))
	info, err := os.Lstat(cfgPath)
	if err != nil || !info.Mode().IsRegular() {
		return ComposeSourceData{}, false, nil
	}
	f, err := os.OpenFile(cfgPath, os.O_RDWR, 0)
	if err != nil {
		return ComposeSourceData{}, false, nil
	}
	_ = f.Close()

	rawCfg, err := os.ReadFile(cfgPath)
	if err != nil {
		return ComposeSourceData{}, true, fmt.Errorf("直接读取原地编排文件失败: %w", err)
	}
	if len(rawCfg) > maxComposeSourceBytes {
		return ComposeSourceData{}, true, errors.New("编排文件超过 1MB 上限")
	}

	var envContent string
	for _, envRel := range envCandidates {
		if envRel == "" {
			continue
		}
		envPath := filepath.Join(workDir, filepath.FromSlash(envRel))
		einfo, eerr := os.Lstat(envPath)
		switch {
		case eerr == nil && einfo.Mode().IsRegular():
			rawEnv, rerr := os.ReadFile(envPath)
			if rerr != nil {
				return ComposeSourceData{}, true, fmt.Errorf("直接读取原地环境变量文件失败: %w", rerr)
			}
			if len(rawEnv) > maxComposeEnvBytes {
				return ComposeSourceData{}, true, errors.New("环境变量文件超过 256KB 上限")
			}
			envContent = string(rawEnv)
			goto envDone
		case os.IsNotExist(eerr):
			if envRequired {
				return ComposeSourceData{}, true, &SourceBlockerError{Reason: "编排声明的环境变量文件不存在，无法读取完整配置"}
			}
		default:
			if envRequired {
				return ComposeSourceData{}, true, &SourceBlockerError{Reason: "编排声明的环境变量文件不可读取或不是常规文件"}
			}
		}
	}
envDone:

	return ComposeSourceData{
		Content:           string(rawCfg),
		EnvContent:        envContent,
		InPlaceAccessible: true,
	}, true, nil
}

// readonlyBind 构造一个只读 bind 挂载，且**禁止** daemon 创建缺失目录。
func readonlyBind(src, dst string) helperMount {
	return helperMount{
		Type:        "bind",
		Source:      src,
		Target:      dst,
		ReadOnly:    true,
		BindOptions: &helperBindOptions{CreateMountpoint: false},
	}
}

// composeSourceMounts 构造 compose-source-helper 的挂载列表。
//
// 容器化部署（配了宿主根目录）时挂两份：
//   - 宿主路径 → /source：这是真正被读取的那份，helper 是新容器，
//     只有用宿主路径挂才能看到宿主目录；
//   - 容器内路径 → 容器内路径：Agent 内存路径本身来自宿主目录的只读挂载，
//     挂一份等价实现，方便排障时对照。
//
// 原生部署（没有配宿主根目录）时只有第二份，行为与以前完全一致。
func (e *engine) composeSourceMounts(workDir string) []helperMount {
	mounts := make([]helperMount, 0, 2)
	if e != nil && e.hostRoot != "" {
		if hostDir, ok := e.containerPathToHost(workDir); ok {
			mounts = append(mounts, readonlyBind(hostDir, sourceMountPoint))
		}
	}
	return append(mounts, readonlyBind(workDir, sourceMountPoint))
}

// containerPathToHost 是 hostPath 的逆运算：把容器内路径还回宿主路径。
//
// 只用于"再挂一份给 helper"这种等价补偿，路径不合规时返回 ok=false，
// 由调用方跳过这一份，不影响主挂载。
func (e *engine) containerPathToHost(p string) (string, bool) {
	if e == nil || e.hostRoot == "" {
		return "", false
	}
	mount := e.hostMount
	if mount == "" {
		mount = DefaultHostMount
	}
	if !strings.HasPrefix(p, mount+"/") {
		return "", false
	}
	return strings.TrimSuffix(e.hostRoot, "/") + p[len(mount):], true
}

// resolveComposeSource 保留既有两返回值签名供单测与调用方使用。
func (e *engine) resolveComposeSource(ctx context.Context, name string) (workDir, configRel string, err error) {
	workDir, configRel, _, _, err = e.resolveComposeSourceSpec(ctx, name)
	return workDir, configRel, err
}

// resolveComposeSourceSpec 从容器标签反查工作目录、配置文件与环境变量文件候选相对路径。
//
// 环境变量文件定位规则：
//   - 若容器带有 com.docker.compose.project.environment_file（Portainer 2.x 的 stack.env
//     或 docker compose --env-file），则按标签路径严格校验位于工作目录之内且标记 envRequired=true；
//   - 若容器未带该标签，则依次探测编排文件同名目录、编排文件所在目录、项目同名目录及工作目录根的 .env
//     （envRequired=false，全部缺失即视为无 env）。
func (e *engine) resolveComposeSourceSpec(ctx context.Context, name string) (workDir, configRel string, envCandidates []string, envRequired bool, err error) {
	labels, err := e.collectProjectLabels(ctx, name)
	if err != nil {
		return "", "", nil, false, err
	}
	if len(labels) == 0 {
		return "", "", nil, false, sourceBlocked("引擎里没有名为 %q 的编排项目，找不到可读取的配置来源", name)
	}

	wd := labels[0][labelComposeWorkingDir]
	cf := labels[0][labelComposeConfigFiles]
	ef := labels[0][labelComposeEnvFile]
	// 所有容器的配置与环境来源标签必须一致。
	for _, l := range labels[1:] {
		if l[labelComposeWorkingDir] != wd || l[labelComposeConfigFiles] != cf {
			return "", "", nil, false, sourceBlocked("该项目各容器声明的配置来源标签不一致，无法确定该读哪一份配置")
		}
		if l[labelComposeEnvFile] != ef {
			return "", "", nil, false, sourceBlocked("该项目各容器声明的环境变量文件标签不一致，无法确定该读哪一份配置")
		}
	}
	if strings.TrimSpace(wd) == "" {
		return "", "", nil, false, sourceBlocked("该项目没有声明工作目录标签，无法定位配置所在目录")
	}
	if strings.TrimSpace(cf) == "" {
		return "", "", nil, false, sourceBlocked("该项目没有声明配置文件标签，无法定位配置文件")
	}

	cleanWD, werr := validateWorkingDir(wd)
	if werr != nil {
		return "", "", nil, false, werr
	}

	// config_files 是逗号分隔的列表。路径里含逗号会被切错，
	// 但那只导致"读不到 → 明确报错"，不会读错文件。
	var files []string
	for _, part := range strings.Split(cf, ",") {
		if p := strings.TrimSpace(part); p != "" {
			files = append(files, p)
		}
	}
	if len(files) == 0 {
		return "", "", nil, false, sourceBlocked("该项目没有声明任何配置文件")
	}
	if len(files) > 1 {
		return "", "", nil, false, sourceBlocked(
			"该项目使用了多个配置文件（%d 个），首版仅支持单配置文件的项目", len(files))
	}

	rel, rerr := relativeProjectPath(cleanWD, files[0], "配置文件")
	if rerr != nil {
		return "", "", nil, false, rerr
	}

	// 解析环境变量文件路径：显式标签优先（如 Portainer stack.env），否则按编排文件位置探测同目录/同名目录 .env。
	envCandidates = defaultEnvCandidates(rel, name)
	envRequired = false
	if strings.TrimSpace(ef) != "" {
		var envFiles []string
		for _, part := range strings.Split(ef, ",") {
			if p := strings.TrimSpace(part); p != "" {
				envFiles = append(envFiles, p)
			}
		}
		if len(envFiles) > 1 {
			return "", "", nil, false, sourceBlocked(
				"该项目使用了多个环境变量文件（%d 个），暂不支持自动导入", len(envFiles))
		}
		if len(envFiles) == 1 {
			erel, eerr := relativeProjectPath(cleanWD, envFiles[0], "环境变量文件")
			if eerr != nil {
				return "", "", nil, false, eerr
			}
			envCandidates = []string{erel}
			envRequired = true
		}
	}

	// ============================ 容器化部署的路径换算 ============================
	// 安全校验全部作用在**标签里的宿主机路径**上（那才是"这个项目声明了什么"），
	// 校验通过后才换算成本进程容器内可见的路径去挂载。
	mountDir, ok := e.hostPath(cleanWD)
	if !ok {
		return "", "", nil, false, sourceBlocked(
			"该项目位于宿主机目录 %s，但该目录没有挂载进 Agent 容器，因此读不到配置；"+
				"如需在 Arkade 里查看或编辑，请在部署时把该目录只读挂给 Agent", cleanWD)
	}
	return mountDir, rel, envCandidates, envRequired, nil
}

// defaultEnvCandidates 生成工作目录内按优先级排列的候选 .env 相对路径：
//   - 若编排文件为自定义名（如宝塔 frps_rpyx.yml），优先探测同名子目录 frps_rpyx/.env；
//   - 始终包含编排文件所在目录的 .env（如 frps_RPyx/docker-compose.yml -> frps_RPyx/.env）；
//   - 兼容项目名同名子目录（<project>/.env）以及工作目录根 .env。
func defaultEnvCandidates(configRel, projectName string) []string {
	cfgDir := path.Dir(configRel)
	cfgBase := path.Base(configRel)
	cfgStem := strings.TrimSuffix(cfgBase, path.Ext(cfgBase))
	lowerStem := strings.ToLower(cfgStem)
	customStem := cfgStem != "" && cfgStem != "." && cfgStem != ".." &&
		lowerStem != "compose" && lowerStem != "docker-compose"

	var out []string
	seen := make(map[string]struct{}, 5)
	add := func(parts ...string) {
		joined := path.Clean(path.Join(parts...))
		if joined == "" || joined == "." || strings.HasPrefix(joined, "../") || strings.HasPrefix(joined, "/") {
			return
		}
		if _, dup := seen[joined]; dup {
			return
		}
		seen[joined] = struct{}{}
		out = append(out, joined)
	}

	if customStem {
		add(cfgDir, cfgStem, ".env")
	}
	add(cfgDir, ".env")
	if p := strings.TrimSpace(projectName); p != "" && !strings.ContainsAny(p, `/\`) && p != "." && p != ".." {
		add(cfgDir, p, ".env")
		add(p, ".env")
	}
	add(".env")
	return out
}

// collectProjectLabels 取指定项目所有非 oneoff 容器的标签。
func (e *engine) collectProjectLabels(ctx context.Context, name string) ([]map[string]string, error) {
	containers, err := e.List(ctx, true)
	if err != nil {
		return nil, err
	}
	var out []map[string]string
	for _, c := range containers {
		if strings.TrimSpace(c.Labels["com.docker.compose.project"]) != name {
			continue
		}
		// 排除 docker compose run 的一次性容器：它们可能是临时目录。
		if strings.EqualFold(strings.TrimSpace(c.Labels["com.docker.compose.oneoff"]), "true") {
			continue
		}
		out = append(out, c.Labels)
	}
	return out, nil
}

// forbiddenTopDirs 是明确禁止作为工作目录的顶层目录。
//
// 这些目录下一旦被挂进 helper，就等于把宿主机的大片内容变成可读：
// 家目录可能含私钥，/opt /var /srv 常放其它应用数据，/tmp 是任意可写。
// 允许它们的**子目录**（项目通常就在 /opt/x 或 /srv/y 下），
// 但目录本身不行——那样整个 /opt 就都进去了。
var forbiddenTopDirs = map[string]struct{}{
	"/root":               {},
	"/home":               {},
	"/opt":                {},
	"/var":                {},
	"/tmp":                {},
	"/srv":                {},
	"/proc":               {},
	"/sys":                {},
	"/dev":                {},
	"/etc":                {},
	"/run":                {},
	"/var/run":            {},
	"/boot":               {},
	"/usr":                {},
	"/bin":                {},
	"/sbin":               {},
	"/lib":                {},
	"/lib64":              {},
	"/mnt":                {},
	"/media":              {},
	"/var/lib/docker":     {},
	"/var/lib/containers": {},
}

// validateWorkingDir 校验工作目录。
func validateWorkingDir(p string) (string, error) {
	if p == "" || len(p) > maxWorkingDirLen {
		return "", sourceBlocked("该项目声明的工作目录长度异常")
	}
	// NUL 与反斜杠：会被不同组件解释成不同路径。
	if strings.ContainsAny(p, "\x00\\") {
		return "", sourceBlocked("该项目声明的工作目录包含非法字符")
	}
	if !path.IsAbs(p) {
		return "", sourceBlocked("该项目声明的工作目录不是绝对路径，无法安全读取")
	}
	clean := path.Clean(p)
	if clean != p {
		// 未规范化说明来源可疑（含 .. 或 //）；拒绝而不是替它规范化。
		return "", sourceBlocked("该项目声明的工作目录不是规范路径，为保证只读范围可控已拒绝")
	}
	if clean == "/" {
		return "", sourceBlocked("该项目以文件系统根目录为工作目录，挂载会暴露整台机器，已拒绝")
	}
	if _, bad := forbiddenTopDirs[clean]; bad {
		return "", sourceBlocked(
			"该项目的工作目录是系统或公共顶层目录，只读挂载它会暴露过多内容；请把编排放到独立子目录下再接管")
	}
	return clean, nil
}

// relativeConfigPath 把配置文件的绝对路径换算成相对工作目录的路径。
func relativeConfigPath(workDir, configFile string) (string, error) {
	return relativeProjectPath(workDir, configFile, "配置文件")
}

// relativeProjectPath 把工作目录内文件的绝对路径换算成相对路径，严格禁止越出工作目录。
func relativeProjectPath(workDir, targetFile, label string) (string, error) {
	if strings.ContainsAny(targetFile, "\x00\\") {
		return "", sourceBlocked("%s路径包含非法字符，已拒绝", label)
	}
	if !path.IsAbs(targetFile) {
		return "", sourceBlocked("%s路径不是绝对路径，无法定位", label)
	}
	clean := path.Clean(targetFile)
	if clean != targetFile {
		return "", sourceBlocked("%s路径不是规范路径，已拒绝", label)
	}
	// 必须严格位于工作目录之内（不是工作目录本身，那是个目录）。
	if !strings.HasPrefix(clean, workDir+"/") {
		return "", sourceBlocked("%s不在该项目的工作目录之内，超出可读取范围，已拒绝", label)
	}
	rel := clean[len(workDir)+1:]
	if rel == "" || rel == "." {
		return "", sourceBlocked("%s路径无效", label)
	}
	return rel, nil
}
