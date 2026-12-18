// Package k8s 实现轻量原生 Kubernetes / K3s 客户端（不依赖 k8s.io/client-go）。
//
// 为什么不引 client-go：
//   - hub/go.mod 直接依赖 arkade/agent（内嵌本地执行器），引入 client-go 会让 Hub 与 Agent
//     两个静态二进制同时增大 20~30MiB 并带入数百个间接依赖；
//   - Arkade 所需的 K8s 能力（REST 资源读写、Server-Side Apply、WebSocket Exec 终端）
//     全部只需标准库 net/http + crypto/tls + 已有 gorilla/websocket + yaml.v3 即可完整覆盖。
package k8s

import (
	"crypto/tls"
	"crypto/x509"
	"encoding/base64"
	"errors"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"strings"

	"gopkg.in/yaml.v3"
)

const (
	// DefaultK3sKubeconfig 是 K3s 在宿主机上的默认 kubeconfig 路径。
	DefaultK3sKubeconfig = "/etc/rancher/k3s/k3s.yaml"

	inClusterTokenPath = "/var/run/secrets/kubernetes.io/serviceaccount/token"
	inClusterCAPath    = "/var/run/secrets/kubernetes.io/serviceaccount/ca.crt"

	// StackLabelKey 标记由 Arkade YAML 编排部署的 K8s 资源归属，便于按应用分组查询与卸载。
	StackLabelKey = "arkade.io/stack"
)

// RestConfig 描述连接 kube-apiserver 所需的全部凭据与传输参数。
type RestConfig struct {
	Server        string // 如 https://127.0.0.1:6443
	EndpointLabel string // 脱敏后的来源描述，用于 Agent 上报展示
	BearerToken   string
	Username      string
	Password      string
	TLSConfig     *tls.Config
}

// InClusterAvailable 判断当前进程是否运行在 Kubernetes Pod 内（带挂载的 ServiceAccount）。
func InClusterAvailable() bool {
	if strings.TrimSpace(os.Getenv("KUBERNETES_SERVICE_HOST")) == "" ||
		strings.TrimSpace(os.Getenv("KUBERNETES_SERVICE_PORT")) == "" {
		return false
	}
	_, err := os.Stat(inClusterTokenPath)
	return err == nil
}

// LoadConfig 按优先级加载 K8s 连接配置：
//  1. 显式 kubeconfigPath 参数；
//  2. 进程运行在集群内（In-Cluster ServiceAccount）；
//  3. KUBECONFIG 环境变量（取第一个存在的文件）；
//  4. K3s 默认宿主机路径 /etc/rancher/k3s/k3s.yaml；
//  5. 用户家目录 ~/.kube/config。
func LoadConfig(kubeconfigPath string) (*RestConfig, error) {
	if p := strings.TrimSpace(kubeconfigPath); p != "" {
		return LoadFromKubeconfigFile(p)
	}
	if InClusterAvailable() {
		return LoadInCluster()
	}
	if envPath := strings.TrimSpace(os.Getenv("KUBECONFIG")); envPath != "" {
		for _, part := range filepath.SplitList(envPath) {
			part = strings.TrimSpace(part)
			if part == "" {
				continue
			}
			if _, err := os.Stat(part); err == nil {
				return LoadFromKubeconfigFile(part)
			}
		}
	}
	if _, err := os.Stat(DefaultK3sKubeconfig); err == nil {
		return LoadFromKubeconfigFile(DefaultK3sKubeconfig)
	}
	if home, err := os.UserHomeDir(); err == nil && home != "" {
		p := filepath.Join(home, ".kube", "config")
		if _, err := os.Stat(p); err == nil {
			return LoadFromKubeconfigFile(p)
		}
	}
	return nil, errors.New("未找到可用的 Kubernetes 集群配置（In-Cluster ServiceAccount / KUBECONFIG / k3s.yaml）")
}

// LoadInCluster 从 Pod 挂载的 ServiceAccount 加载集群内连接配置。
func LoadInCluster() (*RestConfig, error) {
	host := strings.TrimSpace(os.Getenv("KUBERNETES_SERVICE_HOST"))
	port := strings.TrimSpace(os.Getenv("KUBERNETES_SERVICE_PORT"))
	if host == "" || port == "" {
		return nil, errors.New("缺少 KUBERNETES_SERVICE_HOST / KUBERNETES_SERVICE_PORT 环境变量")
	}
	tokenBytes, err := os.ReadFile(inClusterTokenPath)
	if err != nil {
		return nil, fmt.Errorf("读取 ServiceAccount 令牌失败: %w", err)
	}
	caBytes, err := os.ReadFile(inClusterCAPath)
	if err != nil {
		return nil, fmt.Errorf("读取集群 CA 证书失败: %w", err)
	}
	pool := x509.NewCertPool()
	if !pool.AppendCertsFromPEM(caBytes) {
		return nil, errors.New("解析集群 CA 证书失败")
	}
	server := "https://" + net.JoinHostPort(host, port)
	return &RestConfig{
		Server:        server,
		EndpointLabel: "in-cluster (" + server + ")",
		BearerToken:   strings.TrimSpace(string(tokenBytes)),
		TLSConfig: &tls.Config{
			MinVersion: tls.VersionTLS12,
			RootCAs:    pool,
		},
	}, nil
}

// LoadFromKubeconfigFile 读取并解析 kubeconfig YAML 文件。
func LoadFromKubeconfigFile(path string) (*RestConfig, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("读取 kubeconfig 失败(%s): %w", path, err)
	}
	cfg, err := ParseKubeconfig(data, filepath.Dir(path))
	if err != nil {
		return nil, fmt.Errorf("解析 kubeconfig 失败(%s): %w", path, err)
	}
	cfg.EndpointLabel = path
	return cfg, nil
}

