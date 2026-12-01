package runtime

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"strings"
	"testing"
)

// TestPullImageSendsRegistryAuthHeader 验证携带 PullAuth 时仅在本次 /images/create 请求头发送 X-Registry-Auth。
func TestPullImageSendsRegistryAuthHeader(t *testing.T) {
	var seenHeader string
	e := helperEngine(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodPost && strings.HasPrefix(r.URL.Path, pathImageCreate):
			seenHeader = r.Header.Get("X-Registry-Auth")
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"status":"Pulling from private/app"}` + "\n" + `{"status":"Status: Downloaded newer image"}` + "\n"))
		case r.Method == http.MethodGet && strings.Contains(r.URL.Path, "/images/"):
			_, _ = w.Write([]byte(`{"Id":"sha256:abc123","RepoDigests":["harbor.local/team/app@sha256:deadbeef"]}`))
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))

	ctx := WithPullAuth(context.Background(), PullAuth{
		ServerAddress: "harbor.local",
		Username:      "ci-bot",
		Password:      "s3cr3t-token",
	})
	if _, err := e.PullImage(ctx, "harbor.local/team/app:1.0", "", "", nil); err != nil {
		t.Fatalf("PullImage 失败: %v", err)
	}
	if seenHeader == "" {
		t.Fatal("未收到 X-Registry-Auth 请求头")
	}
	raw, err := base64.URLEncoding.DecodeString(seenHeader)
	if err != nil {
		t.Fatalf("X-Registry-Auth 不是合法 Base64URL: %v", err)
	}
	var got struct {
		Username      string `json:"username"`
		Password      string `json:"password"`
		ServerAddress string `json:"serveraddress"`
	}
	if err := json.Unmarshal(raw, &got); err != nil {
		t.Fatalf("解析 X-Registry-Auth JSON 失败: %v", err)
	}
	if got.Username != "ci-bot" || got.Password != "s3cr3t-token" || got.ServerAddress != "harbor.local" {
		t.Fatalf("X-Registry-Auth 内容不符: %+v", got)
	}

	// 不带 PullAuth 时不得残留上次的头
	seenHeader = ""
	if _, err := e.PullImage(context.Background(), "harbor.local/team/app:1.0", "", "", nil); err != nil {
		t.Fatalf("无凭据 PullImage 失败: %v", err)
	}
	if seenHeader != "" {
		t.Fatalf("未传 PullAuth 时不应发送 X-Registry-Auth，实际 %q", seenHeader)
	}
}
