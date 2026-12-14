package compose

// profiles.go 负责 Docker Compose profiles 的解析、校验、上下文透传与失败诊断。
//
// 设计原则：
//   - 与 Docker Compose 原生语义完全一致：既支持 .env 中的 COMPOSE_PROFILES，
//     也支持本次操作显式传入的 --profile（两者叠加生效）；
//   - 所有对外返回的诊断文案都不回显 .env 变量值或配置正文，只引用 profile 名，
//     属于可安全透传给 Web 与 MCP 客户端的 SafeError。

import (
	"context"
	"fmt"
	"os"
	"sort"
	"strings"

	"gopkg.in/yaml.v3"
)

// ProfileAnalysis 描述一份 compose.yml 中服务的 profiles 声明分布。
type ProfileAnalysis struct {
	// ServiceCount 是声明的服务总数。
	ServiceCount int
	// DefaultServices 是未声明 profiles、默认会启动的服务名列表（已排序）。
	DefaultServices []string
	// DeclaredProfiles 是所有服务声明过的 profile 名称集合（去重、升序）。
	DeclaredProfiles []string
	// ProfiledServices 记录每个 profile 关联的服务名列表。
	ProfiledServices map[string][]string
	// AllServicesProfiled 表示存在服务且所有服务都声明了 profiles（无默认服务）。
	AllServicesProfiled bool
}

type composeProfilesKey struct{}

// WithComposeProfiles 将本次操作显式启用的 profiles 注入上下文。
// 这样 run / runStream / probe / checkConfig 等统一在 runnerFor 读取，
// 不需要破坏既有 Manager 方法签名。
func WithComposeProfiles(ctx context.Context, profiles []string) context.Context {
	if len(profiles) == 0 {
		return ctx
	}
	copied := append([]string(nil), profiles...)
	return context.WithValue(ctx, composeProfilesKey{}, copied)
}

// composeProfilesFrom 从上下文提取本次操作显式指定的 profiles。
func composeProfilesFrom(ctx context.Context) []string {
	if ctx == nil {
		return nil
	}
	v, _ := ctx.Value(composeProfilesKey{}).([]string)
	return v
}

// ValidateProfileName 校验单个用户传入的 profile 名。
// 禁止以 "-" 开头，避免被 docker compose 误当成命令行选项。
func ValidateProfileName(name string) error {
	s := strings.TrimSpace(name)
	if s == "" || len(s) > 64 {
		return fmt.Errorf("profile 名称长度必须在 1 到 64 个字符之间")
	}
	for i, r := range s {
		isAlnum := (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9')
		if i == 0 && !isAlnum {
			return fmt.Errorf("profile 名称必须以字母或数字开头: %q", name)
		}
		if !isAlnum && r != '_' && r != '-' && r != '.' {
			return fmt.Errorf("profile 名称包含非法字符: %q", name)
		}
	}
	return nil
}

// NormalizeProfiles 校验、去重并排序 profile 名称列表。
func NormalizeProfiles(in []string) ([]string, error) {
	if len(in) == 0 {
		return nil, nil
	}
	seen := make(map[string]struct{}, len(in))
	out := make([]string, 0, len(in))
	for _, raw := range in {
		s := strings.TrimSpace(raw)
		if s == "" {
			continue
		}
		if err := ValidateProfileName(s); err != nil {
			return nil, err
		}
		if _, dup := seen[s]; dup {
			continue
		}
		seen[s] = struct{}{}
		out = append(out, s)
	}
	sort.Strings(out)
	return out, nil
}

// InspectComposeProfiles 解析 compose.yml 中各服务的 profiles 配置。
// 解析失败时静默返回零值，由后续 compose config 校验负责报语法错。
func InspectComposeProfiles(content string) ProfileAnalysis {
	var root yaml.Node
	if err := yaml.Unmarshal([]byte(content), &root); err != nil {
		return ProfileAnalysis{}
	}
	if root.Kind != yaml.DocumentNode || len(root.Content) == 0 {
		return ProfileAnalysis{}
	}
	doc := root.Content[0]
	if doc.Kind != yaml.MappingNode {
		return ProfileAnalysis{}
	}

	var servicesNode *yaml.Node
	for i := 0; i+1 < len(doc.Content); i += 2 {
		if doc.Content[i].Kind == yaml.ScalarNode && doc.Content[i].Value == "services" {
			servicesNode = doc.Content[i+1]
			break
		}
	}
	if servicesNode == nil || servicesNode.Kind != yaml.MappingNode {
		return ProfileAnalysis{}
	}

	analysis := ProfileAnalysis{
		ProfiledServices: make(map[string][]string),
	}
	profileSet := make(map[string]struct{})

	for i := 0; i+1 < len(servicesNode.Content); i += 2 {
		svcKey := servicesNode.Content[i]
		svcVal := servicesNode.Content[i+1]
		if svcKey.Kind != yaml.ScalarNode {
			continue
		}
		svcName := strings.TrimSpace(svcKey.Value)
		if svcName == "" {
			continue
		}
		analysis.ServiceCount++

		profiles := extractServiceProfiles(svcVal)
		if len(profiles) == 0 {
			analysis.DefaultServices = append(analysis.DefaultServices, svcName)
			continue
		}
		for _, p := range profiles {
			profileSet[p] = struct{}{}
			analysis.ProfiledServices[p] = append(analysis.ProfiledServices[p], svcName)
		}
	}

	sort.Strings(analysis.DefaultServices)
	for p := range profileSet {
		analysis.DeclaredProfiles = append(analysis.DeclaredProfiles, p)
		sort.Strings(analysis.ProfiledServices[p])
	}
	sort.Strings(analysis.DeclaredProfiles)
	analysis.AllServicesProfiled = analysis.ServiceCount > 0 && len(analysis.DefaultServices) == 0 && len(analysis.DeclaredProfiles) > 0
	return analysis
}

// extractServiceProfiles 提取单个服务节点下的 profiles 列表。
func extractServiceProfiles(svcNode *yaml.Node) []string {
	if svcNode == nil || svcNode.Kind != yaml.MappingNode {
		return nil
	}
	for i := 0; i+1 < len(svcNode.Content); i += 2 {
		if svcNode.Content[i].Kind != yaml.ScalarNode || svcNode.Content[i].Value != "profiles" {
			continue
		}
		val := svcNode.Content[i+1]
		var out []string
		switch val.Kind {
		case yaml.SequenceNode:
			for _, item := range val.Content {
				if item.Kind == yaml.ScalarNode {
					if s := strings.TrimSpace(item.Value); s != "" {
						out = append(out, s)
					}
				}
			}
		case yaml.ScalarNode:
			if s := strings.TrimSpace(val.Value); s != "" {
				out = append(out, s)
			}
		}
		return out
	}
	return nil
}

// ParseComposeProfilesEnv 从 .env 内容提取 COMPOSE_PROFILES（逗号分隔，去重排序）。
func ParseComposeProfilesEnv(envContent string) []string {
	envMap := ParseEnvMap(envContent)
	raw, ok := envMap["COMPOSE_PROFILES"]
	if !ok {
		return nil
	}
	return splitComposeProfilesCSV(raw)
}

func splitComposeProfilesCSV(raw string) []string {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return nil
	}
	seen := make(map[string]struct{})
	var out []string
	for _, part := range strings.Split(raw, ",") {
		p := strings.TrimSpace(part)
		if p == "" {
			continue
		}
		if _, dup := seen[p]; dup {
			continue
		}
		seen[p] = struct{}{}
		out = append(out, p)
	}
	sort.Strings(out)
	return out
}

