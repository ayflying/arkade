package registry

import (
	"context"
	"errors"
	"strings"
	"sync"
	"testing"

	"arkade/hub/internal/store"
)

type memRepo struct {
	mu   sync.Mutex
	rows map[string]store.ImageRegistry
	seq  []string
}

func newMemRepo() *memRepo {
	return &memRepo{rows: map[string]store.ImageRegistry{}}
}

func (m *memRepo) ListImageRegistries(context.Context) ([]store.ImageRegistry, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := make([]store.ImageRegistry, 0, len(m.seq))
	for _, id := range m.seq {
		if r, ok := m.rows[id]; ok {
			out = append(out, r)
		}
	}
	return out, nil
}

func (m *memRepo) GetImageRegistry(_ context.Context, id string) (store.ImageRegistry, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	r, ok := m.rows[id]
	if !ok {
		return store.ImageRegistry{}, store.ErrNotFound
	}
	return r, nil
}

func (m *memRepo) SaveImageRegistry(_ context.Context, rec store.ImageRegistry, expectedVersion int64) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	for id, existing := range m.rows {
		if strings.EqualFold(existing.Name, rec.Name) && id != rec.ID {
			return store.ErrDuplicate
		}
	}
	if expectedVersion == 0 {
		rec.Version = 1
		m.rows[rec.ID] = rec
		m.seq = append(m.seq, rec.ID)
		return nil
	}
	cur, ok := m.rows[rec.ID]
	if !ok {
		return store.ErrNotFound
	}
	if cur.Version != expectedVersion {
		return store.ErrConflict
	}
	rec.Version = expectedVersion + 1
	m.rows[rec.ID] = rec
	return nil
}

func (m *memRepo) DeleteImageRegistry(_ context.Context, id string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if _, ok := m.rows[id]; !ok {
		return store.ErrNotFound
	}
	delete(m.rows, id)
	return nil
}

var testMasterKey = []byte("0123456789abcdef0123456789abcdef")

func TestRegistrySaveEncryptRetentionAndTargetGuard(t *testing.T) {
	repo := newMemRepo()
	svc, err := New(repo, testMasterKey)
	if err != nil {
		t.Fatal(err)
	}

	created, err := svc.Save(t.Context(), "", Input{
		Name:          "公司 Harbor",
		Kind:          KindHarbor,
		ServerAddress: "https://harbor.corp.local:8443/",
		Username:      "robot$deploy",
		Password:      "top-secret-pass",
		Enabled:       true,
	}, 0)
	if err != nil {
		t.Fatalf("创建失败: %v", err)
	}
	if !created.HasPassword || created.Version != 1 || created.ServerAddress != "harbor.corp.local:8443" {
		t.Fatalf("创建结果异常: %+v", created)
	}

	// 数据库里必须是密文，绝不含明文
	raw, _ := repo.GetImageRegistry(t.Context(), created.ID)
	if strings.Contains(raw.PasswordCiphertext, "top-secret-pass") || !strings.HasPrefix(raw.PasswordCiphertext, "v1:") {
		t.Fatalf("密文存储异常: %q", raw.PasswordCiphertext)
	}

	// 仅改名字、密码留空：保持原密码，版本递增
	updated, err := svc.Save(t.Context(), created.ID, Input{
		Name:          "公司 Harbor 主库",
		Kind:          KindHarbor,
		ServerAddress: "harbor.corp.local:8443",
		Username:      "robot$deploy",
		Enabled:       true,
	}, created.Version)
	if err != nil {
		t.Fatalf("留空密码更新失败: %v", err)
	}
	if updated.Version != 2 || !updated.HasPassword {
		t.Fatalf("留空更新后状态异常: %+v", updated)
	}

	// 换仓库地址但未重填密码：必须拒绝，防把旧密码发往新地址
	if _, err := svc.Save(t.Context(), created.ID, Input{
		Name:          "公司 Harbor 主库",
		Kind:          KindHarbor,
		ServerAddress: "evil.other.local",
		Username:      "robot$deploy",
		Enabled:       true,
	}, updated.Version); err == nil {
		t.Fatal("更换仓库地址未重填密码应被拒绝")
	}

	// 用错误主密钥解密必须报错
	otherSvc, _ := New(repo, []byte("fedcba9876543210fedcba9876543210"))
	if _, _, _, err := otherSvc.ResolveForImage(t.Context(), "harbor.corp.local:8443/app/api:1.0"); err == nil {
		t.Fatal("错误主密钥解密应失败")
	}

	// 正确主密钥能匹配并解密
	eff, auth, meta, err := svc.ResolveForImage(t.Context(), "harbor.corp.local:8443/app/api:1.0")
	if err != nil {
		t.Fatalf("解析凭据失败: %v", err)
	}
	if eff != "harbor.corp.local:8443/app/api:1.0" || auth == nil || auth.Password != "top-secret-pass" || meta.RegistryID != created.ID {
		t.Fatalf("解析结果异常: eff=%q auth=%+v meta=%+v", eff, auth, meta)
	}

	// CAS 冲突校验
	if _, err := svc.Save(t.Context(), created.ID, Input{
		Name:          "旧版本写",
		Kind:          KindHarbor,
		ServerAddress: "harbor.corp.local:8443",
		Username:      "robot$deploy",
		Enabled:       true,
	}, 1); !errors.Is(err, store.ErrConflict) {
		t.Fatalf("旧版本更新应返回 ErrConflict，实际 %v", err)
	}
}

