//go:build windows

package proxy

import (
	"fmt"
	"log"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"
)

// refreshProxySettings 通知 Windows 代理设置已更改
func refreshProxySettings() error {
	const (
		INTERNET_OPTION_SETTINGS_CHANGED = 39
		INTERNET_OPTION_REFRESH          = 37
	)
	dll := windows.NewLazySystemDLL("wininet.dll")
	setOption := dll.NewProc("InternetSetOptionW")

	if ret, _, err := setOption.Call(0, INTERNET_OPTION_SETTINGS_CHANGED, 0, 0); ret == 0 {
		return fmt.Errorf("InternetSetOption SETTINGS_CHANGED 失败: %v", err)
	}
	if ret, _, err := setOption.Call(0, INTERNET_OPTION_REFRESH, 0, 0); ret == 0 {
		return fmt.Errorf("InternetSetOption REFRESH 失败: %v", err)
	}
	return nil
}

// SetProxy 设置或关闭 Windows 全局代理
func SetProxy(enable bool, server string) error {
	k, err := registry.OpenKey(registry.CURRENT_USER,
		`Software\Microsoft\Windows\CurrentVersion\Internet Settings`,
		registry.SET_VALUE)
	if err != nil {
		return fmt.Errorf("打开注册表键失败: %v", err)
	}
	defer k.Close()

	if enable {
		if err := k.SetDWordValue("ProxyEnable", 1); err != nil {
			return fmt.Errorf("设置 ProxyEnable 失败: %v", err)
		}
		if err := k.SetStringValue("ProxyServer", server); err != nil {
			return fmt.Errorf("设置 ProxyServer 失败: %v", err)
		}
		// 忽略 loopback 代理
		if err := k.SetStringValue("ProxyOverride", "<-loopback>"); err != nil {
			log.Printf("设置 ProxyOverride 失败: %v", err)
		}
	} else {
		if err := k.SetDWordValue("ProxyEnable", 0); err != nil {
			return fmt.Errorf("关闭 ProxyEnable 失败: %v", err)
		}
		// 清理注册表值（忽略删除错误）
		_ = k.DeleteValue("ProxyServer")
		_ = k.DeleteValue("ProxyOverride")
	}

	// 刷新代理设置
	if err := refreshProxySettings(); err != nil {
		log.Printf("刷新代理设置失败: %v", err)
	}
	return nil
}

// GetProxySettings 获取当前 Windows 代理设置
func GetProxySettings() (enable uint64, server string, err error) {
	k, err := registry.OpenKey(registry.CURRENT_USER,
		`Software\Microsoft\Windows\CurrentVersion\Internet Settings`,
		registry.QUERY_VALUE)
	if err != nil {
		return 0, "", err
	}
	defer k.Close()

	enable, _, err = k.GetIntegerValue("ProxyEnable")
	if err != nil {
		return 0, "", err
	}

	server, _, err = k.GetStringValue("ProxyServer")
	if err != nil {
		server = ""
	}
	return enable, server, nil
}
