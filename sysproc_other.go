//go:build !windows

// 文件说明：sysproc_other.go 在非 Windows 平台（macOS、Linux 等）编译，
// 提供与 sysproc_windows.go 同名的 configureCommand 函数，保证业务代码跨平台一致。
//
// 说明：macOS/Linux 下 frpc 作为后台子进程启动即可，无需额外配置 SysProcAttr，
// 因此本文件中的函数体为空。
package main

import (
	"os/exec"
)

// configureCommand 在非 Windows 平台不做额外进程属性配置。
//
// 参数说明：
// - cmd：即将启动的 frpc 命令对象（当前实现不使用该参数）。
func configureCommand(cmd *exec.Cmd) {
}
