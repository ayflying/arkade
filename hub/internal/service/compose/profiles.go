package compose

// profiles.go 提供 Hub 侧编排 profiles 的统一解析、校验与 .env（COMPOSE_PROFILES）同步能力。
//
// 统一复用同一份规则，让 HTTP API、MCP 工具、列表/详情视图和前端编辑器看到完全一致的
// available_profiles / active_profiles；同时通过 .env 中的 COMPOSE_PROFILES 与原生
// docker compose 保持 100% 兼容（历史版本回滚、迁移、服务器手动操作全部自动生效）。

import (
	"sort"
	"strings"

	"github.com/gogf/gf/v2/errors/gerror"
	"gopkg.in/yaml.v3"
)

const composeProfilesEnvKey = "COMPOSE_PROFILES"

// ValidateProfileName 校验单个 profile 名称，禁止以 "-" 开头或含非法字符。
func ValidateProfileName(name string) error {
	s := strings.TrimSpace(name)
	if s == "" || len(s) > 64 {
		return gerror.New("profile 名称长度必须在 1 到 64 个字符之间")
	}
	for i, r := range s {
		isAlnum := (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9')
		if i == 0 && !isAlnum {
			return gerror.Newf("profile 名称必须以字母或数字开头: %q", name)
		}
		if !isAlnum && r != '_' && r != '-' && r != '.' {
			return gerror.Newf("profile 名称包含非法字符: %q", name)
		}
	}
	return nil
}

// NormalizeProfiles 校验、去重并按字典序排序 profile 列表。
func NormalizeProfiles(in []string) ([]string, error) {
	if len(in) == 0 {
		return []string{}, nil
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

// ParseComposeProfiles 从 Compose YAML 中提取所有服务声明过的 profiles（去重、升序）。
// 解析失败返回 nil，不影响常规展示。
func ParseComposeProfiles(content string) []string {
	var root yaml.Node
	if err := yaml.Unmarshal([]byte(content), &root); err != nil {
		return nil
	}
	if root.Kind != yaml.DocumentNode || len(root.Content) == 0 {
		return nil
	}
	doc := root.Content[0]
	if doc.Kind != yaml.MappingNode {
		return nil
	}
	var servicesNode *yaml.Node
	for i := 0; i+1 < len(doc.Content); i += 2 {
		if doc.Content[i].Kind == yaml.ScalarNode && doc.Content[i].Value == "services" {
			servicesNode = doc.Content[i+1]
			break
		}
	}
	if servicesNode == nil || servicesNode.Kind != yaml.MappingNode {
		return nil
	}

	seen := make(map[string]struct{})
	for i := 0; i+1 < len(servicesNode.Content); i += 2 {
		svcVal := servicesNode.Content[i+1]
		if svcVal.Kind != yaml.MappingNode {
			continue
		}
		for j := 0; j+1 < len(svcVal.Content); j += 2 {
			if svcVal.Content[j].Kind != yaml.ScalarNode || svcVal.Content[j].Value != "profiles" {
				continue
			}
			pNode := svcVal.Content[j+1]
			switch pNode.Kind {
			case yaml.SequenceNode:
				for _, item := range pNode.Content {
					if item.Kind == yaml.ScalarNode {
						if s := strings.TrimSpace(item.Value); s != "" {
							seen[s] = struct{}{}
						}
					}
				}
			case yaml.ScalarNode:
				if s := strings.TrimSpace(pNode.Value); s != "" {
					seen[s] = struct{}{}
				}
			}
			break
		}
	}
	if len(seen) == 0 {
		return nil
	}
	out := make([]string, 0, len(seen))
	for p := range seen {
		out = append(out, p)
	}
	sort.Strings(out)
	return out
}

// ActiveProfilesFromEnv 从 .env 中安全读取 COMPOSE_PROFILES 列表（去重、升序）。
// 仅解析该公开非敏感键；遇到复杂插值或语法错误时返回 nil，绝不泄露其他任何变量值。
func ActiveProfilesFromEnv(envContent string) []string {
	if strings.TrimSpace(envContent) == "" {
		return nil
	}
	const bom = "\ufeff"
	start := 0
	if strings.HasPrefix(envContent, bom) {
		start = len(bom)
	}
	var rawVal string
	found := false
	for pos := start; pos < len(envContent); {
		record, ok := scanMergeEnvRecord(envContent, pos)
		if !ok {
			return nil
		}
		if record.key == composeProfilesEnvKey && !record.inherited {
			v := envContent[record.valueStart:record.valueEnd]
			if record.quote != 0 {
				v = unquoteMergeEnvValue(v, record.quote)
			}
			rawVal = v
			found = true
		}
		pos = record.next
	}
	if !found || strings.TrimSpace(rawVal) == "" {
		return nil
	}
	seen := make(map[string]struct{})
	var out []string
	for _, part := range strings.Split(rawVal, ",") {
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

// ApplyProfilesToEnv 将启用的 profiles 写入或清除 .env 中的 COMPOSE_PROFILES。
// 保留原 .env 中所有其他变量与注释；profiles 为空切片时删除 COMPOSE_PROFILES 键。
func ApplyProfilesToEnv(envContent string, profiles []string) (string, error) {
	normalized, err := NormalizeProfiles(profiles)
	if err != nil {
		return "", err
	}
	if len(normalized) == 0 {
		merged, _, _, perr := PatchEnv(envContent, nil, []string{composeProfilesEnvKey})
		return merged, perr
	}
	merged, _, _, perr := PatchEnv(envContent, map[string]string{
		composeProfilesEnvKey: strings.Join(normalized, ","),
	}, nil)
	return merged, perr
}
