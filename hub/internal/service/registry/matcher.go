package registry

// matcher.go 实现镜像引用解析、最长前缀映射改写，以及单镜像/Compose 编排的短期凭据匹配。

import (
	"context"
	"sort"
	"strings"

	"arkade/hub/internal/store"
	"arkade/protocol/envelope"
	"gopkg.in/yaml.v3"
)

// MatchMeta 记录一次拉取命中的仓库元信息（绝不含密码），供凭据使用审计与排查。
type MatchMeta struct {
	RegistryID    string
	RegistryName  string
	ServerAddress string
	Rewritten     bool
	EffectiveRef  string
}

// ResolveForImage 按启用的仓库规则解析单个镜像引用：
//  1. 先按最长匹配前缀执行镜像前缀映射（rewrite_prefix -> rewrite_target）；
//  2. 再按最终镜像引用所属的仓库主机匹配启用的带凭据仓库并解密一次性凭据。
//
// 未命中任何规则时返回原引用与 nil 凭据，不报错。
func (s *Service) ResolveForImage(ctx context.Context, rawRef string) (string, *envelope.RegistryAuth, *MatchMeta, error) {
	ref := strings.TrimSpace(rawRef)
	if ref == "" || s == nil {
		return ref, nil, nil, nil
	}
	rows, err := s.repo.ListImageRegistries(ctx)
	if err != nil {
		return ref, nil, nil, err
	}
	enabled := filterEnabled(rows)
	if len(enabled) == 0 {
		return ref, nil, nil, nil
	}

	effectiveRef, rewriteReg := applyPrefixRewrite(ref, enabled)
	host := extractImageHost(effectiveRef)

	var matched *store.ImageRegistry
	if rewriteReg != nil && rewriteReg.PasswordCiphertext != "" && hostMatches(host, rewriteReg.ServerAddress) {
		matched = rewriteReg
	} else {
		for i := range enabled {
			if enabled[i].PasswordCiphertext == "" {
				continue
			}
			if hostMatches(host, enabled[i].ServerAddress) {
				matched = &enabled[i]
				break
			}
		}
	}

	if matched == nil {
		if rewriteReg != nil {
			return effectiveRef, nil, &MatchMeta{
				RegistryID:    rewriteReg.ID,
				RegistryName:  rewriteReg.Name,
				ServerAddress: rewriteReg.ServerAddress,
				Rewritten:     true,
				EffectiveRef:  effectiveRef,
			}, nil
		}
		return effectiveRef, nil, nil, nil
	}

	password, err := s.unseal(matched.ID, matched.PasswordCiphertext)
	if err != nil {
		return ref, nil, nil, err
	}
	auth := &envelope.RegistryAuth{
		ServerAddress: matched.ServerAddress,
		Username:      matched.Username,
		Password:      password,
	}
	meta := &MatchMeta{
		RegistryID:    matched.ID,
		RegistryName:  matched.Name,
		ServerAddress: matched.ServerAddress,
		Rewritten:     effectiveRef != ref,
		EffectiveRef:  effectiveRef,
	}
	return effectiveRef, auth, meta, nil
}

