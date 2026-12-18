package k8s

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	"github.com/gorilla/websocket"
)

const (
	defaultRequestTimeout = 20 * time.Second
	maxResponseBodyBytes  = 16 << 20 // 单次 K8s JSON 列表响应硬上限 16 MiB
)

var (
	// ErrNotFound 表示 K8s 资源不存在（HTTP 404）。
	ErrNotFound = errors.New("k8s: 资源不存在")
	// ErrForbidden 表示集群 RBAC 权限不足（HTTP 403）。
	ErrForbidden = errors.New("k8s: 集群权限不足")
	// ErrConflict 表示资源冲突（HTTP 409）。
	ErrConflict = errors.New("k8s: 资源冲突")
	// ErrBadRequest 表示请求参数或清单不合法（HTTP 400 / 422）。
	ErrBadRequest = errors.New("k8s: 请求不合法")
)

// APIError 封装 kube-apiserver 返回的 Status 错误。
type APIError struct {
	StatusCode int
	Reason     string
	Message    string
}

func (e *APIError) Error() string {
	if e.Message != "" {
		return fmt.Sprintf("Kubernetes API 错误(HTTP %d): %s", e.StatusCode, e.Message)
	}
	return fmt.Sprintf("Kubernetes API 错误(HTTP %d)", e.StatusCode)
}

// Unwrap 允许调用方通过 errors.Is 匹配哨兵错误。
func (e *APIError) Unwrap() error {
	switch e.StatusCode {
	case http.StatusNotFound:
		return ErrNotFound
	case http.StatusForbidden, http.StatusUnauthorized:
		return ErrForbidden
	case http.StatusConflict:
		return ErrConflict
	case http.StatusBadRequest, http.StatusUnprocessableEntity:
		return ErrBadRequest
	default:
		return nil
	}
}

// Client 是轻量 Kubernetes API 客户端，并发安全。
type Client struct {
	cfg      *RestConfig
	httpc    *http.Client
	wsDialer *websocket.Dialer

	discMu    sync.RWMutex
	discCache map[string]apiResourceMeta // key: "<apiVersion>/<kind>"
}

// NewClient 基于 RestConfig 构造 K8s 客户端。
func NewClient(cfg *RestConfig) (*Client, error) {
	if cfg == nil || strings.TrimSpace(cfg.Server) == "" {
		return nil, errors.New("k8s: server 地址不能为空")
	}
	tr := &http.Transport{
		Proxy: http.ProxyFromEnvironment,
		DialContext: (&net.Dialer{
			Timeout:   8 * time.Second,
			KeepAlive: 30 * time.Second,
		}).DialContext,
		TLSClientConfig:       cfg.TLSConfig,
		TLSHandshakeTimeout:   8 * time.Second,
		MaxIdleConns:          32,
		IdleConnTimeout:       60 * time.Second,
		ExpectContinueTimeout: 1 * time.Second,
	}
	return &Client{
		cfg: cfg,
		httpc: &http.Client{
			Transport: tr,
			Timeout:   defaultRequestTimeout,
		},
		wsDialer: &websocket.Dialer{
			Proxy:            http.ProxyFromEnvironment,
			HandshakeTimeout: 10 * time.Second,
			TLSClientConfig:  cfg.TLSConfig,
		},
		discCache: make(map[string]apiResourceMeta),
	}, nil
}

// Endpoint 返回脱敏后的接入端点说明。
func (c *Client) Endpoint() string {
	if c == nil || c.cfg == nil {
		return ""
	}
	return c.cfg.EndpointLabel
}

// VersionInfo 表示 kube-apiserver /version 的核心信息。
type VersionInfo struct {
	GitVersion   string `json:"gitVersion"`
	Major        string `json:"major"`
	Minor        string `json:"minor"`
	Platform     string `json:"platform"`
	Distribution string `json:"-"` // k3s / kubernetes
}

