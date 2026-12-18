package k8s

import (
	"fmt"
	"strings"
)

// parseDotEnv 解析与 Docker Compose .env 兼容的环境变量文本。
//
// 支持空行、# 注释、可选 `export ` 前缀、单/双引号包裹值（双引号支持常见转义）。
// 键名仅接受合法环境变量标识符 [A-Za-z_][A-Za-z0-9_]*。
func parseDotEnv(raw string) map[string]string {
	vars := make(map[string]string)
	if strings.TrimSpace(raw) == "" {
		return vars
	}
	for _, line := range strings.Split(strings.ReplaceAll(raw, "\r\n", "\n"), "\n") {
		trimmed := strings.TrimSpace(line)
		if trimmed == "" || strings.HasPrefix(trimmed, "#") {
			continue
		}
		if strings.HasPrefix(trimmed, "export ") || strings.HasPrefix(trimmed, "export\t") {
			trimmed = strings.TrimSpace(trimmed[len("export"):])
		}
		eq := strings.IndexByte(trimmed, '=')
		if eq <= 0 {
			continue
		}
		key := strings.TrimSpace(trimmed[:eq])
		if !isEnvIdent(key) {
			continue
		}
		val := strings.TrimSpace(trimmed[eq+1:])
		if len(val) >= 2 && val[0] == '"' && val[len(val)-1] == '"' {
			val = unquoteDouble(val[1 : len(val)-1])
		} else if len(val) >= 2 && val[0] == '\'' && val[len(val)-1] == '\'' {
			val = val[1 : len(val)-1]
		} else if idx := strings.Index(val, " #"); idx >= 0 {
			val = strings.TrimSpace(val[:idx])
		}
		vars[key] = val
	}
	return vars
}

func isEnvIdent(s string) bool {
	if s == "" {
		return false
	}
	for i := 0; i < len(s); i++ {
		c := s[i]
		isLetter := (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') || c == '_'
		isDigit := c >= '0' && c <= '9'
		if i == 0 && !isLetter {
			return false
		}
		if !isLetter && !isDigit {
			return false
		}
	}
	return true
}

func unquoteDouble(s string) string {
	var b strings.Builder
	b.Grow(len(s))
	for i := 0; i < len(s); i++ {
		if s[i] == '\\' && i+1 < len(s) {
			i++
			switch s[i] {
			case 'n':
				b.WriteByte('\n')
			case 'r':
				b.WriteByte('\r')
			case 't':
				b.WriteByte('\t')
			case '"', '\\':
				b.WriteByte(s[i])
			default:
				b.WriteByte('\\')
				b.WriteByte(s[i])
			}
			continue
		}
		b.WriteByte(s[i])
	}
	return b.String()
}

// renderK8sTemplate 按 Docker Compose 方式对 K8s YAML 中的 ${VAR} 占位符执行内存替换。
//
// 安全与兼容边界：
//   - 仅处理带大括号的 ${...} 与转义 $$；不触碰无大括号的 $host / $1（保护 Nginx 配置与容器脚本）；
//   - 支持 ${VAR}、${VAR:-default}、${VAR-default}、${VAR:?err}、${VAR?err}；
//   - 若 ${VAR} 未在 .env 中定义且未指定默认值/必填校验，则原样保留，避免误伤容器启动脚本自身的环境变量表达式；
//   - 替换仅在下发 Server-Side Apply 的内存中发生，数据库始终保留原始 YAML 模板与独立 .env。
func renderK8sTemplate(content, envContent string) (string, error) {
	if !strings.Contains(content, "$") {
		return content, nil
	}
	vars := parseDotEnv(envContent)
	var b strings.Builder
	b.Grow(len(content))

	for i := 0; i < len(content); {
		if content[i] != '$' {
			b.WriteByte(content[i])
			i++
			continue
		}
		// $$ 转义为字面量 $
		if i+1 < len(content) && content[i+1] == '$' {
			b.WriteByte('$')
			i += 2
			continue
		}
		// 只处理 ${...}
		if i+1 >= len(content) || content[i+1] != '{' {
			b.WriteByte('$')
			i++
			continue
		}
		closeIdx := strings.IndexByte(content[i+2:], '}')
		if closeIdx < 0 {
			b.WriteString(content[i:])
			break
		}
		expr := content[i+2 : i+2+closeIdx]
		rawToken := content[i : i+2+closeIdx+1]
		i = i + 2 + closeIdx + 1

		replaced, err := evalVarExpr(expr, rawToken, vars)
		if err != nil {
			return "", err
		}
		b.WriteString(replaced)
	}
	return b.String(), nil
}

func evalVarExpr(expr, rawToken string, vars map[string]string) (string, error) {
	// 解析操作符：:- / - / :? / ?
	opIdx := -1
	op := ""
	for _, candidate := range []string{":-", ":?", "-", "?"} {
		if idx := strings.Index(expr, candidate); idx > 0 {
			if opIdx == -1 || idx < opIdx {
				opIdx = idx
				op = candidate
			}
		}
	}
	name := expr
	arg := ""
	if opIdx > 0 {
		name = expr[:opIdx]
		arg = expr[opIdx+len(op):]
	}
	if !isEnvIdent(name) {
		return rawToken, nil
	}
	val, exists := vars[name]
	switch op {
	case "":
		if exists {
			return val, nil
		}
		return rawToken, nil
	case ":-":
		if exists && val != "" {
			return val, nil
		}
		return arg, nil
	case "-":
		if exists {
			return val, nil
		}
		return arg, nil
	case ":?":
		if exists && val != "" {
			return val, nil
		}
		if arg == "" {
			arg = "环境变量未设置或为空"
		}
		return "", fmt.Errorf("变量 %s 校验失败: %s", name, arg)
	case "?":
		if exists {
			return val, nil
		}
		if arg == "" {
			arg = "环境变量未设置"
		}
		return "", fmt.Errorf("变量 %s 校验失败: %s", name, arg)
	default:
		return rawToken, nil
	}
}