// ResolveForCompose 解析 Compose YAML（配合可选 .env）中所有 services.*.image，
// 仅返回本编排实际引用到的仓库凭据列表（按仓库地址去重），避免向节点广播无关仓库密钥。
func (s *Service) ResolveForCompose(ctx context.Context, composeYAML, envContent string) ([]envelope.RegistryAuth, []MatchMeta, error) {
	if s == nil || strings.TrimSpace(composeYAML) == "" {
		return nil, nil, nil
	}
	images := extractComposeImages(composeYAML, parseDotEnv(envContent))
	if len(images) == 0 {
		return nil, nil, nil
	}
	rows, err := s.repo.ListImageRegistries(ctx)
	if err != nil {
		return nil, nil, err
	}
	enabled := filterEnabled(rows)
	if len(enabled) == 0 {
		return nil, nil, nil
	}

	seenAddr := make(map[string]struct{})
	var auths []envelope.RegistryAuth
	var metas []MatchMeta
	for _, img := range images {
		host := extractImageHost(img)
		for i := range enabled {
			r := &enabled[i]
			if r.PasswordCiphertext == "" || !hostMatches(host, r.ServerAddress) {
				continue
			}
			key := strings.ToLower(r.ServerAddress)
			if _, dup := seenAddr[key]; dup {
				break
			}
			password, uerr := s.unseal(r.ID, r.PasswordCiphertext)
			if uerr != nil {
				return nil, nil, uerr
			}
			seenAddr[key] = struct{}{}
			auths = append(auths, envelope.RegistryAuth{
				ServerAddress: r.ServerAddress,
				Username:      r.Username,
				Password:      password,
			})
			metas = append(metas, MatchMeta{
				RegistryID:    r.ID,
				RegistryName:  r.Name,
				ServerAddress: r.ServerAddress,
				EffectiveRef:  img,
			})
			break
		}
	}
	return auths, metas, nil
}

func filterEnabled(rows []store.ImageRegistry) []store.ImageRegistry {
	out := make([]store.ImageRegistry, 0, len(rows))
	for _, r := range rows {
		if r.Enabled {
			out = append(out, r)
		}
	}
	return out
}

// applyPrefixRewrite 按最长前缀优先匹配并改写镜像引用。
// 必须按路径段边界匹配（完全相等或紧跟 '/'），避免 "reg.io/app" 误命中 "reg.io/apple/x"。
func applyPrefixRewrite(ref string, enabled []store.ImageRegistry) (string, *store.ImageRegistry) {
	type candidate struct {
		reg    *store.ImageRegistry
		prefix string
	}
	var cands []candidate
	for i := range enabled {
		if enabled[i].RewritePrefix != "" && enabled[i].RewriteTarget != "" {
			cands = append(cands, candidate{reg: &enabled[i], prefix: enabled[i].RewritePrefix})
		}
	}
	sort.SliceStable(cands, func(i, j int) bool {
		return len(cands[i].prefix) > len(cands[j].prefix)
	})

	lowerRef := strings.ToLower(ref)
	for _, c := range cands {
		lp := strings.ToLower(c.prefix)
		if strings.HasPrefix(lowerRef, lp+"/") {
			return c.reg.RewriteTarget + ref[len(c.prefix):], c.reg
		}
		// 恰好命中单个镜像名（如 prefix=nginx，ref=nginx:1.27 或 nginx@sha256:... 或 nginx）
		if lowerRef == lp || strings.HasPrefix(lowerRef, lp+":") || strings.HasPrefix(lowerRef, lp+"@") {
			return c.reg.RewriteTarget + ref[len(c.prefix):], c.reg
		}
	}
	return ref, nil
}

// extractImageHost 按 Docker 引用规范提取仓库主机名，未显式指定时归为 "docker.io"。
// 规则：首个 '/' 之前若包含 '.'、':' 或等于 "localhost"，则是仓库主机，否则属于 Docker Hub。
func extractImageHost(ref string) string {
	ref = strings.TrimSpace(ref)
	if ref == "" {
		return ""
	}
	// 先剥掉 digest 与 tag 之前的名字部分
	namePart := ref
	if i := strings.IndexByte(namePart, '@'); i >= 0 {
		namePart = namePart[:i]
	}
	slash := strings.IndexByte(namePart, '/')
	if slash < 0 {
		return "docker.io"
	}
	first := namePart[:slash]
	if strings.ContainsAny(first, ".:") || strings.EqualFold(first, "localhost") {
		switch strings.ToLower(first) {
		case "index.docker.io", "registry-1.docker.io":
			return "docker.io"
		default:
			return strings.ToLower(first)
		}
	}
	return "docker.io"
}

