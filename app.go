// 文件说明：app.go 是客户端的应用核心对象所在文件。
//
// 主要职责：
//  1. 定义 Wails 绑定的 App 结构体，维护登录状态、凭证、frpc 运行状态和日志；
//  2. 向 Wails 生命周期注册 startup / shutdown 回调；
//  3. 向前端提供登录、退出、领取凭证、获取凭证状态、子域名检查、端口检测、
//     复制文本、打开浏览器、退出客户端等方法；
//  4. 提供日志追加和 Wails 事件推送等内部辅助方法。
//
// 并发说明：
// App 的方法可能由前端调用、frpc 输出读取协程、frpc 退出等待协程、托盘菜单协程
// 同时访问，因此所有共享字段（session、credential、running、cmd、logs 等）都必须
// 在持有 a.mu 互斥锁时读写；网络请求、启动进程等耗时操作放在锁外执行，避免界面卡死。
package main

import (
	"context"
	"encoding/json"
	"fmt"
	"net"
	"os"
	"os/exec"
	"strings"
	"sync"
	"time"

	"github.com/wailsapp/wails/v2/pkg/runtime"
)

// appVersion 客户端版本号。
// 每次发版时需要与 update_log_list/update_log.json 中最新版本号保持一致。
const appVersion = "1.0.4"

const (
	// loginWindowWidth 登录页固定窗口宽度（保证登录表单占满可用宽度）。
	loginWindowWidth = 480
	// loginWindowHeight 登录页默认窗口高度。
	loginWindowHeight = 680
	// loginWindowMinHeight 登录页最小窗口高度。
	loginWindowMinHeight = 560
	// mainWindowWidth 主界面默认窗口宽度。
	mainWindowWidth = 900
	// mainWindowHeight 主界面默认窗口高度。
	mainWindowHeight = 640
	// mainWindowMinWidth 主界面最小窗口宽度。
	mainWindowMinWidth = 760
	// mainWindowMinHeight 主界面最小窗口高度。
	mainWindowMinHeight = 540
)

// appReleaseTime 当前客户端版本的发布时间（本地时间 yyyy-MM-dd HH:mm:ss）。
// 用于与服务端返回的最新版本发布时间比较，避免本地开发版本较新时被旧版本误提示更新。
// 每次发版时需要与 update_log_list/update_log.json 中最新版本的 update_time_string 保持一致。
const appReleaseTime = "2026-12-22 02:50:05"

// App 应用结构体，是 Wails 服务端绑定的核心对象。
// 前端通过 window.go.main.App.<方法名> 调用本结构体的导出方法。
type App struct {
	ctx         context.Context // Wails 运行时上下文，用于窗口、剪贴板、事件、退出等系统能力
	mu          sync.Mutex      // 保护本结构体共享字段的互斥锁
	session     SessionData     // 当前登录会话（包含 access_token、账号、显示名、身份类型）
	loggedIn    bool            // 当前是否处于已登录状态
	credential  *CredentialData // 当前内存中的凭证；nil 表示尚未领取或已清理，Token 不落盘
	running          bool            // frpc 隧道当前是否处于运行/重连流程中
	tunnelReady      bool            // frpc 是否已完成登录与代理启动；启动阶段退出由启动流程处理而不触发自动重连
	reconnecting     bool            // 是否正在自动重连
	reconnectAttempt int             // 当前自动重连尝试序号(从1开始)
	reconnectTimer   *time.Timer     // 自动重连定时器
	cmd              *exec.Cmd       // 当前运行的 frpc 子进程；nil 表示未运行
	configPath       string          // 当前 frpc 临时配置文件路径，用于停止或退出时删除
	logs             []LogLine       // 连接日志缓冲区（最多保留 500 行）
	startedAt        int64           // 本次隧道启动时间（毫秒级 Unix 时间戳）
	publicURLs       []string        // 本次运行生成的公网访问地址列表
	expireTimer      *time.Timer     // 凭证到期自动停止定时器
	lastTunnels      []TunnelInput   // 最近一次成功启动的隧道配置，供托盘“启动/停止”与自动重连复用
	quitting         bool            // 是否正在退出客户端，预留用于区分关闭窗口与真正退出
}