// ProbeVersion 调用 /version 校验集群可达性并识别 K3s 与标准 K8s。
func (c *Client) ProbeVersion(ctx context.Context) (VersionInfo, error) {
	var v VersionInfo
	if err := c.getJSON(ctx, "/version", &v); err != nil {
		return VersionInfo{}, err
	}
	if strings.Contains(strings.ToLower(v.GitVersion), "k3s") {
		v.Distribution = "k3s"
	} else {
		v.Distribution = "kubernetes"
	}
	return v, nil
}

func (c *Client) applyAuthHeaders(h http.Header) {
	if c.cfg.BearerToken != "" {
		h.Set("Authorization", "Bearer "+c.cfg.BearerToken)
	} else if c.cfg.Username != "" {
		raw := base64.StdEncoding.EncodeToString([]byte(c.cfg.Username + ":" + c.cfg.Password))
		h.Set("Authorization", "Basic "+raw)
	}
}

func (c *Client) doRaw(ctx context.Context, method, path, contentType, accept string, body []byte) ([]byte, error) {
	var rdr io.Reader
	if body != nil {
		rdr = bytes.NewReader(body)
	}
	req, err := http.NewRequestWithContext(ctx, method, c.cfg.Server+path, rdr)
	if err != nil {
		return nil, err
	}
	c.applyAuthHeaders(req.Header)
	if contentType != "" {
		req.Header.Set("Content-Type", contentType)
	}
	if accept != "" {
		req.Header.Set("Accept", accept)
	} else {
		req.Header.Set("Accept", "application/json")
	}

	resp, err := c.httpc.Do(req)
	if err != nil {
		return nil, err
	}
	defer func() { _ = resp.Body.Close() }()

	data, err := io.ReadAll(io.LimitReader(resp.Body, maxResponseBodyBytes+1))
	if err != nil {
		return nil, err
	}
	if len(data) > maxResponseBodyBytes {
		return nil, errors.New("k8s: 集群响应超过 16MiB 大小上限")
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, parseAPIError(resp.StatusCode, data)
	}
	return data, nil
}

func parseAPIError(status int, body []byte) error {
	var st struct {
		Reason  string `json:"reason"`
		Message string `json:"message"`
	}
	_ = json.Unmarshal(body, &st)
	msg := strings.TrimSpace(st.Message)
	if msg == "" {
		msg = strings.TrimSpace(string(body))
		if len(msg) > 256 {
			msg = msg[:256]
		}
	}
	return &APIError{StatusCode: status, Reason: st.Reason, Message: msg}
}

func (c *Client) getJSON(ctx context.Context, path string, out any) error {
	data, err := c.doRaw(ctx, http.MethodGet, path, "", "application/json", nil)
	if err != nil {
		return err
	}
	if out == nil {
		return nil
	}
	return json.Unmarshal(data, out)
}

func (c *Client) getText(ctx context.Context, path string) (string, error) {
	data, err := c.doRaw(ctx, http.MethodGet, path, "", "text/plain, */*", nil)
	if err != nil {
		return "", err
	}
	return string(data), nil
}

func (c *Client) patchJSON(ctx context.Context, path, contentType string, payload any, out any) error {
	raw, err := json.Marshal(payload)
	if err != nil {
		return err
	}
	data, err := c.doRaw(ctx, http.MethodPatch, path, contentType, "application/json", raw)
	if err != nil {
		return err
	}
	if out == nil {
		return nil
	}
	return json.Unmarshal(data, out)
}

func (c *Client) deleteJSON(ctx context.Context, path string) error {
	_, err := c.doRaw(ctx, http.MethodDelete, path, "", "application/json", nil)
	return err
}

func (c *Client) wsURL(path string, query url.Values) (string, error) {
	u, err := url.Parse(c.cfg.Server)
	if err != nil {
		return "", err
	}
	switch u.Scheme {
	case "https":
		u.Scheme = "wss"
	case "http":
		u.Scheme = "ws"
	}
	u.Path = strings.TrimRight(u.Path, "/") + path
	u.RawQuery = query.Encode()
	return u.String(), nil
}
