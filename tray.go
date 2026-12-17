// 文件说明：tray.go 负责系统托盘的创建、菜单事件处理和退出清理。
//
// 托盘交互：
// 1. 左键单击：不弹出菜单、不做操作；
// 2. 左键双击：恢复并显示主窗口；
// 3. 右键单击：弹出托盘菜单（显示主窗口 / 启动停止隧道 / 检查更新 / 退出）。
//
// 托盘菜单功能：
// 1. “显示主窗口”：把被关闭按钮隐藏的窗口重新显示出来；
// 2. “启动 / 停止隧道”：根据当前运行状态启动或停止 frpc；
// 3. “检查更新”：显示主窗口并通知前端执行一次版本检查；
// 4. “退出”：停止隧道、关闭托盘并完全退出客户端。
//
// 说明：使用 fyne.io/systray 库实现跨平台系统托盘；托盘图标通过 go:embed 嵌入。
// Windows 下左键/双击行为由 tray_hook_windows.go 对 systray 托盘窗口做消息子类化实现。
package main

import (
	_ "embed"

	"fyne.io/systray"
)

// 托盘图标资源：
// 通过 //go:embed 将 assets/tray.ico 编译进可执行文件。
// 使用空白导入 _ "embed" 是因为这里只用到 //go:embed 指令本身，不在代码中引用 embed 包。
//
//go:embed assets/tray.ico
var trayIcon []byte

// runTray 启动系统托盘并监听菜单点击事件。
//
// 参数说明：
// - app：客户端应用对象，用于调用窗口显示、启停隧道和退出方法。
//
// 说明：
// 1. systray.Run 会阻塞当前协程，因此调用方通常使用 go runTray(a) 在后台启动；
// 2. onReady 回调由 systray 在托盘初始化完成后调用，在其中创建菜单项；
// 3. 菜单点击通过 ClickedCh 通道接收，使用独立协程循环监听。
func runTray(app *App) {
	systray.Run(func() {
		// 1. 初始化托盘图标、标题和悬浮提示
		systray.SetIcon(trayIcon)
		systray.SetTitle("Upmore Tunnel")
		systray.SetTooltip("Upmore FRP Tunnel")

		// 2. 创建托盘菜单项
		showItem := systray.AddMenuItem("显示主窗口", "显示 Upmore FRP Tunnel 主窗口")
		toggleItem := systray.AddMenuItem("启动 / 停止隧道", "启动或停止 FRP 隧道")
		checkUpdateItem := systray.AddMenuItem("检查更新", "检查客户端新版本")
		systray.AddSeparator()
		quitItem := systray.AddMenuItem("退出", "退出客户端")

		// 安装托盘左键/双击拦截钩子：单击不弹菜单，双击显示主窗口，右键保留菜单
		installTrayClickHook(app)

		// 3. 启动协程循环监听菜单点击事件
		go func() {
			for {
				select {
				case <-showItem.ClickedCh:
					// 点击“显示主窗口”：恢复被隐藏到托盘的窗口
					go app.showMainWindowFromTray()
				case <-toggleItem.ClickedCh:
					// 点击“启动 / 停止隧道”：放到独立协程执行，避免网络请求和进程操作阻塞菜单事件
					go app.toggleTunnelFromTray()
				case <-checkUpdateItem.ClickedCh:
					// 点击“检查更新”：恢复窗口并通知前端弹出检查结果
					go app.checkUpdateFromTray()
				case <-quitItem.ClickedCh:
					// 点击“退出”：在独立协程中执行退出流程，并结束菜单监听
					go app.Quit()
					return
				}
			}
		}()
	}, func() {
		// onExit 回调：当前退出流程由 App.Quit 统一清理，这里不需要额外操作
	})
}

// quitTray 关闭系统托盘。
// 在 App.Quit 中调用，用于移除托盘图标并结束托盘事件循环。
func quitTray() {
	systray.Quit()
}
