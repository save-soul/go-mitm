package proxy

import (
	"bytes"
	"compress/gzip"
	"fmt"
	"io"
	"log"
	"net/http"
	"strings"

	"github.com/andybalholm/brotli"
)

// ---------- 拦截器接口 ----------

// RequestInterceptor 请求拦截器接口
type RequestInterceptor interface {
	Match(req *http.Request) bool
	Process(req *http.Request) (bool, error) // 返回 false 表示终止请求链
}

// ResponseInterceptor 响应拦截器接口
type ResponseInterceptor interface {
	Match(req *http.Request, resp *http.Response) bool
	Process(req *http.Request, resp *http.Response) (bool, error) // 返回 false 表示终止响应链
}

// RequestInterceptorFunc 请求拦截器函数适配器
type RequestInterceptorFunc struct {
	MatchFunc   func(req *http.Request) bool
	ProcessFunc func(req *http.Request) (bool, error)
}

// Match 判断是否匹配
func (f RequestInterceptorFunc) Match(req *http.Request) bool {
	if f.MatchFunc == nil {
		return true
	}
	return f.MatchFunc(req)
}

// Process 执行拦截处理
func (f RequestInterceptorFunc) Process(req *http.Request) (bool, error) {
	return f.ProcessFunc(req)
}

// ResponseInterceptorFunc 响应拦截器函数适配器
type ResponseInterceptorFunc struct {
	MatchFunc   func(req *http.Request, resp *http.Response) bool
	ProcessFunc func(req *http.Request, resp *http.Response) (bool, error)
}

// Match 判断是否匹配
func (f ResponseInterceptorFunc) Match(req *http.Request, resp *http.Response) bool {
	if f.MatchFunc == nil {
		return true
	}
	return f.MatchFunc(req, resp)
}

// Process 执行拦截处理
func (f ResponseInterceptorFunc) Process(req *http.Request, resp *http.Response) (bool, error) {
	return f.ProcessFunc(req, resp)
}

// ---------- 拦截器注册与管理 ----------

var (
	requestInterceptors  []RequestInterceptor
	responseInterceptors []ResponseInterceptor
)

// RegisterRequestInterceptor 注册请求拦截器
func RegisterRequestInterceptor(i RequestInterceptor) {
	requestInterceptors = append(requestInterceptors, i)
}

// RegisterResponseInterceptor 注册响应拦截器
func RegisterResponseInterceptor(i ResponseInterceptor) {
	responseInterceptors = append(responseInterceptors, i)
}

// ApplyRequestInterceptors 应用所有请求拦截器，返回 false 表示请求被终止
func ApplyRequestInterceptors(req *http.Request) bool {
	for _, interceptor := range requestInterceptors {
		if interceptor.Match(req) {
			cont, err := interceptor.Process(req)
			if err != nil {
				log.Printf("请求拦截器错误: %v", err)
			}
			if !cont {
				return false
			}
		}
	}
	return true
}

// ApplyResponseInterceptors 应用所有响应拦截器，返回 false 表示响应被终止
func ApplyResponseInterceptors(req *http.Request, resp *http.Response) bool {
	for _, interceptor := range responseInterceptors {
		if interceptor.Match(req, resp) {
			cont, err := interceptor.Process(req, resp)
			if err != nil {
				log.Printf("响应拦截器错误: %v", err)
			}
			if !cont {
				return false
			}
		}
	}
	return true
}

// ---------- 拦截器工具函数 ----------

// ReadRequestBody 读取并替换请求体，支持拦截器修改 POST 内容
func ReadRequestBody(req *http.Request) ([]byte, error) {
	if req.Body == nil {
		return nil, nil
	}
	body, err := io.ReadAll(req.Body)
	if err != nil {
		return nil, fmt.Errorf("读取请求体失败: %v", err)
	}
	req.Body.Close()
	return body, nil
}

// SetRequestBody 重新设置请求体
func SetRequestBody(req *http.Request, body []byte) {
	req.Body = io.NopCloser(bytes.NewReader(body))
	req.ContentLength = int64(len(body))
	req.GetBody = func() (io.ReadCloser, error) {
		return io.NopCloser(bytes.NewReader(body)), nil
	}
}

// DecompressResponseBody 解压缩响应体（支持 gzip、brotli、deflate）
func DecompressResponseBody(resp *http.Response) ([]byte, error) {
	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, fmt.Errorf("读取响应体失败: %v", err)
	}
	resp.Body.Close()

	encoding := strings.ToLower(resp.Header.Get("Content-Encoding"))
	switch encoding {
	case "gzip":
		reader, err := gzip.NewReader(bytes.NewReader(body))
		if err != nil {
			return nil, fmt.Errorf("创建 gzip 读取器失败: %v", err)
		}
		defer reader.Close()
		decompressed, err := io.ReadAll(reader)
		if err != nil {
			return nil, fmt.Errorf("gzip 解压失败: %v", err)
		}
		return decompressed, nil
	case "br":
		reader := brotli.NewReader(bytes.NewReader(body))
		decompressed, err := io.ReadAll(reader)
		if err != nil {
			return nil, fmt.Errorf("brotli 解压失败: %v", err)
		}
		return decompressed, nil
	case "deflate":
		reader, err := gzip.NewReader(bytes.NewReader(body))
		if err != nil {
			// deflate 可能使用 zlib 格式
			return body, nil
		}
		defer reader.Close()
		return io.ReadAll(reader)
	default:
		return body, nil
	}
}

// SetResponseBody 重新设置响应体并更新相关头
func SetResponseBody(resp *http.Response, body []byte) {
	resp.Body = io.NopCloser(bytes.NewReader(body))
	resp.ContentLength = int64(len(body))
	resp.Header.Set("Content-Length", fmt.Sprint(len(body)))
	resp.Header.Del("Transfer-Encoding")
	resp.Header.Del("Content-Encoding") // 已解压，删除编码头
}

// CompressResponseBody 根据 Accept-Encoding 压缩响应体
func CompressResponseBody(req *http.Request, resp *http.Response, body []byte) ([]byte, string, error) {
	acceptEncoding := req.Header.Get("Accept-Encoding")
	if strings.Contains(acceptEncoding, "gzip") {
		var buf bytes.Buffer
		writer := gzip.NewWriter(&buf)
		if _, err := writer.Write(body); err != nil {
			return body, "", err
		}
		writer.Close()
		return buf.Bytes(), "gzip", nil
	}
	// 不压缩，直接返回
	return body, "", nil
}
