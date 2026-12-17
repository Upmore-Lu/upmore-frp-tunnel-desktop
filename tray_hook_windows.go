// 文件说明：tray_hook_windows.go 在 Windows 下接管 fyne.io/systray 隐藏托盘窗口的鼠标消息：
// 1. 左键单击：不弹出菜单、不做操作；
// 2. 左键双击：恢复并显示主窗口；
// 3. 右键单击：原样交给 systray 原生窗口过程弹出托盘菜单。
//
// 说明：fyne.io/systray v1.11.0 的 Windows 实现默认把左键和右键都直接弹出菜单，
// 且没有提供点击回调。这里在该库创建隐藏托盘窗口后对其窗口过程做子类化，
// 只拦截托盘回调消息（WM_USER + 1）中的鼠标事件，其他消息原样交回原窗口过程。
package main

import (
	"syscall"
	"time"
	"unsafe"
)

const (
	// wmSystrayMessage 是 fyne.io/systray v1.11.0 Windows 实现中托盘回调消息编号（WM_USER + 1）。
	wmSystrayMessage = 0x0401
	wmLButtonUp      = 0x0202
	wmLButtonDblClk  = 0x0203
	wmRButtonUp      = 0x0205
	gwlWndProc       = -4
	systrayWindowCls = "SystrayClass"
)

var (
	trayUser32              = syscall.NewLazyDLL("user32.dll")
	procFindWindowW         = trayUser32.NewProc("FindWindowW")
	procSetWindowLongPtrW   = trayUser32.NewProc("SetWindowLongPtrW")
	procSetWindowLongW      = trayUser32.NewProc("SetWindowLongW")
	procCallWindowProcW     = trayUser32.NewProc("CallWindowProcW")
	procShowWindow          = trayUser32.NewProc("ShowWindow")
	procIsIconic            = trayUser32.NewProc("IsIconic")
	procSetForegroundWindow = trayUser32.NewProc("SetForegroundWindow")
	procBringWindowToTop    = trayUser32.NewProc("BringWindowToTop")

	trayHookApp     *App
	trayOldWndProc  uintptr
	trayWndProcFunc uintptr
	trayLastLeftUp  time.Time
)

// installTrayClickHook 在 systray 托盘窗口创建完成后安装左键/双击拦截钩子。
func installTrayClickHook(app *App) {
	if app == nil || trayOldWndProc != 0 {
		return
	}
	className, err := syscall.UTF16PtrFromString(systrayWindowCls)
	if err != nil {
		return
	}
	hwnd, _, _ := procFindWindowW.Call(uintptr(unsafe.Pointer(className)), 0)
	if hwnd == 0 {
		return
	}
	trayHookApp = app
	trayWndProcFunc = syscall.NewCallback(trayHookWndProc)
	old := setWindowLongPtr(hwnd, gwlWndProc, trayWndProcFunc)
	if old == 0 {
		return
	}
	trayOldWndProc = old
}

// setWindowLongPtr 兼容 64 位与 32 位 Windows 设置窗口过程。
func setWindowLongPtr(hwnd uintptr, index int, value uintptr) uintptr {
	if unsafe.Sizeof(uintptr(0)) == 8 {
		r, _, _ := procSetWindowLongPtrW.Call(hwnd, uintptr(index), value)
		return r
	}
	r, _, _ := procSetWindowLongW.Call(hwnd, uintptr(index), value)
	return r
}

// trayHookWndProc 拦截托盘窗口消息并区分左键单击、左键双击与右键。
func trayHookWndProc(hwnd uintptr, msg uint32, wParam, lParam uintptr) uintptr {
	if msg == wmSystrayMessage {
		switch lParam {
		case wmRButtonUp:
			// 右键：交给 systray 原生窗口过程弹出菜单
			return callTrayOldWndProc(hwnd, msg, wParam, lParam)
		case wmLButtonUp:
			// 左键单击不弹菜单；若两次左键抬起间隔小于 500ms 则按双击处理，兼容系统不发送 WM_LBUTTONDBLCLK 的情况
			now := time.Now()
			if !trayLastLeftUp.IsZero() && now.Sub(trayLastLeftUp) <= 500*time.Millisecond {
				trayLastLeftUp = time.Time{}
				showMainWindowAsync()
				return 0
			}
			trayLastLeftUp = now
			return 0
		case wmLButtonDblClk:
			// 左键双击：显示主窗口，并清空单击计时避免重复触发
			trayLastLeftUp = time.Time{}
			showMainWindowAsync()
			return 0
		}
	}
	return callTrayOldWndProc(hwnd, msg, wParam, lParam)
}

// callTrayOldWndProc 调用 systray 原始窗口过程处理消息。
func callTrayOldWndProc(hwnd uintptr, msg uint32, wParam, lParam uintptr) uintptr {
	if trayOldWndProc == 0 {
		return 0
	}
	r, _, _ := procCallWindowProcW.Call(trayOldWndProc, hwnd, uintptr(msg), wParam, lParam)
	return r
}

// showMainWindowAsync 异步恢复并显示主窗口，避免阻塞托盘消息循环。
func showMainWindowAsync() {
	if trayHookApp == nil {
		return
	}
	app := trayHookApp
	go app.showMainWindowFromTray()
}

// showMainWindowNative 通过 Win32 API 兜底显示并前置 Wails 主窗口。
// 背景：窗口被隐藏到托盘后，从托盘回调异步调用 Wails WindowShow 在部分情况下未真正显示窗口。
func showMainWindowNative() {
	mainClass, err := syscall.UTF16PtrFromString("wailsWindow")
	if err != nil {
		return
	}
	hwnd, _, _ := procFindWindowW.Call(uintptr(unsafe.Pointer(mainClass)), 0)
	if hwnd == 0 {
		return
	}
	iconic, _, _ := procIsIconic.Call(hwnd)
	if iconic != 0 {
		procShowWindow.Call(hwnd, 9) // SW_RESTORE
	} else {
		procShowWindow.Call(hwnd, 5) // SW_SHOW
	}
	procSetForegroundWindow.Call(hwnd)
	procBringWindowToTop.Call(hwnd)
}
