package runtime

import (
	"context"
	"errors"
	"net/http"
	"slices"
	"strings"
	"testing"
)

func TestListImagesAssociatesByIDNotTag(t *testing.T) {
	e := newTestEngine(t, func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case pathImages:
			_, _ = w.Write([]byte(`[
			{"Id":"sha256:new","RepoTags":["app:latest"]},
			{"Id":"sha256:old","RepoTags":["<none>:<none>"],"RepoDigests":["app@sha256:manifest"]},
			{"Id":"sha256:idle","RepoTags":["<none>:<none>"]}
			]`))
		case pathContainers:
			if r.URL.Query().Get("all") != "1" {
				t.Error("必须包含停止的容器")
			}
			_, _ = w.Write([]byte(`[
			{"Names":["/worker"],"Image":"app:latest","ImageID":"sha256:old","State":"exited"},
			{"Names":["/web"],"Image":"app:latest","ImageID":"old","State":"running"}
			]`))
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	})
	images, err := e.ListImages(context.Background())
	if err != nil || len(images) != 3 {
		t.Fatalf("读取镜像失败：%v，数量 %d", err, len(images))
	}
	if got := images[0]; !slices.Equal(got.Tags, []string{"app:latest"}) || got.ContainerNames == nil || len(got.ContainerNames) != 0 || got.Dangling {
		t.Fatalf("带标签未引用的镜像识别错误：%+v", got)
	}
	if got := images[1]; !slices.Equal(got.Repositories, []string{"app"}) || !slices.Equal(got.ContainerNames, []string{"web", "worker"}) || got.Dangling {
		t.Fatalf("旧镜像的仓库或引用识别错误：%+v", got)
	}
	if got := images[2]; !got.Dangling || got.ContainerNames == nil {
		t.Fatalf("悬空镜像识别错误：%+v", got)
	}
}

func TestListImagesUnknownUsageIsNotDangling(t *testing.T) {
	e := newTestEngine(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == pathImages {
			_, _ = w.Write([]byte(`[{"Id":"sha256:old"}]`))
			return
		}
		w.WriteHeader(http.StatusServiceUnavailable)
	})
	images, err := e.ListImages(context.Background())
	if err != nil || len(images) != 1 || images[0].ContainerNames != nil || images[0].Dangling {
		t.Fatalf("无法确认引用时不能视为可清理：%+v，%v", images, err)
	}
}

func TestRemoveImageUsesImageEndpointNotListEndpoint(t *testing.T) {
	var gotMethod, gotPath, gotEscapedPath, gotForce string
	e := newTestEngine(t, func(w http.ResponseWriter, r *http.Request) {
		gotMethod = r.Method
		gotPath = r.URL.Path
		gotEscapedPath = r.URL.EscapedPath()
		gotForce = r.URL.Query().Get("force")
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(`[{"Deleted":"sha256:0789306de2d1"}]`))
	})

	if err := e.RemoveImage(context.Background(), "sha256:0789306de2d1", false); err != nil {
		t.Fatalf("普通删除镜像失败：%v", err)
	}
	if gotMethod != http.MethodDelete {
		t.Fatalf("期望 DELETE，实际 %s", gotMethod)
	}
	// 回归防护：曾误用 pathImages（/images/json）拼接，导致所有镜像删除均 404。
	if gotPath != "/images/sha256:0789306de2d1" || strings.HasPrefix(gotPath, "/images/json/") {
		t.Fatalf("删除路径错误：got=%q", gotPath)
	}
	if gotForce != "" {
		t.Fatalf("非强制删除不应携带 force 参数，实际 %q", gotForce)
	}

	if err := e.RemoveImage(context.Background(), "registry.local/team/app:v1", true); err != nil {
		t.Fatalf("强制删除带斜杠标签镜像失败：%v", err)
	}
	if gotEscapedPath != "/images/registry.local%2Fteam%2Fapp:v1" {
		t.Fatalf("镜像引用路径转义错误：got=%q", gotEscapedPath)
	}
	if gotForce != "1" {
		t.Fatalf("强制删除应携带 force=1，实际 %q", gotForce)
	}
}

func TestRemoveImageErrors(t *testing.T) {
	e := newTestEngine(t, func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/images/sha256:missing":
			w.WriteHeader(http.StatusNotFound)
			_, _ = w.Write([]byte(`{"message":"No such image"}`))
		case "/images/sha256:busy":
			w.WriteHeader(http.StatusConflict)
			_, _ = w.Write([]byte(`{"message":"image is being used by running container"}`))
		default:
			t.Fatalf("收到意外路径：%s %s", r.Method, r.URL.Path)
		}
	})

	if err := e.RemoveImage(context.Background(), "   ", false); err == nil {
		t.Fatal("空镜像 ID 应返回校验错误")
	}
	if err := e.RemoveImage(context.Background(), "sha256:missing", false); !errors.Is(err, ErrNotFound) {
		t.Fatalf("404 应映射为 ErrNotFound，实际 %v", err)
	}
	if err := e.RemoveImage(context.Background(), "sha256:busy", false); err == nil || !strings.Contains(err.Error(), "正被使用") {
		t.Fatalf("409 应返回占用冲突提示，实际 %v", err)
	}
}
