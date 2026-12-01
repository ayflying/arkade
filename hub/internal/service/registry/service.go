// Package registry 管理 Hub 侧的镜像仓库统一授权配置、密文加解密与短期凭据匹配。
//
// 安全边界：
//   - 密码/访问令牌采用 32 字节持久化主密钥经 AES-256-GCM 加密落库，AAD 绑定记录 ID；
//   - 对外视图（View）永不回显明文密码，仅返回 has_password；
//   - 修改仓库地址或账号时，禁止静默携带旧密码打向新目标（必须重新填写密码或显式清除）；
//   - 匹配出的短期凭据只供当次下发，由 Agent 内存透传并立即释放。
package registry

import (
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"encoding/base64"
	"encoding/hex"
	"strings"
	"time"

	"arkade/hub/internal/store"
	"github.com/gogf/gf/v2/errors/gerror"
)

// 支持的镜像仓库类型标识（仅用于前端展示与默认地址引导，认证均按标准 Registry 协议执行）。
const (
	KindDockerHub = "dockerhub"
	KindGHCR      = "ghcr"
	KindHarbor    = "harbor"
	KindACR       = "acr"
	KindTCR       = "tcr"
	KindCustom    = "custom"
)

// Repository 定义镜像仓库持久化依赖，便于无库单元测试与真实 PG 存储切换。
type Repository interface {
	ListImageRegistries(ctx context.Context) ([]store.ImageRegistry, error)
	GetImageRegistry(ctx context.Context, id string) (store.ImageRegistry, error)
	SaveImageRegistry(ctx context.Context, rec store.ImageRegistry, expectedVersion int64) error
	DeleteImageRegistry(ctx context.Context, id string) error
}

// Service 提供镜像仓库配置 CRUD 与按镜像/编排匹配短期凭据的能力。
type Service struct {
	repo Repository
	aead cipher.AEAD
}

// Error 表示可安全回显给调用方的业务校验错误。
type Error struct {
	Code    string
	Message string
}

func (e *Error) Error() string     { return e.Message }
func invalid(message string) error { return &Error{Code: "bad_request", Message: message} }

// Input 是创建或更新镜像仓库的输入载荷。
type Input struct {
	Name          string
	Kind          string
	ServerAddress string
	Username      string
	// Password 非空表示写入/替换密码；留空且 ClearPassword=false 表示保持原密码不变。
	Password      string
	ClearPassword bool
	RewritePrefix string
	RewriteTarget string
	Enabled       bool
}

// View 是面向前端 API 的脱敏视图，永不包含明文或密文密码。
type View struct {
	ID            string `json:"id"`
	Name          string `json:"name"`
	Kind          string `json:"kind"`
	ServerAddress string `json:"server_address"`
	Username      string `json:"username"`
	HasPassword   bool   `json:"has_password"`
	RewritePrefix string `json:"rewrite_prefix"`
	RewriteTarget string `json:"rewrite_target"`
	Enabled       bool   `json:"enabled"`
	Version       int64  `json:"version"`
	CreatedAt     int64  `json:"created_at"`
	UpdatedAt     int64  `json:"updated_at"`
}

// New 构造镜像仓库授权服务。key 必须为 32 字节（复用 Hub settings.key）。
func New(repo Repository, key []byte) (*Service, error) {
	if len(key) != 32 {
		return nil, gerror.New("镜像仓库加密主密钥必须为 32 字节")
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, err
	}
	aead, err := cipher.NewGCM(block)
	if err != nil {
		return nil, err
	}
	return &Service{repo: repo, aead: aead}, nil
}

func viewOf(r store.ImageRegistry) View {
	return View{
		ID:            r.ID,
		Name:          r.Name,
		Kind:          r.Kind,
		ServerAddress: r.ServerAddress,
		Username:      r.Username,
		HasPassword:   r.PasswordCiphertext != "",
		RewritePrefix: r.RewritePrefix,
		RewriteTarget: r.RewriteTarget,
		Enabled:       r.Enabled,
		Version:       r.Version,
		CreatedAt:     r.CreatedAt.Unix(),
		UpdatedAt:     r.UpdatedAt.Unix(),
	}
}