// NewApp 创建 App 实例，并预分配日志切片容量。
//
// 返回值：
// - *App：可直接传给 Wails Bind 的应用对象。
func NewApp() *App {
	return &App{
		logs: make([]LogLine, 0, 128),
	}
}

// startup 是 Wails 启动回调。
//
// 执行时机：Wails 窗口与运行时初始化完成后调用。
// 主要步骤：
// 1. 保存 Wails 上下文，供后续系统能力调用；
// 2. 尝试从系统凭据存储/回落文件恢复上次登录状态；
// 3. 在独立协程中启动系统托盘，避免阻塞 Wails 主循环。
func (a *App) startup(ctx context.Context) {
	// 1. 保存 Wails 运行时上下文
	a.ctx = ctx

	// 2. 恢复记住的登录会话
	if session, ok := loadSession(); ok {
		a.session = session
		a.loggedIn = true
	}

	// 2-1. 已恢复登录态时直接切到主界面窗口宽度，未登录保持登录页固定宽度
	if a.loggedIn {
		a.applyMainWindowLayout()
	}

	// 3. 启动系统托盘（放到独立协程中，不阻塞窗口初始化）
	go runTray(a)
}

// applyLoginWindowLayout 切换为登录页窗口布局。
// 登录页宽度固定为 loginWindowWidth，避免首次打开窗口过宽、登录表单两侧留白过大。
func (a *App) applyLoginWindowLayout() {
	if a.ctx == nil {
		return
	}
	runtime.WindowSetMaxSize(a.ctx, 0, 0)                                   // 先解除旧的最大尺寸限制
	runtime.WindowSetMinSize(a.ctx, loginWindowWidth, loginWindowMinHeight) // 设置登录页最小高度
	runtime.WindowSetMaxSize(a.ctx, loginWindowWidth, 0)                    // 锁定宽度为登录页固定宽度
	runtime.WindowSetSize(a.ctx, loginWindowWidth, loginWindowHeight)       // 应用登录页默认尺寸
}

// applyMainWindowLayout 切换为主界面窗口布局。
// 登录成功后恢复标准窗口宽度与最小尺寸限制，保证主界面双栏布局完整显示。
func (a *App) applyMainWindowLayout() {
	if a.ctx == nil {
		return
	}
	runtime.WindowSetMaxSize(a.ctx, 0, 0)                                    // 解除登录页宽度锁定
	runtime.WindowSetMinSize(a.ctx, mainWindowMinWidth, mainWindowMinHeight) // 恢复主界面最小尺寸
	runtime.WindowSetSize(a.ctx, mainWindowWidth, mainWindowHeight)          // 恢复主界面默认尺寸
}

// shutdown 是 Wails 退出回调。
//
// 执行时机：应用即将退出时调用，负责停止 frpc 子进程并清理临时配置。
func (a *App) shutdown(ctx context.Context) {
	a.mu.Lock()
	a.quitting = true
	a.mu.Unlock()
	a.StopTunnel()
}

// GetAppInfo 返回客户端基础信息，供前端启动时展示版本、服务端地址、frpc 状态等。
//
// 说明：该方法在锁外调用 findFrpcBinary 检查本地 frpc，再把共享状态复制出来返回。
func (a *App) GetAppInfo() AppInfo {
	// 1. 检查本地 frpc 可执行文件
	frpcPath, frpcErr := findFrpcBinary()

	// 2. 在锁内读取登录信息快照
	a.mu.Lock()
	loggedIn := a.loggedIn
	account := a.session.Account
	username := a.session.Username
	a.mu.Unlock()

	// 3. 组装并返回基础信息
	return AppInfo{
		Version:       appVersion,
		ServerAddr:    frpServerAddr(),
		ServerPort:    frpServerPort(),
		FrpcAvailable: frpcErr == nil,
		FrpcPath:      frpcPath,
		LoggedIn:      loggedIn,
		Account:       account,
		Username:      username,
		ApiBase:       apiBaseURL(),
	}
}

