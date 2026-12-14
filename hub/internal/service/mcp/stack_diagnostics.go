package mcp

// stack_diagnostics.go 为 MCP 工具提供“安全、可行动”的编排诊断响应增强。
//
// 安全边界：
//   - 只有 Hub 显式设置 X-Arkade-MCP-Safe-Error: 1 的业务错误才透传 message 与受控 details；
//     未标记的错误一律降级为脱敏文案，防止意外回显未脱敏配置或底层栈信息。
//   - 异步任务输出只保留 Agent 已经过 redactor + sanitizeLine 脱敏后的 stdout/stderr/stage，
//     过滤 stream=command（避免泄露宿主机目录与绝对路径），并按字节预算与最后 20 行截断。

import (
	"bytes"
	"encoding/json"
	"net/http"
	"regexp"
	"strings"
	"unicode/utf8"
)

const (
	mcpSafeErrorHeader         = "X-Arkade-MCP-Safe-Error"
	maxMCPOperationOutputBytes = 16 << 10
	maxMCPErrorSummaryLines    = 20
	maxMCPErrorSummaryBytes    = 4 << 10
)

var mcpURLCredentialPattern = regexp.MustCompile(`(://)([^:@/\s]+):([^@/\s]+)@`)

func sanitizeMCPText(text string, maxRunes int) string {
	s := strings.TrimSpace(mcpURLCredentialPattern.ReplaceAllString(text, "${1}***:***@"))
	if maxRunes > 0 {
		runes := []rune(s)
		if len(runes) > maxRunes {
			s = "…" + string(runes[len(runes)-maxRunes:])
		}
	}
	return s
}

func httpStatusErrorCode(status int) string {
	switch status {
	case http.StatusBadRequest, http.StatusUnprocessableEntity:
		return "bad_request"
	case http.StatusUnauthorized:
		return "unauthorized"
	case http.StatusForbidden:
		return "forbidden"
	case http.StatusNotFound:
		return "not_found"
	case http.StatusConflict:
		return "conflict"
	case http.StatusServiceUnavailable:
		return "service_unavailable"
	default:
		return "operation_failed"
	}
}

// buildMCPErrorResponse 将非 2xx HTTP 响应转换为安全的 MCP 错误 JSON。
// 当响应由 Hub 显式标记为安全业务错误时，透传 code、message 及受控标量 details。
func buildMCPErrorResponse(out *response) string {
	fallbackCode := httpStatusErrorCode(out.status)
	fallbackMsg := "操作失败（为避免泄露敏感配置，已隐藏未脱敏的底层详情）；请检查参数、服务器在线状态或稍后重试"
	switch fallbackCode {
	case "unauthorized":
		fallbackMsg = "认证失败或访问密钥无效"
	case "forbidden":
		fallbackMsg = "无权执行该操作，请检查当前 API 密钥的服务器与操作授权"
	case "not_found":
		fallbackMsg = "目标资源或任务不存在"
	case "conflict":
		fallbackMsg = "资源状态或版本冲突，请先重新读取最新状态后再重试"
	case "service_unavailable":
		fallbackMsg = "目标服务器离线、繁忙或运行时命令执行失败，请检查服务器连接或任务状态"
	}

	if out.header.Get(mcpSafeErrorHeader) == "1" && !out.overflow {
		if payload, ok := parseSafeHubError(out.body.Bytes(), fallbackCode); ok {
			if raw, err := json.Marshal(payload); err == nil {
				return string(raw)
			}
		}
	}

	raw, _ := json.Marshal(map[string]any{
		"error": map[string]any{
			"code":    fallbackCode,
			"message": fallbackMsg,
		},
	})
	return string(raw)
}

func parseSafeHubError(raw []byte, fallbackCode string) (map[string]any, bool) {
	if !json.Valid(raw) {
		return nil, false
	}
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.UseNumber()
	var body map[string]any
	if err := dec.Decode(&body); err != nil || body == nil {
		return nil, false
	}
	errObj, ok := body["error"].(map[string]any)
	if !ok || errObj == nil {
		return nil, false
	}
	code, _ := errObj["code"].(string)
	if strings.TrimSpace(code) == "" {
		code = fallbackCode
	}
	msg, _ := errObj["message"].(string)
	msg = sanitizeMCPText(msg, 1000)
	if msg == "" {
		return nil, false
	}
	outErr := map[string]any{
		"code":    code,
		"message": msg,
	}
	if details, ok := errObj["details"].(map[string]any); ok && len(details) > 0 {
		safeDetails := sanitizeSafeDetails(details)
		if len(safeDetails) > 0 {
			outErr["details"] = safeDetails
		}
	}
	return map[string]any{"error": outErr}, true
}

func sanitizeSafeDetails(in map[string]any) map[string]any {
	out := make(map[string]any, len(in))
	for k, v := range in {
		switch val := v.(type) {
		case string:
			out[k] = sanitizeMCPText(val, 256)
		case bool, json.Number:
			out[k] = val
		case []any:
			items := make([]string, 0, len(val))
			for _, item := range val {
				if s, ok := item.(string); ok {
					items = append(items, sanitizeMCPText(s, 128))
				}
			}
			if len(items) > 0 {
				out[k] = items
			}
		}
	}
	return out
}

