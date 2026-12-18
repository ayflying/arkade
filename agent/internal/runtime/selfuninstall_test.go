package runtime

import (
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestResolveAndExecuteSelfUninstallDocker(t *testing.T) {
	const selfID = "0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef"
	t.Setenv("HOSTNAME", selfID[:12])

	var deletedURL string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodGet && (r.URL.Path == "/containers/"+selfID[:12]+"/json" || r.URL.Path == "/containers/"+selfID+"/json"):
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"Id":"` + selfID + `","Name":"/arkade-agent-1"}`))
		case r.Method == http.MethodDelete && r.URL.Path == "/containers/"+selfID:
			deletedURL = r.URL.RequestURI()
			w.WriteHeader(http.StatusNoContent)
		default:
			t.Errorf("意外请求: %s %s", r.Method, r.URL.RequestURI())
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()

	c, err := newClient(srv.URL)
	if err != nil {
		t.Fatal(err)
	}
	eng := &engine{
		kind:   KindDocker,
		client: c,
	}
	target, err := eng.ResolveSelfUninstall(t.Context())
	if err != nil {
		t.Fatalf("ResolveSelfUninstall failed: %v", err)
	}
	if target.ContainerID != selfID || target.Name != "arkade-agent-1" {
		t.Fatalf("unexpected target: %+v", target)
	}
	if err := eng.ExecuteSelfUninstall(t.Context(), target); err != nil {
		t.Fatalf("ExecuteSelfUninstall failed: %v", err)
	}
	if deletedURL != "/containers/"+selfID+"?force=1" {
		t.Fatalf("应仅强制删除自身容器且不删卷，实际请求: %s", deletedURL)
	}
}