// GetVersionLog 读取内嵌的客户端版本日志 update_log_list/update_log.json。
//
// 返回 Data 字段：
// - versionExplainList：版本条目数组，每项包含 version、updateTimeString、explainList；
// - explainList 每条包含 type、typeExplain（中文类型词）、explain、specify。
// 供前端底部状态栏 Cv 版本入口打开“版本日志”弹框。
func (a *App) GetVersionLog() ActionResult {
	// 1. 解析内嵌的 update_log.json
	var file VersionLogFile
	if err := json.Unmarshal(updateLogJSON, &file); err != nil {
		return ActionResult{Success: false, Message: "读取版本日志失败"}
	}

	// 2. 转换为前端易读结构，并补充中文类型词
	list := make([]map[string]interface{}, 0, len(file.VersionExplainList))
	for _, entry := range file.VersionExplainList {
		explains := make([]UpdateExplain, 0, len(entry.ExplainList))
		for _, item := range entry.ExplainList {
			explains = append(explains, UpdateExplain{
				Type:        item.Type,
				TypeExplain: versionTypeExplain(item.Type),
				Explain:     item.Explain,
				Specify:     item.Specify,
			})
		}
		list = append(list, map[string]interface{}{
			"version":          entry.Version,
			"updateTimeString": entry.UpdateTimeString,
			"explainList":      explains,
		})
	}
	return ActionResult{
		Success: true,
		Message: "获取版本日志成功",
		Data: map[string]interface{}{
			"versionExplainList": list,
		},
	}
}

// versionTypeExplain 将 update_log.json 中的英文类型词转换为中文类型词。
func versionTypeExplain(explainType string) string {
	switch explainType {
	case "add":
		return "新增"
	case "update":
		return "更新"
	case "fix":
		return "修复"
	case "remove":
		return "移除"
	default:
		return "更新"
	}
}

// GetRememberedSession 获取“记住登录状态”的会话信息。
//
// 说明：该方法只读取内存中的登录状态，不访问网络；前端据此决定进入登录页还是主界面。
// 返回 Data 字段：
// - loggedIn：是否已登录；
// - account：登录账号；
// - username：显示名称；
// - loginType：登录身份类型（由服务端定义）。
func (a *App) GetRememberedSession() ActionResult {
	a.mu.Lock()
	defer a.mu.Unlock()

	// 1. 未登录或没有 access_token 时返回未登录状态
	if !a.loggedIn || strings.TrimSpace(a.session.AccessToken) == "" {
		return ActionResult{
			Success: true,
			Message: "未登录",
			Data:    map[string]interface{}{"loggedIn": false},
		}
	}

	// 2. 返回已恢复的登录会话信息
	return ActionResult{
		Success: true,
		Message: "已恢复登录状态",
		Data: map[string]interface{}{
			"loggedIn":  true,
			"account":   a.session.Account,
			"username":  a.session.Username,
			"loginType": a.session.LoginType,
		},
	}
}

// Login 登录 Upmore 账号并保存登录状态。
//
// 参数说明：
// - account：登录账号（账号名或邮箱），会自动去除首尾空白；
// - password：登录密码。
//
// 返回：
// - 成功时返回账号基本信息，并把 access_token 保存到内存和系统凭据存储；
// - 失败时返回具体的错误提示。
func (a *App) Login(account string, password string) ActionResult {
	// 1. 基础参数校验
	account = strings.TrimSpace(account)
	if account == "" {
		return ActionResult{Success: false, Message: "请输入账号"}
	}
	if password == "" {
		return ActionResult{Success: false, Message: "请输入密码"}
	}

	// 2. 调用服务端登录接口
	data, err := apiLogin(account, password)
	if err != nil {
		return ActionResult{Success: false, Message: err.Error()}
	}

	// 3. 统一保存登录状态并返回结果
	return a.finishLogin(account, data)
}

