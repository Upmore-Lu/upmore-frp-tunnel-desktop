//go:build !windows

// 文件说明：非 Windows 平台自动更新占位实现，保持跨平台源码可编译。
package main

import "errors"

// autoUpdateSupported 当前平台是否支持自动更新。
func autoUpdateSupported() bool {
	return false
}

// launchDetachedPowerShell 非 Windows 平台不支持 PowerShell 更新脚本。
func launchDetachedPowerShell(scriptPath string) error {
	return errors.New("仅 Windows 支持自动更新")
}
