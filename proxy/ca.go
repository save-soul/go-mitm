// Package proxy 提供 MITM 代理的核心功能
package proxy

import (
	"crypto"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/pem"
	"fmt"
	"math/big"
	"net"
	"os"
	"strings"
	"sync"
	"time"
)

// CACert 表示 CA 证书及相关信息
type CACert struct {
	Cert       *x509.Certificate
	PrivateKey crypto.PrivateKey
	Pool       *x509.CertPool
}

// LoadCA 从文件加载 CA 证书和私钥
func LoadCA(certFile, keyFile string) (*CACert, error) {
	caTLSCert, err := tls.LoadX509KeyPair(certFile, keyFile)
	if err != nil {
		return nil, fmt.Errorf("加载 CA 证书/密钥失败: %v", err)
	}
	caCert, err := x509.ParseCertificate(caTLSCert.Certificate[0])
	if err != nil {
		return nil, fmt.Errorf("解析 CA 证书失败: %v", err)
	}
	pool := x509.NewCertPool()
	pool.AddCert(caCert)
	return &CACert{
		Cert:       caCert,
		PrivateKey: caTLSCert.PrivateKey,
		Pool:       pool,
	}, nil
}

// cachedCert 缓存中的证书条目，带过期时间
type cachedCert struct {
	cert     *tls.Certificate
	expireAt time.Time
}

var certCache sync.Map

const certCacheCleanupInterval = 1 * time.Hour
const certCacheTTL = 12 * time.Hour

// init 启动证书缓存清理协程
func init() {
	go func() {
		ticker := time.NewTicker(certCacheCleanupInterval)
		defer ticker.Stop()
		for range ticker.C {
			cleanCertCache()
		}
	}()
}

// cleanCertCache 清理过期的证书缓存
func cleanCertCache() {
	var deleteKeys []string
	certCache.Range(func(key, value interface{}) bool {
		entry := value.(cachedCert)
		if time.Now().After(entry.expireAt) {
			deleteKeys = append(deleteKeys, key.(string))
		}
		return true
	})
	for _, k := range deleteKeys {
		certCache.Delete(k)
	}
}

// GenerateCert 为指定主机生成 TLS 证书（使用 ECDSA P-256 提升性能）
func (ca *CACert) GenerateCert(host string) (*tls.Certificate, error) {
	// 检查缓存
	if entry, ok := certCache.Load(host); ok {
		cached := entry.(cachedCert)
		if time.Now().Before(cached.expireAt) {
			return cached.cert, nil
		}
		certCache.Delete(host)
	}

	// 使用 ECDSA P-256 替代 RSA 2048，性能更好
	priv, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		return nil, fmt.Errorf("生成 ECDSA 私钥失败: %v", err)
	}

	serialNumber, err := rand.Int(rand.Reader, new(big.Int).Lsh(big.NewInt(1), 128))
	if err != nil {
		return nil, fmt.Errorf("生成序列号失败: %v", err)
	}

	now := time.Now()
	template := &x509.Certificate{
		SerialNumber: serialNumber,
		Subject:      pkix.Name{CommonName: host},
		NotBefore:    now.Add(-1 * time.Hour),
		NotAfter:     now.Add(24 * time.Hour), // 证书有效期 24 小时，减少泄露风险
		KeyUsage:     x509.KeyUsageDigitalSignature | x509.KeyUsageKeyEncipherment,
		ExtKeyUsage:  []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
	}

	if ip := net.ParseIP(host); ip != nil {
		template.IPAddresses = []net.IP{ip}
	} else {
		hosts := []string{host}
		if !strings.HasPrefix(host, "www.") && strings.Count(host, ".") == 1 {
			hosts = append(hosts, "www."+host)
		}
		template.DNSNames = hosts
	}

	certDER, err := x509.CreateCertificate(rand.Reader, template, ca.Cert, &priv.PublicKey, ca.PrivateKey)
	if err != nil {
		return nil, fmt.Errorf("创建证书失败: %v", err)
	}

	privBytes, err := x509.MarshalPKCS8PrivateKey(priv)
	if err != nil {
		return nil, fmt.Errorf("序列化私钥失败: %v", err)
	}

	privPEM := pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: privBytes})
	tlsCert, err := tls.X509KeyPair(
		pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: certDER}),
		privPEM,
	)
	if err != nil {
		return nil, fmt.Errorf("加载 TLS 证书对失败: %v", err)
	}

	// 缓存证书（带过期时间）
	certCache.Store(host, cachedCert{
		cert:     &tlsCert,
		expireAt: now.Add(certCacheTTL),
	})
	return &tlsCert, nil
}

// GenerateCA 生成新的 CA 证书和私钥并写入文件
func GenerateCA(certFile, keyFile string) error {
	// 使用 ECDSA P-256
	priv, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		return fmt.Errorf("生成 CA 私钥失败: %v", err)
	}

	template := &x509.Certificate{
		SerialNumber:          big.NewInt(1),
		Subject:               pkix.Name{CommonName: "MITM Proxy CA"},
		NotBefore:             time.Now(),
		NotAfter:              time.Now().Add(10 * 365 * 24 * time.Hour),
		KeyUsage:              x509.KeyUsageCertSign | x509.KeyUsageDigitalSignature,
		ExtKeyUsage:           []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth, x509.ExtKeyUsageClientAuth},
		BasicConstraintsValid: true,
		IsCA:                  true,
	}

	der, err := x509.CreateCertificate(rand.Reader, template, template, &priv.PublicKey, priv)
	if err != nil {
		return fmt.Errorf("创建 CA 证书失败: %v", err)
	}

	certPEM := pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der})
	privBytes, err := x509.MarshalPKCS8PrivateKey(priv)
	if err != nil {
		return fmt.Errorf("序列化 CA 私钥失败: %v", err)
	}
	keyPEM := pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: privBytes})

	if err := writeFile(certFile, certPEM, 0644); err != nil {
		return fmt.Errorf("写入 %s 失败: %v", certFile, err)
	}
	if err := writeFile(keyFile, keyPEM, 0600); err != nil {
		return fmt.Errorf("写入 %s 失败: %v", keyFile, err)
	}
	return nil
}

// writeFile 封装文件写入（便于测试替换）
var writeFile = func(filename string, data []byte, perm os.FileMode) error {
	return os.WriteFile(filename, data, perm)
}
