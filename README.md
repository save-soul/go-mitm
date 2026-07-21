# go-mitm

[![Go Reference](https://pkg.go.dev/badge/github.com/save-soul/go-mitm.svg)](https://pkg.go.dev/github.com/save-soul/go-mitm)
[![Go Report Card](https://goreportcard.com/badge/github.com/save-soul/go-mitm)](https://goreportcard.com/report/github.com/save-soul/go-mitm)
[![License](https://img.shields.io/badge/license-MIT-blue.svg)](LICENSE)

**go-mitm** 是一个用 Go 语言编写的 MITM（中间人）代理库，支持 HTTP 和 HTTPS 流量拦截与修改。它提供了简洁的 API，方便你在 Go 项目中快速集成代理功能。

## 特性

- 🚀 **高性能** — 基于 Go 标准库，使用 ECDSA P-256 证书签名，性能优异
- 🔒 **HTTPS 支持** — 自动为每个目标主机动态生成 TLS 证书，实现 HTTPS 流量解密
- 🔌 **可扩展的拦截器** — 支持请求和响应拦截器，轻松修改流量
- 🪟 **Windows 集成** — 自动设置/恢复 Windows 系统全局代理
- 📦 **开箱即用** — 提供便捷的高级 API，几行代码即可启动代理
- 🧹 **自动清理** — 证书缓存自动过期，优雅关闭释放资源

## 安装

```bash
go get github.com/save-soul/go-mitm
```

## 快速开始

### 1. 生成 CA 证书

首次使用需要生成 CA 证书（或使用已有的）：

```go
package main

import (
    "log"
    "github.com/save-soul/go-mitm"
)

func main() {
    if err := mitm.GenerateCA("ca.crt", "ca.key"); err != nil {
        log.Fatal(err)
    }
    log.Println("CA 证书已生成")
}
```

或者使用命令行工具：

```bash
go run github.com/save-soul/go-mitm/cmd/mitm-proxy@latest cert
```

### 2. 启动代理服务器

最简单的用法：

```go
package main

import (
    "log"
    "github.com/save-soul/go-mitm"
)

func main() {
    proxy, err := mitm.New(mitm.Config{
        CACertFile: "ca.crt",
        CAKeyFile:  "ca.key",
        ListenAddr: ":8080",
        Verbose:    true,
    })
    if err != nil {
        log.Fatal(err)
    }

    // 启动代理（阻塞，等待 Ctrl+C）
    log.Fatal(proxy.ListenAndServe())
}
```

### 3. 自动生成 CA 证书

设置 `AutoCert: true`，CA 证书不存在时会自动生成：

```go
proxy, err := mitm.New(mitm.Config{
    CACertFile: "ca.crt",
    CAKeyFile:  "ca.key",
    AutoCert:   true,  // 自动生成 CA 证书
    ListenAddr: ":8080",
})
```

### 4. 使用自定义 HTTP 服务器

如果你需要更精细的控制，可以获取 `http.Handler` 自行启动服务器：

```go
package main

import (
    "log"
    "net/http"
    "github.com/save-soul/go-mitm"
)

func main() {
    proxy, err := mitm.New(mitm.Config{
        CACertFile: "ca.crt",
        CAKeyFile:  "ca.key",
    })
    if err != nil {
        log.Fatal(err)
    }

    server := &http.Server{
        Addr:    ":8080",
        Handler: proxy.Handler(),
    }

    log.Fatal(server.ListenAndServe())
}
```

## 拦截器

拦截器是 go-mitm 的核心功能，允许你在请求发送前或响应返回前修改流量。

### 请求拦截器

```go
package main

import (
    "fmt"
    "log"
    "net/http"
    "github.com/save-soul/go-mitm"
)

func main() {
    // 注册请求拦截器 - 修改所有请求的 User-Agent
    mitm.RegisterRequestInterceptor(mitm.RequestInterceptorFunc{
        MatchFunc: func(req *http.Request) bool {
            return true // 匹配所有请求
        },
        ProcessFunc: func(req *http.Request) (bool, error) {
            req.Header.Set("User-Agent", "go-mitm/1.0")
            return true, nil // 返回 true 继续处理，false 终止
        },
    })

    proxy, _ := mitm.New(mitm.Config{
        CACertFile: "ca.crt",
        CAKeyFile:  "ca.key",
    })
    log.Fatal(proxy.ListenAndServe())
}
```

### 响应拦截器

```go
// 注册响应拦截器 - 修改 HTML 响应内容
mitm.RegisterResponseInterceptor(mitm.ResponseInterceptorFunc{
    MatchFunc: func(req *http.Request, resp *http.Response) bool {
        ct := resp.Header.Get("Content-Type")
        return strings.Contains(ct, "text/html")
    },
    ProcessFunc: func(req *http.Request, resp *http.Response) (bool, error) {
        // 读取并解压缩响应体
        body, err := mitm.DecompressResponseBody(resp)
        if err != nil {
            return false, err
        }

        // 修改内容
        modified := strings.ReplaceAll(string(body), "</body>", "<!-- Injected by go-mitm --></body>")

        // 重新设置响应体
        mitm.SetResponseBody(resp, []byte(modified))
        return true, nil
    },
})
```

### 拦截器工具函数

go-mitm 提供了一系列工具函数，方便在拦截器中处理请求/响应体：

| 函数 | 说明 |
|------|------|
| `ReadRequestBody(req)` | 读取请求体内容 |
| `SetRequestBody(req, body)` | 重新设置请求体 |
| `DecompressResponseBody(resp)` | 解压缩响应体（支持 gzip、brotli、deflate） |
| `SetResponseBody(resp, body)` | 重新设置响应体并更新 Content-Length |
| `CompressResponseBody(req, resp, body)` | 根据 Accept-Encoding 压缩响应体 |

## 完整示例

### 记录所有请求的 URL

```go
package main

import (
    "log"
    "net/http"
    "github.com/save-soul/go-mitm"
)

func main() {
    mitm.RegisterRequestInterceptor(mitm.RequestInterceptorFunc{
        MatchFunc: func(req *http.Request) bool { return true },
        ProcessFunc: func(req *http.Request) (bool, error) {
            log.Printf("[请求] %s %s", req.Method, req.URL.String())
            return true, nil
        },
    })

    mitm.RegisterResponseInterceptor(mitm.ResponseInterceptorFunc{
        MatchFunc: func(req *http.Request, resp *http.Response) bool { return true },
        ProcessFunc: func(req *http.Request, resp *http.Response) (bool, error) {
            log.Printf("[响应] %s %s -> %d", req.Method, req.URL.String(), resp.StatusCode)
            return true, nil
        },
    })

    proxy, _ := mitm.New(mitm.Config{
        CACertFile: "ca.crt",
        CAKeyFile:  "ca.key",
        Verbose:    true,
    })
    log.Fatal(proxy.ListenAndServe())
}
```

### 屏蔽特定域名

```go
mitm.RegisterRequestInterceptor(mitm.RequestInterceptorFunc{
    MatchFunc: func(req *http.Request) bool {
        return strings.Contains(req.Host, "ads.example.com")
    },
    ProcessFunc: func(req *http.Request) (bool, error) {
        log.Printf("已屏蔽广告请求: %s", req.Host)
        return false, nil // 返回 false 终止请求
    },
})
```

## API 参考

### `mitm.New(cfg Config) (*Proxy, error)`

创建新的 MITM 代理实例。

**Config 字段：**

| 字段 | 类型 | 默认值 | 说明 |
|------|------|--------|------|
| `CA` | `*proxy.CACert` | `nil` | 直接提供 CA 证书（优先级高于文件加载） |
| `CACertFile` | `string` | `""` | CA 证书文件路径 |
| `CAKeyFile` | `string` | `""` | CA 私钥文件路径 |
| `AutoCert` | `bool` | `false` | CA 文件不存在时自动生成 |
| `ListenAddr` | `string` | `":8080"` | 代理监听地址 |
| `Verbose` | `bool` | `false` | 输出详细日志 |
| `SkipWindowsProxy` | `bool` | `false` | 跳过设置 Windows 全局代理 |

### `(*Proxy).ListenAndServe() error`

启动代理服务器并等待中断信号（Ctrl+C）。这是最常用的便捷方法。

### `(*Proxy).Start() error`

启动代理服务器（阻塞），等同于 `ListenAndServe()`。

### `(*Proxy).StartWithContext(ctx) error`

启动代理服务器，支持通过 context 取消。

### `(*Proxy).Shutdown(ctx) error`

优雅关闭代理服务器。

### `(*Proxy).Handler() http.Handler`

返回 `http.Handler`，可用于自定义 HTTP 服务器。

### `mitm.GenerateCA(certFile, keyFile) error`

生成 CA 证书和私钥文件。

### `mitm.LoadCA(certFile, keyFile) (*proxy.CACert, error)`

从文件加载 CA 证书。

## 命令行工具

go-mitm 也提供了一个可直接使用的命令行工具：

```bash
# 安装
go install github.com/save-soul/go-mitm/cmd/mitm-proxy@latest

# 生成 CA 证书
mitm-proxy cert

# 启动代理（自动生成 CA 证书）
mitm-proxy -auto-cert

# 启动代理（监听 8888 端口，详细日志）
mitm-proxy -addr :8888 -verbose

# 启动代理（不设置 Windows 全局代理）
mitm-proxy -no-proxy
```

### 命令行选项

| 选项 | 默认值 | 说明 |
|------|--------|------|
| `-addr` | `:8080` | 代理监听地址 |
| `-ca-cert` | `ca.crt` | CA 证书文件路径 |
| `-ca-key` | `ca.key` | CA 私钥文件路径 |
| `-verbose` | `false` | 显示详细请求日志 |
| `-no-proxy` | `false` | 不自动设置 Windows 全局代理 |
| `-auto-cert` | `false` | CA 证书不存在时自动生成 |

## 浏览器配置

使用代理前，需要在浏览器中安装并信任 CA 证书：

1. 打开浏览器设置 → 隐私与安全 → 证书管理
2. 导入生成的 `ca.crt` 文件
3. 将其标记为受信任的根证书颁发机构
4. 将浏览器 HTTP 代理设置为 `127.0.0.1:8080`（或你指定的地址）

## 项目结构

```
go-mitm/
├── mitm.go              # 库入口，高级 API
├── proxy/
│   ├── ca.go            # CA 证书管理与动态证书生成
│   ├── proxy.go         # 核心代理处理器
│   ├── interceptor.go   # 拦截器接口与注册管理
│   ├── transport.go     # HTTP 传输配置
│   └── winproxy.go      # Windows 系统代理设置
├── cmd/
│   └── mitm-proxy/
│       └── main.go      # 命令行工具入口
├── go.mod
└── README.md
```

## 许可证

[MIT](LICENSE)
