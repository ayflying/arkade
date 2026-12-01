package compose

// diff.go 提供编排配置（compose.yml 与 .env）的结构化行级 Diff 与键级差异计算。
//
// 为什么自己写极简纯 Go LCS 行级 Diff 而不是引入外部依赖：
//   - compose.yml 通常在几十到几百行之间，标准动态规划 LCS 毫秒级完成且行为完全确定；
//   - 对超大文件（> 2000 行）自动降级为整段对比摘要，避免 O(N*M) 内存膨胀；
//   - .env 包含密钥，额外提供键级差异摘要（新增/删除/变更，值脱敏预览），
//     既让用户一眼看清哪些环境变量有变化，又不会在摘要表里满屏明文展示密钥。

import (
	"fmt"
	"sort"
	"strings"
)

// DiffLine 描述统一 Diff 中的一行。
type DiffLine struct {
	// Kind 取值：context（未变）、add（新增）、remove（删除）。
	Kind    string `json:"kind"`
	OldLine int    `json:"old_line,omitempty"`
	NewLine int    `json:"new_line,omitempty"`
	Text    string `json:"text"`
}

// TextDiffResult 是两份文本的对比结果。
type TextDiffResult struct {
	Changed      bool       `json:"changed"`
	AddedLines   int        `json:"added_lines"`
	RemovedLines int        `json:"removed_lines"`
	Truncated    bool       `json:"truncated,omitempty"`
	Lines        []DiffLine `json:"lines"`
}

// EnvDiffItem 描述单个环境变量键的差异。
type EnvDiffItem struct {
	Key        string `json:"key"`
	Status     string `json:"status"` // added | removed | changed
	OldPreview string `json:"old_preview,omitempty"`
	NewPreview string `json:"new_preview,omitempty"`
}

// EnvDiffResult 是两份 .env 的键级对比摘要。
type EnvDiffResult struct {
	Changed bool          `json:"changed"`
	Items   []EnvDiffItem `json:"items"`
}

const maxLCSLines = 1500

// ComputeTextDiff 计算 oldText → newText 的逐行 Diff。
func ComputeTextDiff(oldText, newText string) TextDiffResult {
	oldLines := splitNormalizedLines(oldText)
	newLines := splitNormalizedLines(newText)
	if oldText == newText {
		lines := make([]DiffLine, 0, len(oldLines))
		for i, text := range oldLines {
			lines = append(lines, DiffLine{Kind: "context", OldLine: i + 1, NewLine: i + 1, Text: text})
		}
		return TextDiffResult{Changed: false, Lines: lines}
	}

	// 裁剪公共前后缀，大幅缩小 DP 规模。
	prefix := 0
	for prefix < len(oldLines) && prefix < len(newLines) && oldLines[prefix] == newLines[prefix] {
		prefix++
	}
	suffix := 0
	for suffix < len(oldLines)-prefix && suffix < len(newLines)-prefix &&
		oldLines[len(oldLines)-1-suffix] == newLines[len(newLines)-1-suffix] {
		suffix++
	}

	midOld := oldLines[prefix : len(oldLines)-suffix]
	midNew := newLines[prefix : len(newLines)-suffix]

	lines := make([]DiffLine, 0, len(oldLines)+len(newLines))
	for i := 0; i < prefix; i++ {
		lines = append(lines, DiffLine{Kind: "context", OldLine: i + 1, NewLine: i + 1, Text: oldLines[i]})
	}

	added, removed := 0, 0
	truncated := false
	if len(midOld) > maxLCSLines || len(midNew) > maxLCSLines {
		truncated = true
		for i, t := range midOld {
			removed++
			lines = append(lines, DiffLine{Kind: "remove", OldLine: prefix + i + 1, Text: t})
		}
		for i, t := range midNew {
			added++
			lines = append(lines, DiffLine{Kind: "add", NewLine: prefix + i + 1, Text: t})
		}
	} else {
		midDiff := lcsDiff(midOld, midNew, prefix+1, prefix+1)
		for _, dl := range midDiff {
			switch dl.Kind {
			case "add":
				added++
			case "remove":
				removed++
			}
			lines = append(lines, dl)
		}
	}

	oldTailStart := len(oldLines) - suffix
	newTailStart := len(newLines) - suffix
	for i := 0; i < suffix; i++ {
		lines = append(lines, DiffLine{
			Kind:    "context",
			OldLine: oldTailStart + i + 1,
			NewLine: newTailStart + i + 1,
			Text:    oldLines[oldTailStart+i],
		})
	}

	return TextDiffResult{
		Changed:      added > 0 || removed > 0 || oldText != newText,
		AddedLines:   added,
		RemovedLines: removed,
		Truncated:    truncated,
		Lines:        lines,
	}
}

