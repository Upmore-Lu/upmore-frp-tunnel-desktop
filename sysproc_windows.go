//go:build windows

// 文件说明：sysproc_windows.go 仅在 Windows 平台编译，用于配置 frpc 子进程的启动属性。
//
// 为什么需要单独文件：
// Go 的 syscall.SysProcAttr 字段在不同操作系统上并不一致，Windows 上可以设置 HideWindow
// 来隐藏 frpc 的控制台黑窗口；macOS/Linux 没有该字段，因此通过 go:build 标签拆成两个文件，
// 让同一份业务代码可以跨平台编译。
package main

import (
	"os/exec"
	"syscall"
)

// configureCommand 在 Windows 下隐藏 frpc 子进程的命令行窗口。
//
// 参数说明：
// - cmd：即将启动的 frpc 命令对象。
func configureCommand(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true}
}
