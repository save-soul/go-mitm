// Package mitm 提供 MITM（中间人）代理的核心功能。
//
// 基本用法：
//
//	// 创建代理实例
//	proxy, err := mitm.New(mitm.Config{
//	    CA:     ca,           // 使用 proxy.LoadCA() 加载
//	    Verbose: true,
//	})
//
//	// 启动 HTTP 服务器
//	server := &http.Server{
//	    Addr:    ":8080",
//	    Handler: proxy,
//	}
//	log.Fatal(server.ListenAndServe())
package mitm

import (
	"context"
	"crypto/tls"
	"fmt"
	"log"
	"net"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/save-soul/go-mitm/proxy"
)

// Config 是 MITM 代理的配置选项
type Config struct {
	// CA 是用于签发证书的 CA 证书，必须提供
	CA *proxy.CACert

	// Verbose 是否输出详细日志
	Verbose bool

	// ListenAddr 代理监听地址，默认 ":8080"
	ListenAddr string

	// CACertFile 和 CAKeyFile 用于自动加载 CA 证书
	// 如果 CA 字段为 nil，将从这两个文件加载
	CACertFile string
	CAKeyFile  string

	// AutoCert 是否在 CA 文件不存在时自动生成
	AutoCert bool

	// SkipWindowsProxy 是否跳过自动设置 Windows 全局代理
	SkipWindowsProxy bool
}

// Proxy 是 MITM 代理的高级封装
type Proxy struct {
	config   Config
	proxy    *proxy.Proxy
	server   *http.Server
	cleanups []func()
}

// New 创建新的 MITM 代理实例
func New(cfg Config) (*Proxy, error) {
	// 设置默认值
	if cfg.ListenAddr == "" {
		cfg.ListenAddr = ":8080"
	}

	// 加载或生成 CA
	ca := cfg.CA
	if ca == nil {
		var err error
		ca, err = loadOrGenerateCA(cfg.CACertFile, cfg.CAKeyFile, cfg.AutoCert)
		if err != nil {
			return nil, fmt.Errorf("加载 CA 失败: %w", err)
		}
	}

	p := &Proxy{
		config: cfg,
		proxy:  proxy.NewProxy(ca, cfg.Verbose),
	}

	return p, nil
}

// loadOrGenerateCA 加载 CA 证书，如果 AutoCert 为 true 且文件不存在则自动生成
func loadOrGenerateCA(certFile, keyFile string, autoCert bool) (*proxy.CACert, error) {
	if certFile == "" || keyFile == "" {
		return nil, fmt.Errorf("必须提供 CA 证书文件路径")
	}

	// 检查文件是否存在
	if _, err := os.Stat(certFile); os.IsNotExist(err) {
		if !autoCert {
			return nil, fmt.Errorf("CA 证书文件 %s 不存在（可设置 AutoCert=true 自动生成）", certFile)
		}
		log.Printf("CA 证书文件 %s 不存在，正在自动生成...", certFile)
		if err := proxy.GenerateCA(certFile, keyFile); err != nil {
			return nil, fmt.Errorf("生成 CA 证书失败: %w", err)
		}
		log.Printf("CA 证书已生成: %s, %s", certFile, keyFile)
	}

	return proxy.LoadCA(certFile, keyFile)
}

// Handler 返回 http.Handler，可用于自定义 HTTP 服务器
func (p *Proxy) Handler() http.Handler {
	return p.proxy
}

// Start 启动代理服务器（阻塞）
func (p *Proxy) Start() error {
	return p.StartWithContext(context.Background())
}

// StartWithContext 启动代理服务器，支持通过 context 取消
func (p *Proxy) StartWithContext(ctx context.Context) error {
	p.server = &http.Server{
		Addr:    p.config.ListenAddr,
		Handler: p.proxy,
	}

	// 设置 Windows 全局代理
	if !p.config.SkipWindowsProxy {
		p.setupWindowsProxy()
	}

	log.Printf("MITM 代理启动，监听 %s", p.config.ListenAddr)
	if p.config.Verbose {
		log.Println("详细日志模式已开启")
	}

	// 优雅关闭
	go p.handleShutdown(ctx)

	if err := p.server.ListenAndServe(); err != http.ErrServerClosed {
		return fmt.Errorf("服务器错误: %w", err)
	}
	return nil
}

// ListenAndServe 启动代理服务器并等待中断信号
// 这是最常用的便捷方法
func (p *Proxy) ListenAndServe() error {
	return p.Start()
}

// Shutdown 优雅关闭代理服务器
func (p *Proxy) Shutdown(ctx context.Context) error {
	log.Println("正在关闭服务器...")

	// 执行清理函数
	for _, fn := range p.cleanups {
		fn()
	}

	// 清理代理资源
	p.proxy.Cleanup()

	// 优雅关闭服务器
	return p.server.Shutdown(ctx)
}