// SendLoginCode 发送登录邮箱验证码。
//
// 参数说明：
// - email：接收验证码的注册邮箱。
//
// 返回：
// - 成功时返回发送提示，失败时返回具体错误原因。
func (a *App) SendLoginCode(email string) ActionResult {
	// 1. 基础参数校验
	email = strings.TrimSpace(email)
	if email == "" {
		return ActionResult{Success: false, Message: "请输入邮箱"}
	}
	if !strings.Contains(email, "@") {
		return ActionResult{Success: false, Message: "请输入正确的邮箱"}
	}

	// 2. 调用服务端发送邮箱验证码
	message, err := apiSendLoginCode(email)
	if err != nil {
		return ActionResult{Success: false, Message: err.Error()}
	}
	if message == "" {
		message = "验证码已发送，请查收邮箱"
	}

	// 3. 返回发送结果
	return ActionResult{Success: true, Message: message}
}

// LoginByCode 使用邮箱验证码登录并保存登录状态。
//
// 参数说明：
// - email：注册邮箱；
// - code：邮箱收到的验证码。
//
// 返回：
// - 成功时返回账号基本信息，并把 access_token 保存到内存和系统凭据存储；
// - 失败时返回具体的错误提示。
func (a *App) LoginByCode(email string, code string) ActionResult {
	// 1. 基础参数校验
	email = strings.TrimSpace(email)
	code = strings.TrimSpace(code)
	if email == "" {
		return ActionResult{Success: false, Message: "请输入邮箱"}
	}
	if code == "" {
		return ActionResult{Success: false, Message: "请输入验证码"}
	}

	// 2. 调用服务端验证码登录接口
	data, err := apiLoginByCode(email, code)
	if err != nil {
		return ActionResult{Success: false, Message: err.Error()}
	}

	// 3. 统一保存登录状态并返回结果
	return a.finishLogin(email, data)
}

// finishLogin 保存登录会话并组装统一登录返回结果。
//
// 参数说明：
// - input_account：登录时输入的账号或邮箱，用于服务端未返回账号字段时兜底展示；
// - data：登录接口返回的统一登录数据。
//
// 返回：
// - 成功时返回账号基本信息，并把 access_token 保存到内存和系统凭据存储。
func (a *App) finishLogin(input_account string, data LoginData) ActionResult {
	// 1. 计算显示名称：优先登录对象名称，其次账号，最后输入账号
	username := strings.TrimSpace(data.LoginObjectName)
	if username == "" {
		username = strings.TrimSpace(data.Account)
	}
	if username == "" {
		username = input_account
	}

	// 2. 组装会话数据并持久化（系统凭据存储优先，失败则回落本地文件）
	session := SessionData{
		AccessToken: data.AccessToken,
		Account:     firstNonEmpty(data.Account, input_account),
		Username:    username,
		LoginType:   data.LoginType,
	}
	if err := saveSession(session); err != nil {
		// 保存失败不阻断登录，但写一条警告日志方便排查
		a.appendLog("WARN", "保存登录状态失败: "+err.Error())
	}

	// 3. 更新内存登录状态并清空旧凭证（新登录需要重新领取凭证）
	a.mu.Lock()
	a.session = session
	a.loggedIn = true
	a.credential = nil
	a.mu.Unlock()

	// 3-1. 登录成功后切换为主界面窗口布局
	a.applyMainWindowLayout()

	// 4. 返回登录结果
	return ActionResult{
		Success: true,
		Message: "登录成功",
		Data: map[string]interface{}{
			"loggedIn":      true,
			"account":       session.Account,
			"username":      session.Username,
			"loginType":     session.LoginType,
			"loginTypeName": data.LoginTypeName,
		},
	}
}

// Logout 退出登录：停止隧道、清理凭据存储并清空内存会话。
func (a *App) Logout() ActionResult {
	// 1. 先停止正在运行的隧道，避免退出后 frpc 残留
	a.StopTunnel()

	// 2. 清除系统凭据存储和本地回落文件
	clearSession()

	// 3. 清空内存中的登录状态与凭证
	a.mu.Lock()
	a.session = SessionData{}
	a.loggedIn = false
	a.credential = nil
	a.mu.Unlock()

	// 3-1. 退出后切回登录页固定宽度布局
	a.applyLoginWindowLayout()

	return ActionResult{Success: true, Message: "已退出登录"}
}

