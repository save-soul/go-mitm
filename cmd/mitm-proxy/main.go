package main

import (
	"flag"
	"fmt"
	"log"
	"net/http"
	"os"

	"github.com/save-soul/go-mitm"
)

// 命令行参数
var (
	listenAddr = flag.String("addr", ":8080", "代理监听地址")
	caCertFile = flag.String("ca-cert", "ca.crt", "CA 证书文件路径")
	caKeyFile  = flag.String("ca-key", "ca.key", "CA 私钥文件路径")
	verbose    = flag.Bool("verbose", false, "显示详细请求日志")
	noProxy    = flag.Bool("no-proxy", false, "不自动设置 Windows 全局代理")
	autoCert   = flag.Bool("auto-cert", false, "CA 证书不存在时自动生成")
)

func main() {
	flag.Parse()

	// 处理 cert 子命令：生成 CA 证书
	if flag.Arg(0) == "cert" {
		if err := mitm.GenerateCA(*caCertFile, *caKeyFile); err != nil {
			log.Fatalf("生成 CA 证书失败: %v", err)
		}
		log.Printf("CA 证书和私钥已生成: %s, %s", *caCertFile, *caKeyFile)
		return
	}

	mitm.RegisterRequestInterceptor(mitm.RequestInterceptorFunc{
		MatchFunc: func(req *http.Request) bool {
			if req.Host == "example.com" && req.URL.Path == "/api/project/detailAll" {
				return true
			}
			return false
		},
		ProcessFunc: func(req *http.Request) (bool, error) {
			println(req.Header.Get("sessionid"))
			return true, nil // 返回 true 继续处理，false 终止
		},
	})

	// 创建代理实例
	p, err := mitm.New(mitm.Config{
		ListenAddr:       *listenAddr,
		CACertFile:       *caCertFile,
		CAKeyFile:        *caKeyFile,
		Verbose:          *verbose,
		AutoCert:         *autoCert,
		SkipWindowsProxy: *noProxy,
	})
	if err != nil {
		log.Fatalf("创建代理失败: %v", err)
	}

	// 启动代理（阻塞，等待中断信号）
	if err := p.ListenAndServe(); err != nil {
		log.Fatalf("代理运行失败: %v", err)
	}
}

func init() {
	// 覆盖 flag 的 Usage 信息
	flag.Usage = func() {
		fmt.Fprintf(os.Stderr, "MITM 代理服务器\n\n")
		fmt.Fprintf(os.Stderr, "用法:\n")
		fmt.Fprintf(os.Stderr, "  %s [选项]\n", os.Args[0])
		fmt.Fprintf(os.Stderr, "  %s cert [选项]   # 仅生成 CA 证书\n\n", os.Args[0])
		fmt.Fprintf(os.Stderr, "选项:\n")
		flag.PrintDefaults()
	}
}