// handleShutdown 处理优雅关闭信号
func (p *Proxy) handleShutdown(ctx context.Context) {
	sigChan := make(chan os.Signal, 1)
	signal.Notify(sigChan, os.Interrupt, syscall.SIGTERM)

	select {
	case <-sigChan:
		log.Println("收到退出信号，正在关闭服务器...")
	case <-ctx.Done():
		log.Println("上下文已取消，正在关闭服务器...")
	}

	shutdownCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	if err := p.Shutdown(shutdownCtx); err != nil {
		log.Printf("服务器未完全关闭: %v，强制退出", err)
		os.Exit(1)
	} else {
		log.Println("服务器已正常关闭")
	}
}

// setupWindowsProxy 设置 Windows 全局代理
func (p *Proxy) setupWindowsProxy() {
	// 备份原始代理设置
	origEnable, origServer, err := proxy.GetProxySettings()
	if err != nil {
		origEnable = 0
		origServer = ""
	}

	// 检查是否已经正确设置
	currentEnable, currentServer, _ := proxy.GetProxySettings()
	proxyAddr := p.config.ListenAddr
	if proxyAddr[0] == ':' {
		proxyAddr = "127.0.0.1" + proxyAddr
	}

	if currentEnable == 1 && currentServer == proxyAddr {
		log.Printf("代理已正确设置为 %s，跳过设置", proxyAddr)
	} else {
		if err := proxy.SetProxy(true, proxyAddr); err != nil {
			log.Printf("设置 Windows 全局代理失败: %v", err)
		} else {
			log.Printf("已设置 Windows 全局代理为 %s", proxyAddr)
		}
	}

	// 注册退出时恢复代理设置
	p.cleanups = append(p.cleanups, func() {
		log.Println("正在恢复代理设置...")
		if origEnable == 0 {
			if err := proxy.SetProxy(false, ""); err != nil {
				log.Printf("关闭代理失败: %v", err)
			} else {
				log.Println("已关闭代理")
			}
		} else {
			if err := proxy.SetProxy(true, origServer); err != nil {
				log.Printf("恢复代理设置失败: %v", err)
			} else {
				log.Printf("已恢复代理设置 (ProxyServer=%s)", origServer)
			}
		}
	})
}

// ---------- 便捷函数 ----------

// GenerateCA 生成 CA 证书和私钥文件
func GenerateCA(certFile, keyFile string) error {
	return proxy.GenerateCA(certFile, keyFile)
}

// LoadCA 从文件加载 CA 证书
func LoadCA(certFile, keyFile string) (*proxy.CACert, error) {
	return proxy.LoadCA(certFile, keyFile)
}

// ---------- 拦截器便捷函数 ----------

// RequestInterceptor 是请求拦截器接口
type RequestInterceptor = proxy.RequestInterceptor

// ResponseInterceptor 是响应拦截器接口
type ResponseInterceptor = proxy.ResponseInterceptor

// RequestInterceptorFunc 请求拦截器函数适配器
type RequestInterceptorFunc = proxy.RequestInterceptorFunc

// ResponseInterceptorFunc 响应拦截器函数适配器
type ResponseInterceptorFunc = proxy.ResponseInterceptorFunc

// RegisterRequestInterceptor 注册请求拦截器
func RegisterRequestInterceptor(i RequestInterceptor) {
	proxy.RegisterRequestInterceptor(i)
}

// RegisterResponseInterceptor 注册响应拦截器
func RegisterResponseInterceptor(i ResponseInterceptor) {
	proxy.RegisterResponseInterceptor(i)
}

// ReadRequestBody 读取请求体
func ReadRequestBody(req *http.Request) ([]byte, error) {
	return proxy.ReadRequestBody(req)
}

// SetRequestBody 设置请求体
func SetRequestBody(req *http.Request, body []byte) {
	proxy.SetRequestBody(req, body)
}

// DecompressResponseBody 解压缩响应体
func DecompressResponseBody(resp *http.Response) ([]byte, error) {
	return proxy.DecompressResponseBody(resp)
}

// SetResponseBody 设置响应体
func SetResponseBody(resp *http.Response, body []byte) {
	proxy.SetResponseBody(resp, body)
}

// CompressResponseBody 压缩响应体
func CompressResponseBody(req *http.Request, resp *http.Response, body []byte) ([]byte, string, error) {
	return proxy.CompressResponseBody(req, resp, body)
}

// ---------- 传输层便捷函数 ----------

// DefaultTransport 创建默认的 HTTP 传输配置
func DefaultTransport() *http.Transport {
	return proxy.DefaultTransport()
}

// NewHTTPClient 创建配置了自定义 Transport 的 HTTP 客户端
func NewHTTPClient() *http.Client {
	return proxy.NewHTTPClient()
}

// ---------- 工具函数 ----------

// FilterNonHTTP 过滤非 HTTP 流量
func FilterNonHTTP(host string) bool {
	return proxy.FilterNonHTTP(host)
}

// IsStandardHTTPPort 检查是否为标准 HTTP/HTTPS 端口
func IsStandardHTTPPort(host string) bool {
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

// TLSConfigFromCert 从证书创建 TLS 配置
func TLSConfigFromCert(cert *tls.Certificate) *tls.Config {
	return &tls.Config{
		Certificates: []tls.Certificate{*cert},
	}
}