// EffectiveProfiles 合并本次显式指定的 profiles 与 .env 中的 COMPOSE_PROFILES。
func EffectiveProfiles(explicit []string, envContent string) []string {
	seen := make(map[string]struct{})
	var out []string
	add := func(list []string) {
		for _, p := range list {
			p = strings.TrimSpace(p)
			if p == "" {
				continue
			}
			if _, dup := seen[p]; dup {
				continue
			}
			seen[p] = struct{}{}
			out = append(out, p)
		}
	}
	add(explicit)
	add(ParseComposeProfilesEnv(envContent))
	sort.Strings(out)
	return out
}

// CheckUpProfiles 在执行 compose up 前检测是否存在"所有服务带 profiles 但未选中任何服务"的情况。
// 返回的错误始终是 SafeError，便于 Web 与 MCP 直接向用户展示明确指引。
func CheckUpProfiles(content, envContent string, explicit []string) error {
	analysis := InspectComposeProfiles(content)
	if !analysis.AllServicesProfiled {
		return nil
	}
	active := EffectiveProfiles(explicit, envContent)
	available := strings.Join(analysis.DeclaredProfiles, ", ")
	if len(active) == 0 {
		return safeErr(
			"编排中的所有服务均设置了 profiles（可选：%s），当前未启用任何 profile，未启动任何服务；请通过 profiles 参数或在 .env 中设置 COMPOSE_PROFILES=%s 后重新部署",
			available, analysis.DeclaredProfiles[0],
		)
	}
	for _, p := range active {
		if p == "*" {
			return nil
		}
		if len(analysis.ProfiledServices[p]) > 0 {
			return nil
		}
	}
	return safeErr(
		"当前启用的 profile（%s）未匹配编排中的任何服务（可选：%s），未启动任何服务；请调整 profiles 参数或 .env 中的 COMPOSE_PROFILES",
		strings.Join(active, ", "), available,
	)
}

// TranslateUpFailure 当 docker compose up 返回非 0 时，识别典型的 profiles 未选中错误并转为明确 SafeError。
func TranslateUpFailure(output, content, envContent string, explicit []string) error {
	if err := CheckUpProfiles(content, envContent, explicit); err != nil {
		return err
	}
	low := strings.ToLower(output)
	if strings.Contains(low, "no service selected") {
		analysis := InspectComposeProfiles(content)
		if len(analysis.DeclaredProfiles) > 0 {
			return safeErr(
				"未选中任何可启动的服务（该编排声明了 profiles：%s）；请通过 profiles 参数或在 .env 中设置 COMPOSE_PROFILES 后重试",
				strings.Join(analysis.DeclaredProfiles, ", "),
			)
		}
		return safeErr("未选中任何可启动的服务，请检查 compose.yml 中的 services 与 profiles 配置")
	}
	return nil
}

// projectHasDeclaredProfiles 读取磁盘上的编排文件，判断其是否声明了任意 profiles。
// 用于 ps / down / remove 在未显式指定 profiles 时自动补齐 --profile "*"，避免漏查或漏停带 profile 启动的容器。
func projectHasDeclaredProfiles(cfgPath string) bool {
	if strings.TrimSpace(cfgPath) == "" {
		return false
	}
	raw, err := os.ReadFile(cfgPath)
	if err != nil {
		return false
	}
	return len(InspectComposeProfiles(string(raw)).DeclaredProfiles) > 0
}