func (s *Service) seal(id, plain string) (string, error) {
	if plain == "" {
		return "", nil
	}
	nonce := make([]byte, s.aead.NonceSize())
	if _, err := rand.Read(nonce); err != nil {
		return "", err
	}
	aad := []byte("arkade.image_registry.v1:" + id)
	return "v1:" + base64.RawStdEncoding.EncodeToString(s.aead.Seal(nonce, nonce, []byte(plain), aad)), nil
}

func (s *Service) unseal(id, cipherText string) (string, error) {
	if cipherText == "" {
		return "", nil
	}
	if !strings.HasPrefix(cipherText, "v1:") {
		return "", gerror.New("镜像仓库凭据密文格式无效")
	}
	raw, err := base64.RawStdEncoding.DecodeString(strings.TrimPrefix(cipherText, "v1:"))
	if err != nil || len(raw) < s.aead.NonceSize() {
		return "", gerror.New("镜像仓库凭据密文格式无效")
	}
	n := s.aead.NonceSize()
	aad := []byte("arkade.image_registry.v1:" + id)
	plain, err := s.aead.Open(nil, raw[:n], raw[n:], aad)
	if err != nil {
		return "", gerror.New("镜像仓库凭据无法解密，请恢复原主密钥")
	}
	return string(plain), nil
}

// List 返回全部镜像仓库的脱敏视图列表。
func (s *Service) List(ctx context.Context) ([]View, error) {
	rows, err := s.repo.ListImageRegistries(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]View, 0, len(rows))
	for _, r := range rows {
		out = append(out, viewOf(r))
	}
	return out, nil
}

// Save 创建（id == "" 且 expectedVersion == 0）或更新（expectedVersion > 0）镜像仓库配置。
func (s *Service) Save(ctx context.Context, id string, in Input, expectedVersion int64) (View, error) {
	now := time.Now().UTC()
	var rec store.ImageRegistry
	if id == "" {
		if expectedVersion != 0 {
			return View{}, invalid("创建镜像仓库不接受已有版本号")
		}
		var b [12]byte
		if _, err := rand.Read(b[:]); err != nil {
			return View{}, err
		}
		rec.ID = "reg-" + hex.EncodeToString(b[:])
		rec.CreatedAt = now
	} else {
		if expectedVersion <= 0 {
			return View{}, invalid("更新镜像仓库必须提供当前版本号")
		}
		existing, err := s.repo.GetImageRegistry(ctx, id)
		if err != nil {
			return View{}, err
		}
		rec = existing
	}

	name := strings.TrimSpace(in.Name)
	if name == "" || len([]rune(name)) > 80 || strings.ContainsAny(name, "\r\n\x00") {
		return View{}, invalid("仓库名称必须为 1 到 80 个有效字符")
	}
	kind := normalizeKind(in.Kind)
	if kind == "" {
		return View{}, invalid("不支持的镜像仓库类型")
	}
	server, err := normalizeServerAddress(in.ServerAddress)
	if err != nil {
		return View{}, invalid(err.Error())
	}
	username := strings.TrimSpace(in.Username)
	if len(username) > 256 || strings.ContainsAny(username, "\r\n\x00") {
		return View{}, invalid("用户名长度或格式无效")
	}
	if len(in.Password) > 4096 || strings.ContainsRune(in.Password, '\x00') {
		return View{}, invalid("密码或令牌长度或格式无效")
	}
	if in.ClearPassword && in.Password != "" {
		return View{}, invalid("填写新密码与清除密码不能同时启用")
	}
	prefix, target, err := normalizeRewriteRule(in.RewritePrefix, in.RewriteTarget)
	if err != nil {
		return View{}, invalid(err.Error())
	}

	// 密码绑定原仓库地址与账号，更换目标时绝不静默沿用旧密文发往新地址。
	if id != "" && rec.PasswordCiphertext != "" && !in.ClearPassword && in.Password == "" {
		if !strings.EqualFold(rec.ServerAddress, server) || rec.Username != username {
			return View{}, invalid("更换仓库地址或用户名时，必须重新填写密码或明确勾选清除密码")
		}
	}

	cipherText := rec.PasswordCiphertext
	switch {
	case in.ClearPassword:
		cipherText = ""
	case in.Password != "":
		sealed, serr := s.seal(rec.ID, in.Password)
		if serr != nil {
			return View{}, serr
		}
		cipherText = sealed
	}
	// 无密码且未配置前缀映射时，若还给了用户名则提示补齐密码（避免保存半残凭据）。
	if username != "" && cipherText == "" {
		return View{}, invalid("填写用户名时必须同时提供密码或访问令牌")
	}
	if username == "" && cipherText != "" {
		return View{}, invalid("填写密码或访问令牌时必须同时提供用户名")
	}

	rec.Name = name
	rec.Kind = kind
	rec.ServerAddress = server
	rec.Username = username
	rec.PasswordCiphertext = cipherText
	rec.RewritePrefix = prefix
	rec.RewriteTarget = target
	rec.Enabled = in.Enabled
	rec.UpdatedAt = now

	if err := s.repo.SaveImageRegistry(ctx, rec, expectedVersion); err != nil {
		return View{}, err
	}
	rec.Version = expectedVersion + 1
	return viewOf(rec), nil
}