type kubeconfigDoc struct {
	CurrentContext string `yaml:"current-context"`
	Clusters       []struct {
		Name    string `yaml:"name"`
		Cluster struct {
			Server                   string `yaml:"server"`
			CertificateAuthority     string `yaml:"certificate-authority"`
			CertificateAuthorityData string `yaml:"certificate-authority-data"`
			InsecureSkipTLSVerify    bool   `yaml:"insecure-skip-tls-verify"`
		} `yaml:"cluster"`
	} `yaml:"clusters"`
	Contexts []struct {
		Name    string `yaml:"name"`
		Context struct {
			Cluster string `yaml:"cluster"`
			User    string `yaml:"user"`
		} `yaml:"context"`
	} `yaml:"contexts"`
	Users []struct {
		Name string `yaml:"name"`
		User struct {
			Token                 string `yaml:"token"`
			TokenFile             string `yaml:"tokenFile"`
			Username              string `yaml:"username"`
			Password              string `yaml:"password"`
			ClientCertificate     string `yaml:"client-certificate"`
			ClientCertificateData string `yaml:"client-certificate-data"`
			ClientKey             string `yaml:"client-key"`
			ClientKeyData         string `yaml:"client-key-data"`
		} `yaml:"user"`
	} `yaml:"users"`
}

// ParseKubeconfig 解析 kubeconfig YAML 字节流（baseDir 用于解析相对证书路径）。
func ParseKubeconfig(data []byte, baseDir string) (*RestConfig, error) {
	var doc kubeconfigDoc
	if err := yaml.Unmarshal(data, &doc); err != nil {
		return nil, err
	}
	if len(doc.Clusters) == 0 {
		return nil, errors.New("kubeconfig 缺少 clusters 定义")
	}

	clusterName := doc.Clusters[0].Name
	userName := ""
	if len(doc.Users) > 0 {
		userName = doc.Users[0].Name
	}
	ctxName := strings.TrimSpace(doc.CurrentContext)
	if ctxName == "" && len(doc.Contexts) > 0 {
		ctxName = doc.Contexts[0].Name
	}
	for _, c := range doc.Contexts {
		if c.Name == ctxName {
			if c.Context.Cluster != "" {
				clusterName = c.Context.Cluster
			}
			if c.Context.User != "" {
				userName = c.Context.User
			}
			break
		}
	}

	var server string
	var caFile, caData string
	var insecure bool
	foundCluster := false
	for _, cl := range doc.Clusters {
		if cl.Name == clusterName {
			server = strings.TrimRight(strings.TrimSpace(cl.Cluster.Server), "/")
			caFile = cl.Cluster.CertificateAuthority
			caData = cl.Cluster.CertificateAuthorityData
			insecure = cl.Cluster.InsecureSkipTLSVerify
			foundCluster = true
			break
		}
	}
	if !foundCluster || server == "" {
		return nil, fmt.Errorf("未找到集群 %q 或 server 地址为空", clusterName)
	}

	tlsCfg := &tls.Config{
		MinVersion:         tls.VersionTLS12,
		InsecureSkipVerify: insecure, //nolint:gosec // 尊重 kubeconfig 显式配置
	}
	if !insecure {
		caPEM, err := loadCertMaterial(caData, caFile, baseDir)
		if err != nil {
			return nil, fmt.Errorf("加载集群 CA 失败: %w", err)
		}
		if len(caPEM) > 0 {
			pool := x509.NewCertPool()
			if !pool.AppendCertsFromPEM(caPEM) {
				return nil, errors.New("集群 CA 证书不是合法 PEM 格式")
			}
			tlsCfg.RootCAs = pool
		}
	}

	out := &RestConfig{
		Server:        server,
		EndpointLabel: server,
		TLSConfig:     tlsCfg,
	}

	for _, u := range doc.Users {
		if u.Name != userName {
			continue
		}
		out.BearerToken = strings.TrimSpace(u.User.Token)
		if out.BearerToken == "" && strings.TrimSpace(u.User.TokenFile) != "" {
			if raw, err := os.ReadFile(resolveRelPath(u.User.TokenFile, baseDir)); err == nil {
				out.BearerToken = strings.TrimSpace(string(raw))
			}
		}
		out.Username = u.User.Username
		out.Password = u.User.Password

		certPEM, err := loadCertMaterial(u.User.ClientCertificateData, u.User.ClientCertificate, baseDir)
		if err != nil {
			return nil, fmt.Errorf("加载客户端证书失败: %w", err)
		}
		keyPEM, err := loadCertMaterial(u.User.ClientKeyData, u.User.ClientKey, baseDir)
		if err != nil {
			return nil, fmt.Errorf("加载客户端私钥失败: %w", err)
		}
		if len(certPEM) > 0 && len(keyPEM) > 0 {
			pair, err := tls.X509KeyPair(certPEM, keyPEM)
			if err != nil {
				return nil, fmt.Errorf("解析客户端证书密钥对失败: %w", err)
			}
			tlsCfg.Certificates = []tls.Certificate{pair}
		}
		break
	}
	return out, nil
}

func loadCertMaterial(b64Data, filePath, baseDir string) ([]byte, error) {
	if s := strings.TrimSpace(b64Data); s != "" {
		return base64.StdEncoding.DecodeString(s)
	}
	if p := strings.TrimSpace(filePath); p != "" {
		return os.ReadFile(resolveRelPath(p, baseDir))
	}
	return nil, nil
}

func resolveRelPath(p, baseDir string) string {
	if filepath.IsAbs(p) || baseDir == "" {
		return p
	}
	return filepath.Join(baseDir, p)
}