// IssueCredential 领取或续期凭证。
//
// 说明：
// - 凭证有效期自领取或续期时刻起 6 小时，可跨自然日；
// - 再次调用会轮换令牌，旧令牌立即失效；
// - 明文令牌只保存在内存中，不返回给前端也不落盘。
func (a *App) IssueCredential() ActionResult {
	// 1. 读取登录令牌（在锁内取快照）
	a.mu.Lock()
	accessToken := a.session.AccessToken
	loggedIn := a.loggedIn
	a.mu.Unlock()
	if !loggedIn || strings.TrimSpace(accessToken) == "" {
		return ActionResult{Success: false, Message: "请先登录"}
	}

	// 2. 调用服务端领取凭证
	credential, err := apiIssueCredential(accessToken)
	if err != nil {
		return ActionResult{Success: false, Message: err.Error()}
	}

	// 3. 保存凭证到内存（保存副本，避免外部修改）
	a.mu.Lock()
	copyCredential := credential
	a.credential = &copyCredential
	a.mu.Unlock()

	// 4. 记录日志并返回给前端（不包含明文 Token）
	a.appendLog("INFO", fmt.Sprintf("已领取凭证，有效期至 %s", formatMillis(credential.ExpireTime)))
	return ActionResult{
		Success: true,
		Message: "领取凭证成功",
		Data: map[string]interface{}{
			"credentialId":   credential.CredentialID,
			"credentialDate": credential.CredentialDate,
			"expireTime":     credential.ExpireTime,
			"maxTunnelNums":  credential.MaxTunnelNums,
			"username":       credential.Username,
		},
	}
}

// RenewCredential 续期当前凭证；隧道运行中时使用新令牌自动重启 frpc。
//
// 说明：
// - 先调用服务端领取/续期接口，成功后再更新内存凭证；
// - 隧道运行中时先停止旧 frpc，再用新令牌重新启动，尽量缩短中断时间；
// - 明文令牌只保存在内存中，不返回给前端也不落盘。
func (a *App) RenewCredential() ActionResult {
	// 1. 读取登录令牌与隧道运行状态
	a.mu.Lock()
	accessToken := a.session.AccessToken
	loggedIn := a.loggedIn
	wasRunning := a.running
	lastTunnels := append([]TunnelInput(nil), a.lastTunnels...)
	a.mu.Unlock()
	if !loggedIn || strings.TrimSpace(accessToken) == "" {
		return ActionResult{Success: false, Message: "请先登录"}
	}

	// 2. 调用服务端领取/续期凭证
	credential, err := apiIssueCredential(accessToken)
	if err != nil {
		return ActionResult{Success: false, Message: err.Error()}
	}

	// 3. 更新内存凭证
	a.mu.Lock()
	copyCredential := credential
	a.credential = &copyCredential
	a.mu.Unlock()
	a.appendLog("INFO", fmt.Sprintf("凭证已续期，有效期至 %s", formatMillis(credential.ExpireTime)))

	// 4. 隧道运行中时用新令牌重新启动 frpc
	if wasRunning && len(lastTunnels) > 0 {
		a.stopTunnelInternal("凭证续期")
		restartResult := a.StartTunnel(lastTunnels)
		if !restartResult.Success {
			return ActionResult{Success: false, Message: "凭证已续期，但隧道重新连接失败：" + restartResult.Message}
		}
		return ActionResult{
			Success: true,
			Message: "续期成功",
			Data: map[string]interface{}{
				"credentialId":   credential.CredentialID,
				"credentialDate": credential.CredentialDate,
				"expireTime":     credential.ExpireTime,
				"maxTunnelNums":  credential.MaxTunnelNums,
				"restarted":      true,
				"publicUrls":     restartResult.Data["publicUrls"],
			},
		}
	}

	// 5. 未运行隧道时只更新凭证
	return ActionResult{
		Success: true,
		Message: "续期成功",
		Data: map[string]interface{}{
			"credentialId":   credential.CredentialID,
			"credentialDate": credential.CredentialDate,
			"expireTime":     credential.ExpireTime,
			"maxTunnelNums":  credential.MaxTunnelNums,
			"restarted":      false,
		},
	}
}

