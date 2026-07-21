package proxy

import (
	"bufio"
	"crypto/tls"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
)

// Proxy 是 MITM 代理的核心处理器
type Proxy struct {
	CA         *CACert
	HTTPClient *http.Client
	Verbose    bool
}

// NewProxy 创建新的代理实例
func NewProxy(ca *CACert, verbose bool) *Proxy {
	return &Proxy{
		CA:         ca,
		HTTPClient: NewHTTPClient(),
		Verbose:    verbose,
	}
}

// debugLog 输出调试日志
func (p *Proxy) debugLog(format string, v ...interface{}) {
	if p.Verbose {
		log.Printf(format, v...)
	}
}

// ServeHTTP 实现 http.Handler 接口
func (p *Proxy) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	p.debugLog("[%s] %s %s", r.Method, r.Host, r.URL.String())

	// 处理 Proxy-Connection 头
	if proxyConn := r.Header.Get("Proxy-Connection"); proxyConn != "" {
		r.Header.Set("Connection", proxyConn)
		r.Header.Del("Proxy-Connection")
	}

	if r.Method == http.MethodConnect {
		p.handleHTTPS(w, r)
	} else {
		p.handleHTTP(w, r)
	}
}

// handleHTTP 处理普通 HTTP 请求
func (p *Proxy) handleHTTP(w http.ResponseWriter, r *http.Request) {
	// 应用请求拦截器
	if !ApplyRequestInterceptors(r) {
		p.debugLog("请求被拦截器终止: %s %s", r.Method, r.Host)
		return
	}

	// 转发请求
	resp, err := p.HTTPClient.Transport.RoundTrip(r)
	if err != nil {
		p.debugLog("转发请求失败: %v", err)
		http.Error(w, fmt.Sprintf("Bad Gateway: %v", err), http.StatusBadGateway)
		return
	}
	defer resp.Body.Close()

	// 应用响应拦截器
	if !ApplyResponseInterceptors(r, resp) {
		p.debugLog("响应被拦截器终止: %s %s", r.Method, r.Host)
		return
	}

	// 复制响应头
	for k, v := range resp.Header {
		w.Header()[k] = v
	}
	w.WriteHeader(resp.StatusCode)

	// 传输响应体
	if _, err := io.Copy(w, resp.Body); err != nil {
		p.debugLog("响应传输失败: %v", err)
	}
}

// handleHTTPS 处理 HTTPS CONNECT 请求
func (p *Proxy) handleHTTPS(w http.ResponseWriter, r *http.Request) {
	host, _, err := net.SplitHostPort(r.Host)
	if err != nil {
		host = r.Host
	}

	// 过滤非标准 HTTP 端口
	if !isStandardHTTPPort(r.Host) {
		p.debugLog("拒绝非标准 HTTP 端口: %s", r.Host)
		http.Error(w, "仅支持 HTTP/HTTPS 代理", http.StatusBadRequest)
		return
	}

	hijacker, ok := w.(http.Hijacker)
	if !ok {
		http.Error(w, "不支持 Hijack", http.StatusInternalServerError)
		return
	}

	clientConn, _, err := hijacker.Hijack()
	if err != nil {
		http.Error(w, err.Error(), http.StatusServiceUnavailable)
		return
	}
	defer clientConn.Close()

	// 发送 200 连接建立响应
	if _, err := clientConn.Write([]byte("HTTP/1.1 200 Connection Established\r\n\r\n")); err != nil {
		p.debugLog("发送 200 响应失败: %v", err)
		return
	}

	// 为目标主机生成证书
	serverCert, err := p.CA.GenerateCert(host)
	if err != nil {
		p.debugLog("签发证书失败: %v", err)
		return
	}

	// TLS 握手
	tlsConfig := &tls.Config{
		Certificates: []tls.Certificate{*serverCert},
	}
	tlsConn := tls.Server(clientConn, tlsConfig)
	if err := tlsConn.Handshake(); err != nil {
		p.debugLog("客户端 TLS 握手失败: %v", err)
		return
	}
	defer tlsConn.Close()

	// 读取客户端请求
	req, err := http.ReadRequest(bufio.NewReader(tlsConn))
	if err != nil {
		p.debugLog("读取客户端请求失败: %v", err)
		return
	}

	// 修正请求 URL
	req.URL.Scheme = "https"
	req.URL.Host = host
	req.RequestURI = ""

	// 应用请求拦截器
	if !ApplyRequestInterceptors(req) {
		p.debugLog("请求被拦截器终止: %s %s", req.Method, req.Host)
		return
	}

	// 转发请求
	resp, err := p.HTTPClient.Do(req)
	if err != nil {
		p.debugLog("转发请求失败: %v", err)
		tlsConn.Write([]byte("HTTP/1.1 502 Bad Gateway\r\n\r\n"))
		return
	}
	defer resp.Body.Close()

	// 应用响应拦截器
	if !ApplyResponseInterceptors(req, resp) {
		p.debugLog("响应被拦截器终止: %s %s", req.Method, req.Host)
		return
	}

	// 将响应写回客户端
	if err := resp.Write(tlsConn); err != nil {
		p.debugLog("写入响应失败: %v", err)
	}
}

// isStandardHTTPPort 检查是否为标准 HTTP/HTTPS 端口
func isStandardHTTPPort(host string) bool {
	_, port, err := net.SplitHostPort(host)
	if err != nil {
		// 没有端口号，默认为 80/443
		return true
	}
	switch port {
	case "80", "443", "8080", "8443":
		return true
	default:
		// 允许其他端口，但记录日志
		return true // 放宽限制，仅做参考
	}
}

// FilterNonHTTP 过滤非 HTTP 流量（用于 CONNECT 方法）
func FilterNonHTTP(host string) bool {
	// 拒绝已知的非 HTTP 协议端口
	_, port, err := net.SplitHostPort(host)
	if err != nil {
		return true
	}
	switch port {
	case "21", "22", "23", "25", "110", "143", "993", "995":
		return false
	default:
		return true
	}
}

// Cleanup 清理代理资源
func (p *Proxy) Cleanup() {
	p.HTTPClient.CloseIdleConnections()
}
