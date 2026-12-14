package mcp

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	protocol "github.com/modelcontextprotocol/go-sdk/mcp"
)

func TestMCPSafeErrorPassthroughAndFallback(t *testing.T) {
	// 1. Hub 显式标记为安全的版本冲突错误：透传 message 与 details（含 current_version / latest_source）
	safeOut := &response{header: make(http.Header), status: http.StatusConflict}
	safeOut.header.Set(mcpSafeErrorHeader, "1")
	safeOut.body.WriteString(`{"error":{"code":"conflict","message":"版本冲突：提交的 version=2 已过期，当前最新版本为 4（服务器上的编排文件发生过变更并已自动同步到 Hub）","details":{"expected_version":2,"current_version":4,"latest_source":"auto_sync"}}}`)

	res := safeToolResponse(safeOut, publicFieldPolicy(publicFields("arkade_update_stack")), "arkade_update_stack")
	if !res.IsError {
		t.Fatal("expected IsError=true")
	}
	text := res.Content[0].(*protocol.TextContent).Text
	if !strings.Contains(text, `"current_version":4`) || !strings.Contains(text, `"latest_source":"auto_sync"`) || !strings.Contains(text, "自动同步到 Hub") {
		t.Fatalf("expected safe conflict details preserved, got %q", text)
	}

	// 2. 未标记 X-Arkade-MCP-Safe-Error 的错误：绝不回显原始 message，且不再强依赖网页提示
	unsafeOut := &response{header: make(http.Header), status: http.StatusBadRequest}
	unsafeOut.body.WriteString(`{"error":{"code":"bad_request","message":"PRIVATE_SECRET_VALUE"}}`)

	res2 := safeToolResponse(unsafeOut, publicFieldPolicy(publicFields("arkade_update_stack")), "arkade_update_stack")
	text2 := res2.Content[0].(*protocol.TextContent).Text
	if strings.Contains(text2, "PRIVATE_SECRET_VALUE") {
		t.Fatalf("unsafe error leaked: %q", text2)
	}
	if strings.Contains(text2, "Arkade 网页") {
		t.Fatalf("unexpected web-only hint: %q", text2)
	}
}

func TestMCPCreateStackSyncFailedIncludesSanitizedError(t *testing.T) {
	out := &response{header: make(http.Header), status: http.StatusOK}
	out.body.WriteString(`{"sync_ok":false,"sync_hint":"编排已保存，但下发失败：pull https://alice:topsecret@registry.local/app failed","result":null,"stack":{"name":"qwen3-train","version":1,"available_profiles":["train"],"active_profiles":[]}}`)

	res := safeToolResponse(out, publicFieldPolicy(publicFields("arkade_create_stack")), "arkade_create_stack")
	if !res.IsError {
		t.Fatal("expected IsError=true when sync_ok=false")
	}
	text := res.Content[0].(*protocol.TextContent).Text
	if strings.Contains(text, "topsecret") {
		t.Fatalf("credential leaked: %q", text)
	}
	if !strings.Contains(text, `"error":`) || !strings.Contains(text, `"available_profiles":["train"]`) {
		t.Fatalf("expected error and available_profiles in response: %q", text)
	}
}

func TestMCPPreviewStackImportExposesBlockersAndWarnings(t *testing.T) {
	out := &response{header: make(http.Header), status: http.StatusOK}
	out.body.WriteString(`{"name":"demo","can_import":false,"config_hash":"abc","blockers":["Hub已存在该项目"],"warnings":["不会改动运行中容器"],"internal":"PRIVATE"}`)

	res := safeToolResponse(out, publicFieldPolicy(publicFields("arkade_preview_stack_import")), "arkade_preview_stack_import")
	if res.IsError {
		t.Fatal("expected IsError=false")
	}
	text := res.Content[0].(*protocol.TextContent).Text
	if strings.Contains(text, "PRIVATE") {
		t.Fatalf("unexpected field leaked: %q", text)
	}
	if !strings.Contains(text, `"blockers":["Hub已存在该项目"]`) || !strings.Contains(text, `"warnings":["不会改动运行中容器"]`) {
		t.Fatalf("expected blockers and warnings in preview response: %q", text)
	}
}

func TestMCPOperationTailSummaryLimitedTo20LinesAndStripsCommandStream(t *testing.T) {
	events := make([]map[string]any, 0, 26)
	events = append(events, map[string]any{"seq": 1, "stream": "command", "text": "docker compose -f /secret/host/path/compose.yml up -d"})
	for i := 2; i <= 26; i++ {
		events = append(events, map[string]any{"seq": i, "stream": "stderr", "text": "err-line"})
	}
	payload, _ := json.Marshal(map[string]any{
		"task": map[string]any{
			"task_id":     "task-001",
			"name":        "qwen3-train",
			"action":      "up",
			"status":      "failed",
			"exit_code":   1,
			"error":       "操作失败，请查看命令输出",
			"next_cursor": 26,
			"output":      events,
		},
	})
	out := &response{header: make(http.Header), status: http.StatusOK}
	out.body.Write(payload)

	res := safeToolResponse(out, publicFieldPolicy(publicFields("arkade_get_stack_operation")), "arkade_get_stack_operation")
	text := res.Content[0].(*protocol.TextContent).Text
	if strings.Contains(text, "/secret/host/path") {
		t.Fatalf("command stream leaked host path: %q", text)
	}
	var parsed struct {
		Task struct {
			ExitCode     int    `json:"exit_code"`
			ErrorSummary string `json:"error_summary"`
			NextCursor   int64  `json:"next_cursor"`
			Output       []struct {
				Stream string `json:"stream"`
			} `json:"output"`
		} `json:"task"`
	}
	if err := json.Unmarshal([]byte(text), &parsed); err != nil {
		t.Fatalf("invalid json: %v", err)
	}
	if parsed.Task.ExitCode != 1 || parsed.Task.NextCursor != 26 {
		t.Fatalf("unexpected task meta: %+v", parsed.Task)
	}
	for _, ev := range parsed.Task.Output {
		if ev.Stream == "command" {
			t.Fatal("command stream must be filtered out")
		}
	}
	if gotLines := len(strings.Split(parsed.Task.ErrorSummary, "\n")); gotLines != 20 {
		t.Fatalf("expected error_summary capped at 20 lines, got %d", gotLines)
	}
}