// GetCurrentCredential 获取当前账号凭证状态（不会轮换令牌）。
//
// 说明：用于客户端恢复界面时展示凭证是否仍有效、已绑定哪些子域名。
func (a *App) GetCurrentCredential() ActionResult {
	// 1. 读取登录令牌
	a.mu.Lock()
	accessToken := a.session.AccessToken
	loggedIn := a.loggedIn
	a.mu.Unlock()
	if !loggedIn || strings.TrimSpace(accessToken) == "" {
		return ActionResult{Success: false, Message: "请先登录"}
	}

	// 2. 调用服务端查询当前凭证状态
	data, err := apiGetCurrentCredential(accessToken)
	if err != nil {
		return ActionResult{Success: false, Message: err.Error()}
	}

	// 3. 把隧道绑定列表转换为前端易读的 map 数组
	tunnelList := make([]map[string]interface{}, 0, len(data.TunnelList))
	for _, item := range data.TunnelList {
		tunnelList = append(tunnelList, map[string]interface{}{
			"id":          item.ID,
			"proxyName":   item.ProxyName,
			"subdomain":   item.Subdomain,
			"onlineState": item.OnlineState,
		})
	}

	// 4. 返回凭证状态和绑定列表
	return ActionResult{
		Success: true,
		Message: "获取凭证成功",
		Data: map[string]interface{}{
			"credentialId":   data.CredentialID,
			"credentialDate": data.CredentialDate,
			"expireTime":     data.ExpireTime,
			"maxTunnelNums":  data.MaxTunnelNums,
			"active":         data.Active,
			"tunnelList":     tunnelList,
		},
	}
}

// CheckSubdomain 检查子域名格式与当前占用情况。
//
// 参数说明：
// - subdomain：用户输入的原始子域名前缀（会自动 trim 后发给服务端）。
//
// 返回 Data：
// - available：是否可用；
// - normalizedSubdomain：服务端规范化后的子域名；
// - reason：不可用原因。
func (a *App) CheckSubdomain(subdomain string) ActionResult {
	// 1. 读取登录令牌
	a.mu.Lock()
	accessToken := a.session.AccessToken
	loggedIn := a.loggedIn
	a.mu.Unlock()
	if !loggedIn || strings.TrimSpace(accessToken) == "" {
		return ActionResult{Success: false, Message: "请先登录"}
	}

	// 2. 调用服务端子域名检查接口
	data, err := apiCheckSubdomain(accessToken, strings.TrimSpace(subdomain))
	if err != nil {
		return ActionResult{Success: false, Message: err.Error()}
	}

	// 3. 返回检查结果
	return ActionResult{
		Success: true,
		Message: "检查完成",
		Data: map[string]interface{}{
			"available":           data.Available,
			"normalizedSubdomain": data.NormalizedSubdomain,
			"reason":              data.Reason,
		},
	}
}

// CheckClientUpdate 检查客户端是否有新版本（仅启动时调用一次）。
//
// 判断逻辑：
// 1. 调用服务端公开版本检查接口获取最新版本号、发布时间、更新说明和工具详情页地址；
// 2. 最新版本号与本地 appVersion 不同，且发布时间晚于本地 appReleaseTime 时才提示；
// 3. 网络失败或解析失败时返回 Success=false，前端静默忽略，不干扰用户操作。
//
// 返回 Data：
// - hasUpdate：是否需要提示更新；
// - currentVersion：当前客户端版本；
// - version：最新版本号；
// - updateTimeString：最新版本发布时间；
// - explainList：更新内容列表（type/typeExplain/explain/specify）；
// - detailUrl：点击“前往网页下载”兜底时打开的工具详情页地址；
// - downloadUrl：最新版本 Windows 客户端安装包下载地址（供自动更新下载）。
func (a *App) CheckClientUpdate() ActionResult {
	// 1. 请求服务端最新版本信息
	data, err := apiClientVersion()
	if err != nil {
		return ActionResult{Success: false, Message: err.Error()}
	}

	// 2. 比较版本号与发布时间（不做数值分段比较，遵循 update_log 首项与发布时间约定）
	latestVersion := strings.TrimSpace(data.Version)
	if latestVersion == "" {
		return ActionResult{Success: false, Message: "未获取到客户端版本号"}
	}
	localReleaseTime, parseErr := time.ParseInLocation("2006-01-02 15:04:05", appReleaseTime, time.Local)
	hasUpdate := latestVersion != appVersion && (parseErr != nil || data.CreateTime > localReleaseTime.UnixMilli())
	if parseErr != nil {
		// 本地发布时间配置异常时退化为仅比较版本号
		hasUpdate = latestVersion != appVersion
	}

	// 3. 把更新条目转换为前端易读取的 map 数组
	explainList := make([]map[string]interface{}, 0, len(data.ExplainList))
	for _, item := range data.ExplainList {
		explainList = append(explainList, map[string]interface{}{
			"type":        item.Type,
			"typeExplain": item.TypeExplain,
			"explain":     item.Explain,
			"specify":     item.Specify,
		})
	}
	detailURL := strings.TrimSpace(data.DetailURL)
	if detailURL == "" {
		detailURL = "https://upmore.cn/workbench/tools/frp_tunnel"
	}

	// 4. 返回检查结果
	return ActionResult{
		Success: true,
		Message: "检查更新完成",
		Data: map[string]interface{}{
			"hasUpdate":        hasUpdate,
			"currentVersion":   appVersion,
			"version":          latestVersion,
			"updateTimeString": data.UpdateTimeString,
			"createTime":       data.CreateTime,
			"explainList":      explainList,
			"detailUrl":        detailURL,
			"downloadUrl":      strings.TrimSpace(data.DownloadURL),
		},
	}
}