func hostMatches(imageHost, serverAddr string) bool {
	if imageHost == "" || serverAddr == "" {
		return false
	}
	return strings.EqualFold(imageHost, serverAddr)
}

// extractComposeImages 从 Compose YAML 提取所有 services.*.image 并做基础 .env 插值。
func extractComposeImages(composeYAML string, env map[string]string) []string {
	var root yaml.Node
	if err := yaml.Unmarshal([]byte(composeYAML), &root); err != nil || len(root.Content) == 0 {
		return nil
	}
	doc := root.Content[0]
	if doc.Kind != yaml.MappingNode {
		return nil
	}
	var services *yaml.Node
	for i := 0; i+1 < len(doc.Content); i += 2 {
		if doc.Content[i].Value == "services" {
			services = doc.Content[i+1]
			break
		}
	}
	if services == nil || services.Kind != yaml.MappingNode {
		return nil
	}
	var out []string
	for i := 0; i+1 < len(services.Content); i += 2 {
		svc := services.Content[i+1]
		if svc.Kind != yaml.MappingNode {
			continue
		}
		for j := 0; j+1 < len(svc.Content); j += 2 {
			if svc.Content[j].Value == "image" && svc.Content[j+1].Kind == yaml.ScalarNode {
				raw := strings.TrimSpace(svc.Content[j+1].Value)
				expanded := expandSimpleEnv(raw, env)
				if expanded != "" && !strings.Contains(expanded, "$") {
					out = append(out, expanded)
				}
			}
		}
	}
	return out
}

func parseDotEnv(content string) map[string]string {
	out := map[string]string{}
	for _, line := range strings.Split(content, "\n") {
		line = strings.TrimSpace(strings.TrimSuffix(line, "\r"))
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		line = strings.TrimPrefix(line, "export ")
		k, v, ok := strings.Cut(line, "=")
		if !ok {
			continue
		}
		k = strings.TrimSpace(k)
		v = strings.TrimSpace(v)
		if len(v) >= 2 && ((v[0] == '"' && v[len(v)-1] == '"') || (v[0] == '\'' && v[len(v)-1] == '\'')) {
			v = v[1 : len(v)-1]
		}
		if k != "" {
			out[k] = v
		}
	}
	return out
}

// expandSimpleEnv 支持 ${VAR}、${VAR:-default}、$VAR 形式的常见 Compose 镜像插值。
func expandSimpleEnv(s string, env map[string]string) string {
	if !strings.Contains(s, "$") {
		return s
	}
	var b strings.Builder
	for i := 0; i < len(s); {
		if s[i] != '$' {
			b.WriteByte(s[i])
			i++
			continue
		}
		if i+1 < len(s) && s[i+1] == '$' {
			b.WriteByte('$')
			i += 2
			continue
		}
		if i+1 < len(s) && s[i+1] == '{' {
			end := strings.IndexByte(s[i+2:], '}')
			if end >= 0 {
				expr := s[i+2 : i+2+end]
				name, def, hasDef := strings.Cut(expr, ":-")
				if !hasDef {
					name, def, hasDef = strings.Cut(expr, "-")
				}
				if val, ok := env[name]; ok && (val != "" || !strings.Contains(expr, ":-")) {
					b.WriteString(val)
				} else if hasDef {
					b.WriteString(def)
				} else {
					b.WriteString(s[i : i+2+end+1])
				}
				i = i + 2 + end + 1
				continue
			}
		}
		// 简单 $VAR
		j := i + 1
		for j < len(s) && (s[j] == '_' || (s[j] >= 'A' && s[j] <= 'Z') || (s[j] >= 'a' && s[j] <= 'z') || (s[j] >= '0' && s[j] <= '9')) {
			j++
		}
		if j > i+1 {
			name := s[i+1 : j]
			if val, ok := env[name]; ok {
				b.WriteString(val)
			} else {
				b.WriteString(s[i:j])
			}
			i = j
			continue
		}
		b.WriteByte(s[i])
		i++
	}
	return b.String()
}
