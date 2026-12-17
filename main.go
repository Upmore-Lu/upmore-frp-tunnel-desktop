// Package main 是 Upmore FRP Tunnel 桌面客户端的程序主包。
//
// 本文件负责：
// 1. 定义 Wails 桌面应用的启动入口；
// 2. 将 frontend/dist 静态页面嵌入可执行文件；
// 3. 配置窗口尺寸、背景色、关闭隐藏到托盘、生命周期回调和应用对象绑定。
//
// 启动关系说明：
// - Wails 启动后会调用 App.startup 初始化登录会话和系统托盘；
// - 前端页面通过 window.go.main.App.xxx 调用 App 暴露的导出方法；
// - 应用退出时 Wails 会调用 App.shutdown 清理 frpc 子进程和临时配置。
package main

import (
	"embed"

	"github.com/wailsapp/wails/v2"
	"github.com/wailsapp/wails/v2/pkg/options"
	"github.com/wailsapp/wails/v2/pkg/options/assetserver"
)

// assets 将 frontend/dist 目录下的所有前端静态文件（index.html、样式、脚本等）
// 通过 go:embed 编译进最终的可执行文件，运行时无需额外部署前端资源目录。
//
// 注意事项：
// - go:embed 指令必须紧挨在变量声明上方，并且中间不能有空行；
// - “all:” 前缀表示连以下划线或点开头的文件也一并嵌入。
//
//go:embed all:frontend/dist
var assets embed.FS

// updateLogJSON 将版本日志文件 update_log_list/update_log.json 嵌入可执行文件，
// 供前端“版本说明”弹框通过 GetVersionLog 读取，运行时无需额外文件。
//
//go:embed update_log_list/update_log.json
var updateLogJSON []byte

// main 是 Go 程序入口，创建 App 实例并通过 Wails 启动桌面窗口。
func main() {
	// 1. 创建应用实例
	// NewApp 会初始化日志缓冲区，其它字段在 startup 生命周期中按需赋值。
	app := NewApp()

	// 2. 启动 Wails 桌面应用
	// 配置项说明：
	// - Title：窗口标题栏文本；
	// - Width / Height：窗口默认宽高（像素）；
	// - MinWidth / MinHeight：窗口允许缩放到的最小尺寸，避免布局被压坏；
	// - BackgroundColour：窗口首次渲染前的背景色，使用 Upmore 深色主题底色 #07090D；
	// - HideWindowOnClose：点击窗口关闭按钮时不退出进程，而是隐藏到系统托盘；
	// - AssetServer：将嵌入的静态资源交给 Wails 本地协议服务器；
	// - OnStartup / OnShutdown：应用启动与退出时的生命周期回调；
	// - Bind：把 App 结构体的导出方法绑定给前端 JavaScript 调用。
	err := wails.Run(&options.App{
		Title:             "Upmore FRP Tunnel",                           // 窗口标题
		Width:             480,                                           // 默认窗口宽度（登录页固定宽度 480，登录成功后切换为主界面 900）
		Height:            680,                                           // 默认窗口高度
		MinWidth:          480,                                           // 最小窗口宽度（登录页固定宽度）
		MaxWidth:          480,                                           // 最大窗口宽度（登录页固定宽度，登录成功后解除）
		MinHeight:         560,                                           // 最小窗口高度
		BackgroundColour:  &options.RGBA{R: 244, G: 246, B: 248, A: 255}, // 窗口背景色（默认亮色 #F4F6F8）
		HideWindowOnClose: true,                                          // 关闭窗口时隐藏到托盘
		AssetServer: &assetserver.Options{
			Assets: assets, // 嵌入的前端静态资源
		},
		OnStartup:  app.startup,  // 应用启动回调
		OnShutdown: app.shutdown, // 应用退出回调
		// 单实例锁：重复启动时激活已有窗口，避免多个实例互相抢占同一凭证与子域名
		SingleInstanceLock: &options.SingleInstanceLock{
			UniqueId: "upmore-frp-tunnel-desktop",
			OnSecondInstanceLaunch: func(data options.SecondInstanceData) {
				go app.showMainWindowFromTray()
			},
		},
		Bind: []interface{}{
			app, // 绑定应用对象供前端调用
		},
	})

	// 3. 处理启动异常
	// Wails 启动失败（例如缺少 WebView2 运行时）时将错误打印到标准输出，便于排查问题。
	if err != nil {
		println("Error:", err.Error())
	}
}