// showMainWindowFromTray 恢复并显示被隐藏或最小化的主窗口。
// 托盘菜单“显示主窗口”与托盘图标左键双击共用此方法。
func (a *App) showMainWindowFromTray() {
	if a.ctx == nil {
		return
	}
	runtime.WindowUnminimise(a.ctx)
	runtime.WindowShow(a.ctx)
	// Windows 下再通过 Win32 ShowWindow/SetForegroundWindow 兜底，避免从消息回调异步恢复窗口时偶发不显示
	showMainWindowNative()
}

// checkUpdateFromTray 处理托盘菜单“检查更新”点击。
// 先恢复并显示主窗口，再通过事件通知前端执行手动检查更新，保证更新弹框或“已是最新版本”提示可见。
func (a *App) checkUpdateFromTray() {
	if a.ctx == nil {
		return
	}
	a.showMainWindowFromTray()
	runtime.EventsEmit(a.ctx, "tray-check-update")
}

// CheckLocalPort 检测本地 127.0.0.1 指定端口是否有服务监听。
//
// 参数说明：
// - port：本地端口（1–65535）。
//
// 返回 Data：
// - available：端口是否可连接；
// - port：检测的端口；
// - message：给界面展示的提示文本。
//
// 说明：无论端口是否可用，Success 都返回 true（表示检测动作本身成功），
// 由 Data.available 表达检测结果。
func (a *App) CheckLocalPort(port int) ActionResult {
	// 1. 校验端口范围
	if port < 1 || port > 65535 {
		return ActionResult{
			Success: true,
			Message: "端口不合法",
			Data: map[string]interface{}{
				"available": false,
				"port":      port,
				"message":   "端口需在 1–65535 之间",
			},
		}
	}

	// 2. 尝试与本地端口建立 TCP 连接，超时 700 毫秒
	address := fmt.Sprintf("127.0.0.1:%d", port)
	conn, err := net.DialTimeout("tcp", address, 700*time.Millisecond)
	if err != nil {
		return ActionResult{
			Success: true,
			Message: "未检测到服务",
			Data: map[string]interface{}{
				"available": false,
				"port":      port,
				"message":   "未检测到本地服务监听 " + address,
			},
		}
	}
	// 连接成功立即关闭，避免占用本地服务连接数
	_ = conn.Close()
	return ActionResult{
		Success: true,
		Message: "本地服务可用",
		Data: map[string]interface{}{
			"available": true,
			"port":      port,
			"message":   "本地服务可用",
		},
	}
}

