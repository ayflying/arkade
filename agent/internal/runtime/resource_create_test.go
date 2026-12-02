package runtime

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestResourceCreateNetworkVolumeAndTagImage(t *testing.T) {
	var gotNet dockerNetworkCreateReq
	var gotVol dockerVolumeCreateReq
	var gotTagPath, gotTagRepo, gotTagName string

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodPost && r.URL.Path == "/networks/create":
			if err := json.NewDecoder(r.Body).Decode(&gotNet); err != nil {
				t.Errorf("decode network create: %v", err)
			}
			w.WriteHeader(http.StatusCreated)
			_, _ = w.Write([]byte(`{"Id":"net-123456","Warning":""}`))
		case r.Method == http.MethodPost && r.URL.Path == "/volumes/create":
			if err := json.NewDecoder(r.Body).Decode(&gotVol); err != nil {
				t.Errorf("decode volume create: %v", err)
			}
			w.WriteHeader(http.StatusCreated)
			_, _ = w.Write([]byte(`{"Name":"app-data","Driver":"local","Mountpoint":"/var/lib/docker/volumes/app-data/_data"}`))
		case r.Method == http.MethodPost && r.URL.Path == "/images/sha256:abc123/tag":
			gotTagPath = r.URL.Path
			gotTagRepo = r.URL.Query().Get("repo")
			gotTagName = r.URL.Query().Get("tag")
			w.WriteHeader(http.StatusCreated)
		default:
			t.Errorf("unexpected request: %s %s", r.Method, r.URL.String())
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()

	c, err := newClient(srv.URL)
	if err != nil {
		t.Fatal(err)
	}
	eng := &engine{kind: KindDocker, endpoint: srv.URL, client: c}

	nres, err := eng.CreateNetwork(context.Background(), NetworkCreateOptions{
		Name:       "app-net",
		Driver:     "bridge",
		Subnet:     "172.30.10.0/24",
		Gateway:    "172.30.10.1",
		Internal:   true,
		Attachable: true,
		Labels:     map[string]string{"env": "test"},
	})
	if err != nil {
		t.Fatal(err)
	}
	if nres.ID != "net-123456" || gotNet.Name != "app-net" || gotNet.IPAM == nil || gotNet.IPAM.Config[0].Subnet != "172.30.10.0/24" {
		t.Fatalf("网络创建请求或结果不符: res=%+v req=%+v", nres, gotNet)
	}

	vres, err := eng.CreateVolume(context.Background(), VolumeCreateOptions{
		Name:   "app-data",
		Driver: "local",
		Labels: map[string]string{"team": "ops"},
	})
	if err != nil {
		t.Fatal(err)
	}
	if vres.Name != "app-data" || gotVol.Driver != "local" {
		t.Fatalf("存储卷创建结果不符: res=%+v req=%+v", vres, gotVol)
	}

	if err := eng.TagImage(context.Background(), "sha256:abc123", "registry.local/demo/app", "v1.2"); err != nil {
		t.Fatal(err)
	}
	if gotTagPath != "/images/sha256:abc123/tag" || gotTagRepo != "registry.local/demo/app" || gotTagName != "v1.2" {
		t.Fatalf("镜像打标签参数不符: path=%s repo=%s tag=%s", gotTagPath, gotTagRepo, gotTagName)
	}
}

func TestCreateNetworkConflictMapsToErrContainerConflict(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusConflict)
		_, _ = w.Write([]byte(`{"message":"network with name dup-net already exists"}`))
	}))
	defer srv.Close()

	c, err := newClient(srv.URL)
	if err != nil {
		t.Fatal(err)
	}
	eng := &engine{kind: KindDocker, endpoint: srv.URL, client: c}
	_, err = eng.CreateNetwork(context.Background(), NetworkCreateOptions{Name: "dup-net"})
	if !errors.Is(err, ErrContainerConflict) {
		t.Fatalf("409 冲突应包装 ErrContainerConflict，实际 err=%v", err)
	}
}
