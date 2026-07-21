package proxy

import (
	"crypto/tls"
	"net"
	"net/http"
	"time"
)

// DefaultTransport 创建默认的 HTTP 传输配置
func DefaultTransport() *http.Transport {
	return &http.Transport{
		MaxIdleConns:        100,
		IdleConnTimeout:     90 * time.Second,
		DisableCompression:  true,
		TLSHandshakeTimeout: 10 * time.Second,
		ForceAttemptHTTP2:   true,
		// 生产环境建议验证服务器证书
		TLSClientConfig: &tls.Config{
			InsecureSkipVerify: false,
		},
		DialContext: (&net.Dialer{
			Timeout:   30 * time.Second,
			KeepAlive: 30 * time.Second,
		}).DialContext,
	}
}

// NewHTTPClient 创建配置了自定义 Transport 的 HTTP 客户端
func NewHTTPClient() *http.Client {
	return &http.Client{
		Transport: DefaultTransport(),
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			return http.ErrUseLastResponse
		},
		Timeout: 60 * time.Second,
	}
}
