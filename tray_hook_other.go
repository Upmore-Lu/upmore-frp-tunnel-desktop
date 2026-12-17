// 文件说明：tray_hook_other.go 为非 Windows 平台提供托盘点击钩子的空实现，
// 保证 macOS / Linux 构建时 installTrayClickHook 有定义。
//go:build !windows

package main

// installTrayClickHook 非 Windows 平台暂不需要额外托盘点击处理。
func installTrayClickHook(app *App) {
	_ = app
}

// showMainWindowNative 非 Windows 平台不需要 Win32 兜底显示窗口。
func showMainWindowNative() {}