// CopyText 把文本写入系统剪贴板。
//
// 参数说明：
// - text：需要复制的文本，例如公网访问地址。
func (a *App) CopyText(text string) ActionResult {
	if a.ctx == nil {
		return ActionResult{Success: false, Message: "客户端尚未初始化"}
	}
	if err := runtime.ClipboardSetText(a.ctx, text); err != nil {
		return ActionResult{Success: false, Message: "复制失败: " + err.Error()}
	}
	return ActionResult{Success: true, Message: "已复制"}
}

// OpenURL 使用系统默认浏览器打开指定链接。
//
// 参数说明：
// - targetURL：需要打开的完整 URL，例如 https://demo.frp.upmore.cn 或官网注册地址。
func (a *App) OpenURL(targetURL string) ActionResult {
	if a.ctx == nil {
		return ActionResult{Success: false, Message: "客户端尚未初始化"}
	}
	if strings.TrimSpace(targetURL) == "" {
		return ActionResult{Success: false, Message: "地址为空"}
	}
	runtime.BrowserOpenURL(a.ctx, targetURL)
	return ActionResult{Success: true, Message: "已打开"}
}

// Quit 完全退出客户端：停止隧道、关闭托盘并通知 Wails 退出进程。
func (a *App) Quit() {
	// 1. 标记正在退出
	a.mu.Lock()
	a.quitting = true
	a.mu.Unlock()

	// 2. 停止隧道并关闭托盘
	a.StopTunnel()
	quitTray()

	// 3. 通知 Wails 退出应用
	if a.ctx != nil {
		runtime.Quit(a.ctx)
	}
}

// appendLog 向日志缓冲区追加一行日志，并通过 Wails 事件推送给前端日志面板。
//
// 参数说明：
// - level：日志级别标签，例如 INFO、WARN、FRPC；
// - text：日志正文。
//
// 说明：日志缓冲区最多保留最近 500 行，避免长时间运行占用过多内存。
func (a *App) appendLog(level string, text string) {
	// 1. 生成带时间戳的日志结构
	now := time.Now()
	line := LogLine{
		Time:  now.UnixMilli(),
		Clock: now.Format("15:04:05"),
		Text:  "[" + level + "] " + text,
	}

	// 2. 在锁内写入缓冲区并截断旧日志
	a.mu.Lock()
	a.logs = append(a.logs, line)
	if len(a.logs) > 500 {
		a.logs = a.logs[len(a.logs)-500:]
	}
	a.mu.Unlock()

	// 3. 推送事件给前端（事件名 tunnel-log，由前端 EventsOn 监听）
	a.emit("tunnel-log", line)
}

// emit 通过 Wails 运行时向前端广播事件。
//
// 参数说明：
// - eventName：前端监听的事件名，例如 tunnel-log、tunnel-state；
// - data：可选事件参数，例如日志行、隧道状态对象或提示文本。
//
// 说明：如果 Wails 上下文尚未初始化（例如测试环境），直接忽略，避免空指针。
func (a *App) emit(eventName string, data ...interface{}) {
	if a.ctx == nil {
		return
	}
	runtime.EventsEmit(a.ctx, eventName, data...)
}

// formatMillis 把毫秒级 Unix 时间戳格式化为本地时间文本。
//
// 参数说明：
// - ms：毫秒级 Unix 时间戳；小于等于 0 表示无效时间。
//
// 返回值：格式化后的时间文本，格式为 yyyy-MM-dd HH:mm:ss；无效时间返回“—”。
func formatMillis(ms int64) string {
	if ms <= 0 {
		return "—"
	}
	return time.UnixMilli(ms).Format("2006-01-02 15:04:05")
}

// firstNonEmpty 返回参数列表中第一个去除空白后非空的字符串。
//
// 参数说明：
// - values：待检查的字符串列表。
//
// 返回值：第一个非空字符串；全部为空时返回空字符串。
func firstNonEmpty(values ...string) string {
	for _, v := range values {
		if strings.TrimSpace(v) != "" {
			return v
		}
	}
	return ""
}

// envOrDefault 读取环境变量，若为空则返回默认值。
//
// 参数说明：
// - key：环境变量名；
// - fallback：未设置或设置为空白时的默认值。
func envOrDefault(key string, fallback string) string {
	if value := strings.TrimSpace(os.Getenv(key)); value != "" {
		return value
	}
	return fallback
}