func lcsDiff(a, b []string, oldOffset, newOffset int) []DiffLine {
	m, n := len(a), len(b)
	dp := make([][]int, m+1)
	for i := range dp {
		dp[i] = make([]int, n+1)
	}
	for i := m - 1; i >= 0; i-- {
		for j := n - 1; j >= 0; j-- {
			if a[i] == b[j] {
				dp[i][j] = dp[i+1][j+1] + 1
			} else if dp[i+1][j] >= dp[i][j+1] {
				dp[i][j] = dp[i+1][j]
			} else {
				dp[i][j] = dp[i][j+1]
			}
		}
	}

	out := make([]DiffLine, 0, m+n)
	i, j := 0, 0
	for i < m && j < n {
		switch {
		case a[i] == b[j]:
			out = append(out, DiffLine{Kind: "context", OldLine: oldOffset + i, NewLine: newOffset + j, Text: a[i]})
			i++
			j++
		case dp[i+1][j] >= dp[i][j+1]:
			out = append(out, DiffLine{Kind: "remove", OldLine: oldOffset + i, Text: a[i]})
			i++
		default:
			out = append(out, DiffLine{Kind: "add", NewLine: newOffset + j, Text: b[j]})
			j++
		}
	}
	for ; i < m; i++ {
		out = append(out, DiffLine{Kind: "remove", OldLine: oldOffset + i, Text: a[i]})
	}
	for ; j < n; j++ {
		out = append(out, DiffLine{Kind: "add", NewLine: newOffset + j, Text: b[j]})
	}
	return out
}

func splitNormalizedLines(text string) []string {
	if text == "" {
		return nil
	}
	s := strings.ReplaceAll(text, "\r\n", "\n")
	s = strings.TrimSuffix(s, "\n")
	if s == "" {
		return []string{""}
	}
	return strings.Split(s, "\n")
}

// ComputeEnvDiff 按键比较两份 .env 内容，对敏感值自动脱敏，仅暴露长度与首尾提示。
func ComputeEnvDiff(oldEnv, newEnv string) EnvDiffResult {
	oldMap := parseEnvMap(oldEnv)
	newMap := parseEnvMap(newEnv)

	keySet := make(map[string]struct{}, len(oldMap)+len(newMap))
	for k := range oldMap {
		keySet[k] = struct{}{}
	}
	for k := range newMap {
		keySet[k] = struct{}{}
	}
	keys := make([]string, 0, len(keySet))
	for k := range keySet {
		keys = append(keys, k)
	}
	sort.Strings(keys)

	items := make([]EnvDiffItem, 0)
	for _, k := range keys {
		ov, inOld := oldMap[k]
		nv, inNew := newMap[k]
		switch {
		case !inOld && inNew:
			items = append(items, EnvDiffItem{Key: k, Status: "added", NewPreview: maskEnvValue(k, nv)})
		case inOld && !inNew:
			items = append(items, EnvDiffItem{Key: k, Status: "removed", OldPreview: maskEnvValue(k, ov)})
		case ov != nv:
			items = append(items, EnvDiffItem{Key: k, Status: "changed", OldPreview: maskEnvValue(k, ov), NewPreview: maskEnvValue(k, nv)})
		}
	}
	return EnvDiffResult{
		Changed: len(items) > 0 || strings.TrimSpace(oldEnv) != strings.TrimSpace(newEnv),
		Items:   items,
	}
}

func parseEnvMap(raw string) map[string]string {
	out := make(map[string]string)
	for _, line := range splitNormalizedLines(raw) {
		trimmed := strings.TrimSpace(line)
		if trimmed == "" || strings.HasPrefix(trimmed, "#") {
			continue
		}
		trimmed = strings.TrimPrefix(trimmed, "export ")
		idx := strings.IndexByte(trimmed, '=')
		if idx <= 0 {
			continue
		}
		key := strings.TrimSpace(trimmed[:idx])
		val := strings.TrimSpace(trimmed[idx+1:])
		if key != "" {
			out[key] = val
		}
	}
	return out
}

func maskEnvValue(key, val string) string {
	upper := strings.ToUpper(key)
	sensitive := strings.Contains(upper, "PASS") ||
		strings.Contains(upper, "SECRET") ||
		strings.Contains(upper, "TOKEN") ||
		strings.Contains(upper, "KEY") ||
		strings.Contains(upper, "AUTH") ||
		strings.Contains(upper, "PRIVATE")
	if sensitive {
		if val == "" {
			return "(空)"
		}
		return fmt.Sprintf("••••••（%d 字符）", len([]rune(val)))
	}
	runes := []rune(val)
	if len(runes) > 32 {
		return string(runes[:29]) + "…"
	}
	return val
}
