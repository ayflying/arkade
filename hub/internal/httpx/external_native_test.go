package httpx

import (
	"net/http"
	"strings"
	"testing"

	"arkade/protocol/envelope"
)

func TestExternalNativeStrictJSONAfterInspectAndPathIdentity(t *testing.T) {
	e := newTestEnv(t)
	a := externalTestAgent(t, e)
	cookies := e.loginAsFor(t, a.url, "admin", testPassword)
	base := a.url + "/api/agents/" + a.id + "/external-stacks/"
	// A nonexistent external project wins over a malformed request body.
	resp, raw := doHTTP(t, http.MethodPut, base+"missing/draft", `not json`, cookies)
	if resp.StatusCode != http.StatusNotFound || !strings.Contains(string(raw), "引擎中未找到该编排项目") {
		t.Fatalf("inspection/decode order: %d %s", resp.StatusCode, raw)
	}
	// Strict encoding/json rejects scalar coercion after successful inspection.
	resp, raw = doHTTP(t, http.MethodPut, base+"external-test/draft", `{"content":1}`, cookies)
	if resp.StatusCode != http.StatusBadRequest || !strings.Contains(string(raw), "请求格式错误: ") {
		t.Fatalf("strict body: %d %s", resp.StatusCode, raw)
	}
	// Only the first JSON value is decoded, retaining the old DecodeJSON contract.
	resp, raw = doHTTP(t, http.MethodPut, base+"external-test/draft?name=missing", `{"content":"services: {}","source_hash":"first","expected_version":0} ignored suffix`, cookies)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("suffix/path: %d %s", resp.StatusCode, raw)
	}
	draft, err := e.db.GetExternalComposeDraft(t.Context(), a.id, "external-test")
	if err != nil || draft.SourceHash != "first" {
		t.Fatalf("draft path changed: %+v %v", draft, err)
	}
}

func TestExternalNativeApplyPreviewAcceptsEnvAndRejectsUnknownOrDeploy(t *testing.T) {
	e := newTestEnv(t)
	a := externalTestAgent(t, e)
	cookies := e.loginAsFor(t, a.url, "admin", testPassword)
	base := a.url + "/api/agents/" + a.id + "/external-stacks/external-test/apply-preview"
	// strict JSON 仍必须拒绝未知字段（如 deploy）。
	resp, raw := doHTTP(t, http.MethodPost, base, `{"content":"services: {}","deploy":true}`, cookies)
	if resp.StatusCode != http.StatusBadRequest {
		t.Fatalf("unknown field accepted: %d %s", resp.StatusCode, raw)
	}
	// 非法 env_content（含 NUL 空字符）必须被 Hub ValidateEnv 拒绝。
	resp, raw = doHTTP(t, http.MethodPost, base, `{"content":"services: {}","env_content":"BAD\u0000VAL"}`, cookies)
	if resp.StatusCode != http.StatusBadRequest {
		t.Fatalf("invalid env accepted: %d %s", resp.StatusCode, raw)
	}
	// 合法 env_content 应被接受用于预检哈希，但绝不落库也不触发生命周期操作。
	resp, raw = doHTTP(t, http.MethodPost, base, `{"content":"services: {}","env_content":"API_KEY=demo\n"}`, cookies)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("preview with env: %d %s", resp.StatusCode, raw)
	}
	resp, raw = doHTTP(t, http.MethodPost, base, `{"content":"services: {}"}`, cookies)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("preview: %d %s", resp.StatusCode, raw)
	}
	if resp.Header.Get("Pragma") != "no-cache" || resp.Header.Get("Expires") != "0" {
		t.Fatalf("sensitive cache headers missing: %v", resp.Header)
	}
	assertImportMissing(t, e, a.id, "external-test")
	for _, req := range a.requests() {
		if req.Method != envelope.MethodComposeList && req.Method != envelope.MethodComposePreview {
			t.Fatalf("unexpected lifecycle call %s", req.Method)
		}
	}
}
