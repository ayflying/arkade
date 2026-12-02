package runtime

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestConnectAndDisconnectNetwork(t *testing.T) {
	var gotPath, gotMethod string
	var gotBody map[string]any
	status := http.StatusOK
	respBody := ""

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotPath = r.URL.Path
		gotMethod = r.Method
		gotBody = nil
		_ = json.NewDecoder(r.Body).Decode(&gotBody)
		w.WriteHeader(status)
		_, _ = w.Write([]byte(respBody))
	}))
	defer srv.Close()

	c, err := newClient(srv.URL)
	if err != nil {
		t.Fatal(err)
	}
	eng := &engine{kind: KindDocker, endpoint: srv.URL, client: c}

	// Connect with aliases + static IPv4
	if err := eng.ConnectNetwork(context.Background(), NetworkConnectOptions{
		NetworkID:   "net-1",
		ContainerID: "ctr-1",
		Aliases:     []string{" app ", "", "web"},
		IPv4Address: "10.243.1.10",
	}); err != nil {
		t.Fatalf("ConnectNetwork failed: %v", err)
	}
	if gotMethod != "POST" || gotPath != "/networks/net-1/connect" {
		t.Fatalf("unexpected request %s %s", gotMethod, gotPath)
	}
	if gotBody["Container"] != "ctr-1" {
		t.Fatalf("Container = %v, want ctr-1", gotBody["Container"])
	}
	ep, ok := gotBody["EndpointConfig"].(map[string]any)
	if !ok {
		t.Fatalf("missing EndpointConfig: %#v", gotBody)
	}
	ipam, _ := ep["IPAMConfig"].(map[string]any)
	if ipam["IPv4Address"] != "10.243.1.10" {
		t.Fatalf("IPv4Address = %v", ipam["IPv4Address"])
	}

	// Disconnect with force
	if err := eng.DisconnectNetwork(context.Background(), NetworkDisconnectOptions{
		NetworkID:   "net-1",
		ContainerID: "ctr-1",
		Force:       true,
	}); err != nil {
		t.Fatalf("DisconnectNetwork failed: %v", err)
	}
	if gotMethod != "POST" || gotPath != "/networks/net-1/disconnect" {
		t.Fatalf("unexpected request %s %s", gotMethod, gotPath)
	}
	if gotBody["Force"] != true {
		t.Fatalf("Force = %v, want true", gotBody["Force"])
	}

	// 409 conflict maps to ErrContainerConflict
	status = http.StatusConflict
	respBody = `{"message":"endpoint already exists"}`
	err = eng.ConnectNetwork(context.Background(), NetworkConnectOptions{
		NetworkID:   "net-1",
		ContainerID: "ctr-1",
	})
	if !errors.Is(err, ErrContainerConflict) {
		t.Fatalf("409 error = %v, want ErrContainerConflict", err)
	}
}