func TestPrefixRewriteLongestMatchAndHostNormalization(t *testing.T) {
	repo := newMemRepo()
	svc, err := New(repo, testMasterKey)
	if err != nil {
		t.Fatal(err)
	}

	// Docker Hub 凭据
	_, err = svc.Save(t.Context(), "", Input{
		Name:          "Docker Hub",
		Kind:          KindDockerHub,
		ServerAddress: "index.docker.io",
		Username:      "dhuser",
		Password:      "dhpass",
		Enabled:       true,
	}, 0)
	if err != nil {
		t.Fatal(err)
	}

	// 短前缀镜像加速与长前缀私有镜像映射并存
	_, err = svc.Save(t.Context(), "", Input{
		Name:          "通用镜像代理",
		Kind:          KindCustom,
		ServerAddress: "mirror.local",
		RewritePrefix: "ghcr.io",
		RewriteTarget: "mirror.local/ghcr",
		Enabled:       true,
	}, 0)
	if err != nil {
		t.Fatal(err)
	}
	_, err = svc.Save(t.Context(), "", Input{
		Name:          "私有 ACR 映射",
		Kind:          KindACR,
		ServerAddress: "registry.cn-hangzhou.aliyuncs.com",
		Username:      "acr-user",
		Password:      "acr-pass",
		RewritePrefix: "ghcr.io/myorg",
		RewriteTarget: "registry.cn-hangzhou.aliyuncs.com/myorg",
		Enabled:       true,
	}, 0)
	if err != nil {
		t.Fatal(err)
	}

	// 最长前缀命中 ACR 并带上 ACR 凭据
	eff, auth, meta, err := svc.ResolveForImage(t.Context(), "ghcr.io/myorg/backend:v2")
	if err != nil {
		t.Fatal(err)
	}
	if eff != "registry.cn-hangzhou.aliyuncs.com/myorg/backend:v2" || auth == nil || auth.Username != "acr-user" || !meta.Rewritten {
		t.Fatalf("最长前缀映射与认证异常: eff=%q auth=%+v meta=%+v", eff, auth, meta)
	}

	// 普通 Docker Hub 简写镜像命中 Docker Hub 凭据
	eff2, auth2, _, err := svc.ResolveForImage(t.Context(), "nginx:1.27")
	if err != nil {
		t.Fatal(err)
	}
	if eff2 != "nginx:1.27" || auth2 == nil || auth2.ServerAddress != "docker.io" || auth2.Password != "dhpass" {
		t.Fatalf("Docker Hub 默认域名匹配失败: eff=%q auth=%+v", eff2, auth2)
	}
}

func TestResolveForComposeWithEnvSubstitution(t *testing.T) {
	repo := newMemRepo()
	svc, err := New(repo, testMasterKey)
	if err != nil {
		t.Fatal(err)
	}

	_, _ = svc.Save(t.Context(), "", Input{
		Name:          "Harbor",
		Kind:          KindHarbor,
		ServerAddress: "harbor.internal",
		Username:      "u1",
		Password:      "p1",
		Enabled:       true,
	}, 0)
	_, _ = svc.Save(t.Context(), "", Input{
		Name:          "未引用的 GHCR",
		Kind:          KindGHCR,
		ServerAddress: "ghcr.io",
		Username:      "u2",
		Password:      "p2",
		Enabled:       true,
	}, 0)

	composeYAML := `
services:
  api:
    image: ${REG_HOST}/team/api:${TAG:-latest}
  worker:
    image: harbor.internal/team/worker:1.2
  public:
    image: redis:7-alpine
`
	envContent := "REG_HOST=harbor.internal\nTAG=2.0\n"

	auths, metas, err := svc.ResolveForCompose(t.Context(), composeYAML, envContent)
	if err != nil {
		t.Fatalf("ResolveForCompose 失败: %v", err)
	}
	if len(auths) != 1 || auths[0].ServerAddress != "harbor.internal" || auths[0].Password != "p1" {
		t.Fatalf("应仅下发命中的 harbor.internal 凭据且去重，实际: %+v", auths)
	}
	if len(metas) != 1 || metas[0].RegistryName != "Harbor" {
		t.Fatalf("元信息异常: %+v", metas)
	}
}