// Delete 按 ID 删除镜像仓库配置。
func (s *Service) Delete(ctx context.Context, id string) error {
	id = strings.TrimSpace(id)
	if id == "" {
		return invalid("镜像仓库 ID 不能为空")
	}
	return s.repo.DeleteImageRegistry(ctx, id)
}

func normalizeKind(raw string) string {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "", KindCustom:
		return KindCustom
	case KindDockerHub:
		return KindDockerHub
	case KindGHCR:
		return KindGHCR
	case KindHarbor:
		return KindHarbor
	case KindACR:
		return KindACR
	case KindTCR:
		return KindTCR
	default:
		return ""
	}
}

func normalizeServerAddress(raw string) (string, error) {
	s := strings.TrimSpace(raw)
	if s == "" {
		return "", gerror.New("仓库地址不能为空")
	}
	if strings.ContainsAny(s, " \t\r\n\x00@?#/\\") {
		// 先剥掉合法的 https:// 或 http:// 前缀与末尾斜杠后再校验
		cleaned := strings.TrimPrefix(s, "https://")
		cleaned = strings.TrimPrefix(cleaned, "http://")
		cleaned = strings.TrimSuffix(cleaned, "/")
		if cleaned == "" || strings.ContainsAny(cleaned, " \t\r\n\x00@?#\\") {
			return "", gerror.New("仓库地址格式无效，请填写域名或主机:端口（例如 ghcr.io、registry.cn-hangzhou.aliyuncs.com）")
		}
		// Docker Hub 兼容写法 index.docker.io/v1 规范为 docker.io
		if strings.EqualFold(cleaned, "index.docker.io/v1") {
			return "docker.io", nil
		}
		if strings.Contains(cleaned, "/") {
			return "", gerror.New("仓库地址只填写域名或主机:端口，不要包含路径（路径映射请填在前缀规则里）")
		}
		s = cleaned
	}
	s = strings.ToLower(strings.TrimSuffix(s, "/"))
	switch s {
	case "index.docker.io", "registry-1.docker.io":
		return "docker.io", nil
	}
	if len(s) > 253 {
		return "", gerror.New("仓库地址过长")
	}
	return s, nil
}

func normalizeRewriteRule(rawPrefix, rawTarget string) (string, string, error) {
	p := strings.TrimSpace(rawPrefix)
	t := strings.TrimSpace(rawTarget)
	if p == "" && t == "" {
		return "", "", nil
	}
	if p == "" || t == "" {
		return "", "", gerror.New("镜像前缀映射必须同时填写「匹配前缀」和「替换目标」")
	}
	for _, v := range []string{p, t} {
		if len(v) > 256 || strings.ContainsAny(v, " \t\r\n\x00@?#\\") || strings.Contains(v, "://") {
			return "", "", gerror.New("镜像前缀映射格式无效，不能包含协议头、空格或控制字符")
		}
	}
	p = strings.Trim(p, "/")
	t = strings.Trim(t, "/")
	if p == "" || t == "" {
		return "", "", gerror.New("镜像前缀映射不能为空斜杠")
	}
	return p, t, nil
}