// enrichStackSaveResult 在 create/update/delete/import/adopt 同步失败时确保返回脱敏后的 error 说明。
func enrichStackSaveResult(result map[string]any, rawBody map[string]any) {
	syncOK, hasSync := rawBody["sync_ok"].(bool)
	if !hasSync || syncOK {
		if errText, ok := result["error"].(string); ok && strings.TrimSpace(errText) == "" {
			delete(result, "error")
		}
		return
	}
	errText, _ := result["error"].(string)
	if strings.TrimSpace(errText) == "" {
		if hint, ok := rawBody["sync_hint"].(string); ok {
			errText = hint
		}
	}
	errText = sanitizeMCPText(errText, 2000)
	if errText == "" {
		errText = "编排已保存到 Hub，但下发到服务器执行失败；请检查服务器在线状态或改用 deploy_stack 查看任务日志"
	}
	result["error"] = errText
}

// enrichStackOperationResult 对编排异步任务快照做二次安全裁剪与失败摘要提炼：
//   - 剔除 stream=="command"（避免泄露宿主机路径与参数）；
//   - 对脱敏后的输出按字节预算保留尾部，超限时标记 truncated=true；
//   - 当 status=="failed" 时生成 error_summary（包含明确错误结论及最多 20 行脱敏输出尾部）。
func enrichStackOperationResult(result map[string]any) {
	task, ok := result["task"].(map[string]any)
	if !ok || task == nil {
		return
	}

	var filteredEvents []map[string]any
	var stderrLines []string
	var stdoutLines []string

	if rawOut, ok := task["output"].([]any); ok {
		filteredEvents = make([]map[string]any, 0, len(rawOut))
		for _, item := range rawOut {
			ev, ok := item.(map[string]any)
			if !ok {
				continue
			}
			stream, _ := ev["stream"].(string)
			if stream == "command" {
				// 跳过 command 流，避免回显宿主机工作目录与绝对路径。
				continue
			}
			text, _ := ev["text"].(string)
			text = mcpURLCredentialPattern.ReplaceAllString(text, "${1}***:***@")
			ev["text"] = text
			filteredEvents = append(filteredEvents, ev)

			trimmed := strings.TrimSpace(text)
			if trimmed == "" {
				continue
			}
			switch stream {
			case "stderr":
				stderrLines = append(stderrLines, trimmed)
			case "stdout":
				stdoutLines = append(stdoutLines, trimmed)
			}
		}

		trimmedEvents, cut := limitOperationEvents(filteredEvents, maxMCPOperationOutputBytes)
		task["output"] = trimmedEvents
		if cut {
			task["truncated"] = true
		}
	}

	if errText, ok := task["error"].(string); ok {
		task["error"] = sanitizeMCPText(errText, 1000)
	}

	status, _ := task["status"].(string)
	if status == "failed" {
		summary := buildOperationErrorSummary(task["error"], stderrLines, stdoutLines)
		if summary != "" {
			task["error_summary"] = summary
		}
	}
}

func limitOperationEvents(events []map[string]any, budget int) ([]map[string]any, bool) {
	if len(events) == 0 {
		return events, false
	}
	remaining := budget
	for i := len(events) - 1; i >= 0; i-- {
		text, _ := events[i]["text"].(string)
		cost := len(text) + 32
		if cost <= remaining {
			remaining -= cost
			continue
		}
		start := i + 1
		if remaining > 48 {
			avail := remaining - 32
			offset := len(text) - avail
			for offset < len(text) && !utf8.RuneStart(text[offset]) {
				offset++
			}
			if offset < len(text) {
				cp := make(map[string]any, len(events[i]))
				for k, v := range events[i] {
					cp[k] = v
				}
				cp["text"] = "…" + text[offset:]
				events[i] = cp
				start = i
			}
		}
		return events[start:], true
	}
	return events, false
}

func buildOperationErrorSummary(errVal any, stderrLines, stdoutLines []string) string {
	errMsg, _ := errVal.(string)
	errMsg = strings.TrimSpace(errMsg)

	tailLines := stderrLines
	if len(tailLines) == 0 {
		tailLines = stdoutLines
	}
	if len(tailLines) > maxMCPErrorSummaryLines {
		tailLines = tailLines[len(tailLines)-maxMCPErrorSummaryLines:]
	}
	tailText := strings.TrimSpace(strings.Join(tailLines, "\n"))

	isGenericErr := errMsg == "" ||
		errMsg == "操作失败，请查看命令输出" ||
		errMsg == "操作失败，详细原因请查看命令输出"

	var combined string
	switch {
	case !isGenericErr && tailText != "" && !strings.Contains(tailText, errMsg):
		combined = errMsg + "\n" + tailText
	case !isGenericErr:
		combined = errMsg
	case tailText != "":
		combined = tailText
	default:
		combined = errMsg
	}
	return sanitizeMCPText(combined, maxMCPErrorSummaryBytes)
}
