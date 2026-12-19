//go:build windows

// 文件说明：Windows 平台自动更新辅助能力（拉起脱离当前进程的 PowerShell 更新脚本）。
package main

import (
	"os/exec"
	"syscall"
)

// autoUpdateSupported 当前平台是否支持自动更新。
func autoUpdateSupported() bool {
	return true
}

// launchDetachedPowerShell 启动独立 PowerShell 进程执行更新脚本。
//
// 说明：使用 CREATE_NO_WINDOW 隐藏控制台窗口，并配合 CREATE_NEW_PROCESS_GROUP 让更新脚本
// 独立于当前客户端进程运行，客户端退出后脚本可继续完成文件替换与重启；
// 不使用 DETACHED_PROCESS，实测该标志下 Windows PowerShell 5 会立即退出导致脚本不执行。
func launchDetachedPowerShell(scriptPath string) error {
	cmd := exec.Command("powershell.exe", "-NoProfile", "-ExecutionPolicy", "Bypass", "-WindowStyle", "Hidden", "-File", scriptPath)
	cmd.SysProcAttr = &syscall.SysProcAttr{
		HideWindow:    true,
		CreationFlags: 0x08000000 | 0x00000200,
	}
	if err := cmd.Start(); err != nil {
		return err
	}
	return cmd.Process.Release()
}
