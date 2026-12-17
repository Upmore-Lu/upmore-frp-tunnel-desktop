// 文件说明：tunnel.go 负责 frpc 隧道的启动、停止、状态查询、日志读取和配置生成。
//
// 核心流程（StartTunnel）：
// 1. 校验前端提交的隧道配置（1~2 条，端口合法，子域名非空且不重复）；
// 2. 确保当前有可用的今日凭证，没有或已过期时自动重新领取；
// 3. 调用后端保存子域名绑定，拿到后端分配的 proxyName（tunnel-1/tunnel-2）；
// 4. 生成临时 frpc.toml 配置文件（权限 0600）并定位本地 frpc 可执行文件；
// 5. 启动 frpc 子进程，异步读取标准输出/错误输出写入日志面板；
// 6. 设置凭证到期自动停止定时器，到期后自动停止隧道并通知前端；
// 7. 保存运行状态并向前端推送 tunnel-state 事件。
//
// 并发说明：
// - 所有对 a.running、a.cmd、a.configPath、a.logs 等共享字段的访问都必须持有 a.mu；
// - frpc 输出读取和进程退出等待分别在独立协程中执行，不阻塞前端调用。
package main

import (
	"bufio"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"time"
)

const (
	// defaultFrpServerAddr 默认 frps 服务端公网地址，可用环境变量 UPMORE_FRP_SERVER_ADDR 覆盖。
	defaultFrpServerAddr = "47.109.183.75"
	// defaultFrpServerPort 默认 frps 服务端端口（客户端连接端口），可用环境变量 UPMORE_FRP_SERVER_PORT 覆盖。
	defaultFrpServerPort = 60005
	// maxTunnelNums 单个凭证允许同时运行的最大隧道数，与后端默认值 2 保持一致。
	maxTunnelNums = 2
	// frpcStartupTimeout 等待 frpc 登录并启动全部代理的超时时间。
	frpcStartupTimeout = 6 * time.Second
)

// frpServerAddr 返回当前使用的 frps 服务端地址。
// 优先级：环境变量 UPMORE_FRP_SERVER_ADDR > 默认地址 47.109.183.75。
func frpServerAddr() string {
	return envOrDefault("UPMORE_FRP_SERVER_ADDR", defaultFrpServerAddr)
}

// frpServerPort 返回当前使用的 frps 服务端端口。
// 优先级：环境变量 UPMORE_FRP_SERVER_PORT > 默认端口 60005。
// 环境变量格式非法或超出端口范围时回退默认端口，保证客户端不会因配置错误崩溃。
func frpServerPort() int {
	raw := strings.TrimSpace(os.Getenv("UPMORE_FRP_SERVER_PORT"))
	if raw == "" {
		return defaultFrpServerPort
	}
	port, err := strconv.Atoi(raw)
	if err != nil || port < 1 || port > 65535 {
		return defaultFrpServerPort
	}
	return port
}

// StartTunnel 启动 FRP 隧道（由前端“启动隧道”按钮调用）。
//
// 参数说明：
// - tunnels：前端提交的 1~2 条隧道配置，包含本地端口和子域名。
//
// 返回：
// - 成功时返回 publicUrls（公网访问地址列表）、expireTime（凭证过期时间）、credentialId；
// - 失败时返回 Success=false 和具体原因。
func (a *App) StartTunnel(tunnels []TunnelInput) ActionResult {
	// 1. 校验前端传入的隧道配置
	if err := validateTunnelInputs(tunnels); err != nil {
		return ActionResult{Success: false, Message: err.Error()}
	}

	// 2. 在锁内检查登录状态与当前运行状态
	a.mu.Lock()
	if a.running {
		a.mu.Unlock()
		return ActionResult{Success: false, Message: "隧道已在运行，请先停止"}
	}
	loggedIn := a.loggedIn
	accessToken := a.session.AccessToken
	credential := a.credential
	a.mu.Unlock()
	if !loggedIn || strings.TrimSpace(accessToken) == "" {
		return ActionResult{Success: false, Message: "请先登录"}
	}

	// 3. 确保有可用的今日凭证
	// 以下情况需要重新领取：
	// - 内存中还没有凭证（例如刚恢复登录状态但尚未调用 issue）；
	// - 凭证日期不是今天；
	// - 凭证过期时间已经到达或超过。
	now := time.Now().UnixMilli()
	if credential == nil || credential.CredentialDate != todayDateString() || credential.ExpireTime <= now {
		fresh, err := apiIssueCredential(accessToken)
		if err != nil {
			return ActionResult{Success: false, Message: err.Error()}
		}
		a.mu.Lock()
		copyCredential := fresh
		a.credential = &copyCredential
		a.mu.Unlock()
		credential = &copyCredential
		a.appendLog("INFO", "已领取今日凭证")
	}

	// 4. 整理子域名列表并调用后端保存绑定
	// 后端会按提交顺序为每条隧道分配 proxyName：tunnel-1、tunnel-2。
	subdomains := make([]string, 0, len(tunnels))
	for _, tunnel := range tunnels {
		subdomains = append(subdomains, strings.ToLower(strings.TrimSpace(tunnel.Subdomain)))
	}
	saveData, err := apiSaveTunnels(accessToken, subdomains)
	if err != nil {
		return ActionResult{Success: false, Message: err.Error()}
	}
	if len(saveData.TunnelList) != len(tunnels) {
		return ActionResult{Success: false, Message: "后端返回的隧道绑定数量与配置不一致"}
	}

	// 5. 以保存接口返回的过期时间为准更新内存凭证
	a.mu.Lock()
	if credential != nil && saveData.ExpireTime > 0 {
		credential.ExpireTime = saveData.ExpireTime
	}
	a.mu.Unlock()

	// 6. 定位 frpc 可执行文件并生成临时配置文件
	frpcPath, err := findFrpcBinary()
	if err != nil {
		return ActionResult{Success: false, Message: err.Error()}
	}
	configPath, err := writeFrpcConfig(*credential, saveData.TunnelList, tunnels)
	if err != nil {
		return ActionResult{Success: false, Message: err.Error()}
	}

	// 7. 创建 frpc 子进程并获取输出管道
	// configureCommand 在 Windows 下会隐藏控制台窗口，在其它系统为空实现。
	cmd := exec.Command(frpcPath, "-c", configPath)
	configureCommand(cmd)
	stdoutPipe, err := cmd.StdoutPipe()
	if err != nil {
		_ = os.Remove(configPath)
		return ActionResult{Success: false, Message: "创建 frpc 输出管道失败: " + err.Error()}
	}
	stderrPipe, err := cmd.StderrPipe()
	if err != nil {
		_ = os.Remove(configPath)
		return ActionResult{Success: false, Message: "创建 frpc 错误管道失败: " + err.Error()}
	}

	// 8. 启动 frpc 子进程
	if err := cmd.Start(); err != nil {
		_ = os.Remove(configPath)
		return ActionResult{Success: false, Message: "启动 frpc 失败: " + err.Error()}
	}

	// 9. 拼接公网访问地址列表（Nginx 已配置泛域名 HTTPS 转发到 frps）
	publicURLs := make([]string, 0, len(saveData.TunnelList))
	for _, binding := range saveData.TunnelList {
		publicURLs = append(publicURLs, "https://"+binding.Subdomain+".frp.upmore.cn")
	}

	// 10. 在锁内保存运行状态并设置凭证到期自动停止定时器
	startedAt := time.Now().UnixMilli()
	a.mu.Lock()
	a.cmd = cmd
	a.running = true
	a.configPath = configPath
	a.startedAt = startedAt
	a.publicURLs = publicURLs
	a.lastTunnels = append([]TunnelInput(nil), tunnels...)
	if a.expireTimer != nil {
		a.expireTimer.Stop()
		a.expireTimer = nil
	}
	expireTime := credential.ExpireTime
	remaining := time.Until(time.UnixMilli(expireTime))
	if remaining > 0 {
		a.expireTimer = time.AfterFunc(remaining, func() {
			// 到达当天 23:59:59.999 后自动停止隧道并提醒用户
			a.appendLog("WARN", "今日凭证已到期，隧道自动停止")
			a.stopTunnelInternal("凭证到期")
			a.emit("tunnel-expired", "今日凭证已过期，请明天重新领取")
		})
	}
	a.mu.Unlock()

	// 11. 启动后台协程读取 frpc 输出并等待进程退出
	startupEvents := make(chan string, 128)
	go a.readPipe(stdoutPipe, "FRPC", startupEvents)
	go a.readPipe(stderrPipe, "FRPC", startupEvents)
	go a.waitProcess(cmd, configPath, startupEvents)

	// 12. 等待 frpc 登录并启动全部代理，避免连接失败时误报启动成功
	if startupErr := a.waitFrpcReady(startupEvents, len(saveData.TunnelList)); startupErr != "" {
		a.stopTunnelInternal("启动失败")
		return ActionResult{Success: false, Message: startupErr}
	}

	// 13. 写启动日志并推送运行状态事件
	a.appendLog("INFO", fmt.Sprintf("隧道已启动，共 %d 条", len(publicURLs)))
	a.emit("tunnel-state", a.GetTunnelState())

	// 14. 返回启动结果给前端
	return ActionResult{
		Success: true,
		Message: "隧道启动成功",
		Data: map[string]interface{}{
			"publicUrls":   publicURLs,
			"expireTime":   expireTime,
			"credentialId": credential.CredentialID,
		},
	}
}

// waitFrpcReady 等待 frpc 登录服务端并成功启动全部代理。
//
// 参数说明：
// - events：frpc 输出行与进程退出事件通道；
// - tunnelNums：本次期望启动的代理数量。
//
// 返回值：
// - 启动就绪返回空字符串；
// - 认证失败、连接失败、进程提前退出或超时返回可读错误提示。
func (a *App) waitFrpcReady(events <-chan string, tunnelNums int) string {
	timer := time.NewTimer(frpcStartupTimeout)
	defer timer.Stop()
	loginSuccess := false
	proxySuccessNums := 0
	for {
		select {
		case line := <-events:
			lower := strings.ToLower(line)
			// 进程提前退出说明启动失败
			if strings.Contains(lower, "__exited__") {
				return "frpc 已退出，隧道启动失败，请查看连接日志"
			}
			// 明确失败关键字优先返回，避免等待超时
			if strings.Contains(lower, "login to the server failed") || strings.Contains(lower, "connect to server error") || strings.Contains(lower, "start proxy error") || strings.Contains(lower, "start error") {
				if strings.Contains(lower, "invalid meta token") {
					return "连接 FRP 服务端失败：认证令牌无效，请确认服务端已启用新版认证插件"
				}
				return "隧道启动失败，请查看连接日志"
			}
			// 登录成功与代理启动成功标记
			if strings.Contains(lower, "login to the server success") || strings.Contains(lower, "login to server success") {
				loginSuccess = true
			}
			if strings.Contains(lower, "start proxy success") {
				proxySuccessNums++
			}
			if loginSuccess && proxySuccessNums >= tunnelNums {
				return ""
			}
		case <-timer.C:
			if loginSuccess && proxySuccessNums > 0 {
				return ""
			}
			return "连接 FRP 服务端超时，请查看连接日志确认网络与服务端状态"
		}
	}
}

// StopTunnel 停止当前运行的隧道（由前端“停止隧道”按钮调用）。
//
// 说明：当天停止后可重新启动，不扣新额度；底层调用 stopTunnelInternal 完成清理。
func (a *App) StopTunnel() ActionResult {
	a.stopTunnelInternal("手动停止")
	return ActionResult{Success: true, Message: "隧道已停止"}
}

// stopTunnelInternal 执行实际的隧道停止与资源清理。
//
// 参数说明：
// - reason：停止原因，用于写入日志，例如“手动停止”“凭证到期”。
//
// 清理内容：
// 1. 清空运行状态、公网地址、配置路径和到期定时器；
// 2. 杀掉 frpc 子进程；
// 3. 删除临时 frpc.toml 配置文件；
// 4. 写入停止日志并推送最新状态给前端。
func (a *App) stopTunnelInternal(reason string) {
	// 1. 在锁内取出需要清理的对象并重置状态
	a.mu.Lock()
	cmd := a.cmd
	configPath := a.configPath
	a.cmd = nil
	a.running = false
	a.configPath = ""
	a.publicURLs = nil
	if a.expireTimer != nil {
		a.expireTimer.Stop()
		a.expireTimer = nil
	}
	a.mu.Unlock()

	// 2. 终止 frpc 子进程
	if cmd != nil && cmd.Process != nil {
		_ = cmd.Process.Kill()
	}

	// 3. 删除临时配置文件，避免令牌残留在磁盘
	if configPath != "" {
		_ = os.Remove(configPath)
	}

	// 4. 写日志并通知前端刷新状态
	a.appendLog("INFO", "隧道已停止（"+reason+"）")
	a.emit("tunnel-state", a.GetTunnelState())
}

// waitProcess 等待 frpc 子进程退出，并处理意外退出时的状态清理。
//
// 参数说明：
// - cmd：本次启动的 frpc 命令对象；
// - configPath：本次启动使用的临时配置文件路径。
//
// 说明：通过比较 a.cmd == cmd 判断退出的进程是否为“当前进程”，
// 避免手动停止后旧协程误清理新启动的隧道状态。
func (a *App) waitProcess(cmd *exec.Cmd, configPath string, startupEvents chan<- string) {
	// 1. 阻塞等待进程退出
	waitErr := cmd.Wait()

	// 2. 判断是否仍是当前隧道，并在锁内更新状态
	a.mu.Lock()
	isCurrent := a.cmd == cmd
	if isCurrent {
		a.cmd = nil
		a.running = false
		a.configPath = ""
		a.publicURLs = nil
		if a.expireTimer != nil {
			a.expireTimer.Stop()
			a.expireTimer = nil
		}
	}
	a.mu.Unlock()
	if !isCurrent {
		return
	}

	// 3. 清理临时配置文件并记录退出日志
	_ = os.Remove(configPath)
	if waitErr != nil {
		a.appendLog("WARN", "frpc 已退出: "+waitErr.Error())
	} else {
		a.appendLog("INFO", "frpc 已退出")
	}

	// 4. 通知前端刷新运行状态，并通知启动等待协程进程已退出
	a.emit("tunnel-state", a.GetTunnelState())
	notifyStartupEvent(startupEvents, "__exited__")
}

// readPipe 持续读取 frpc 的某一路输出管道，把每一行内容写入日志面板。
//
// 参数说明：
// - reader：标准输出或标准错误管道；
// - prefix：日志级别标签，这里固定传入 "FRPC"。
//
// 说明：scanner 缓冲区最大支持 1MB 单行，避免 frpc 输出超长行时扫描失败。
func (a *App) readPipe(reader io.ReadCloser, prefix string, startupEvents chan<- string) {
	defer reader.Close()
	scanner := bufio.NewScanner(reader)
	scanner.Buffer(make([]byte, 4096), 1024*1024)
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if line == "" {
			continue
		}
		a.appendLog(prefix, line)
		notifyStartupEvent(startupEvents, line)
	}
}

// notifyStartupEvent 非阻塞地向启动等待通道发送事件。
//
// 说明：启动完成后等待协程已退出，通道暂时无人接收，使用非阻塞发送避免日志读取协程卡住。
func notifyStartupEvent(startupEvents chan<- string, event string) {
	if startupEvents == nil {
		return
	}
	select {
	case startupEvents <- event:
	default:
	}
}

// GetTunnelState 返回当前隧道状态快照（供前端初始化和事件刷新使用）。
//
// 返回值包含：是否运行、公网地址列表、凭证过期时间、剩余秒数、启动时间、
// 当前凭证 ID 以及日志快照。返回值中的切片均为副本，避免调用方修改内部数据。
func (a *App) GetTunnelState() TunnelState {
	a.mu.Lock()
	defer a.mu.Unlock()

	// 1. 复制日志和地址列表，避免锁外访问被并发修改
	logsCopy := append([]LogLine(nil), a.logs...)
	urlsCopy := append([]string(nil), a.publicURLs...)

	// 2. 读取凭证过期时间和凭证 ID
	expireTime := int64(0)
	credentialID := ""
	if a.credential != nil {
		expireTime = a.credential.ExpireTime
		credentialID = a.credential.CredentialID
	}

	// 3. 计算剩余秒数（最小为 0）
	remainingSeconds := int64(0)
	if expireTime > 0 {
		remainingSeconds = expireTime/1000 - time.Now().Unix()
		if remainingSeconds < 0 {
			remainingSeconds = 0
		}
	}

	// 4. 返回状态快照
	return TunnelState{
		Running:          a.running,
		PublicURLs:       urlsCopy,
		ExpireTime:       expireTime,
		RemainingSeconds: remainingSeconds,
		StartedAt:        a.startedAt,
		CredentialID:     credentialID,
		Logs:             logsCopy,
	}
}

// GetLogs 返回当前连接日志列表的副本。
func (a *App) GetLogs() []LogLine {
	a.mu.Lock()
	defer a.mu.Unlock()
	return append([]LogLine(nil), a.logs...)
}

// ClearLogs 清空连接日志缓冲区，并通知前端清空日志面板。
func (a *App) ClearLogs() ActionResult {
	a.mu.Lock()
	a.logs = make([]LogLine, 0, 128)
	a.mu.Unlock()
	a.emit("logs-cleared")
	return ActionResult{Success: true, Message: "日志已清空"}
}

// toggleTunnelFromTray 处理托盘菜单“启动 / 停止隧道”点击事件。
//
// 说明：
// - 当前运行中则调用 StopTunnel 停止；
// - 当前未运行且存在上次启动配置时，复用 lastTunnels 重新启动；
// - 首次尚未配置过隧道时写日志提示先在主窗口配置。
func (a *App) toggleTunnelFromTray() {
	// 1. 读取当前状态和上次隧道配置
	a.mu.Lock()
	running := a.running
	lastTunnels := append([]TunnelInput(nil), a.lastTunnels...)
	a.mu.Unlock()

	// 2. 运行中则停止
	if running {
		a.StopTunnel()
		return
	}

	// 3. 未运行且没有历史配置时提示用户
	if len(lastTunnels) == 0 {
		a.appendLog("WARN", "请先在客户端中配置并启动一次隧道")
		return
	}

	// 4. 复用上次配置启动
	result := a.StartTunnel(lastTunnels)
	if !result.Success {
		a.appendLog("WARN", result.Message)
	}
}

// validateTunnelInputs 校验前端提交的隧道配置是否合法。
//
// 校验规则：
// 1. 隧道数量必须在 1~2 条之间；
// 2. 每条隧道本地端口必须在 1~65535 之间；
// 3. 子域名去除空白并转小写后不能为空；
// 4. 同一批配置中的子域名不能重复。
//
// 返回值：合法返回 nil；不合法返回具体错误原因。
func validateTunnelInputs(tunnels []TunnelInput) error {
	if len(tunnels) < 1 {
		return errors.New("请至少配置 1 条隧道")
	}
	if len(tunnels) > maxTunnelNums {
		return fmt.Errorf("最多配置 %d 条隧道", maxTunnelNums)
	}
	seen := make(map[string]bool)
	for _, tunnel := range tunnels {
		if tunnel.LocalPort < 1 || tunnel.LocalPort > 65535 {
			return errors.New("本地端口需在 1–65535 之间")
		}
		subdomain := strings.ToLower(strings.TrimSpace(tunnel.Subdomain))
		if subdomain == "" {
			return errors.New("请填写子域名")
		}
		if seen[subdomain] {
			return errors.New("子域名不能重复: " + subdomain)
		}
		seen[subdomain] = true
	}
	return nil
}

// writeFrpcConfig 生成 frpc 0.68.1 所需的 TOML 临时配置文件。
//
// 参数说明：
// - credential：今日凭证（提供凭证 ID 和明文令牌）；
// - bindings：后端返回的代理名与子域名绑定列表；
// - tunnels：前端提交的本地端口配置（与 bindings 按顺序一一对应）。
//
// 返回值：成功返回临时配置文件路径；失败返回错误原因。
//
// 安全说明：
// - 使用 os.CreateTemp 在系统临时目录创建随机文件名；
// - 文件权限设置为 0600，避免同机其它用户读取令牌；
// - 隧道停止、进程退出时会删除该文件。
func writeFrpcConfig(credential CredentialData, bindings []TunnelBinding, tunnels []TunnelInput) (string, error) {
	// 1. 校验绑定数量与隧道数量一致
	if len(bindings) != len(tunnels) {
		return "", errors.New("隧道绑定数量不匹配")
	}

	// 2. 拼接 TOML 配置文本
	// 公共部分：服务端地址、端口、凭证 ID、令牌；
	// 每条隧道：proxy 名称、类型 http、本地 IP/端口、子域名。
	// strconv.Quote 会把字符串安全转义成 TOML/Go 兼容的双引号字符串。
	var builder strings.Builder
	builder.WriteString("serverAddr = " + strconv.Quote(frpServerAddr()) + "\n")
	builder.WriteString("serverPort = " + strconv.Itoa(frpServerPort()) + "\n")
	builder.WriteString("user = " + strconv.Quote(credential.CredentialID) + "\n")
	builder.WriteString("metadatas.token = " + strconv.Quote(credential.Token) + "\n")
	for index, binding := range bindings {
		builder.WriteString("\n[[proxies]]\n")
		builder.WriteString("name = " + strconv.Quote(binding.ProxyName) + "\n")
		builder.WriteString("type = \"http\"\n")
		builder.WriteString("localIP = \"127.0.0.1\"\n")
		builder.WriteString("localPort = " + strconv.Itoa(tunnels[index].LocalPort) + "\n")
		builder.WriteString("subdomain = " + strconv.Quote(binding.Subdomain) + "\n")
	}

	// 3. 创建临时配置文件并写入内容
	file, err := os.CreateTemp("", "upmore-frpc-*.toml")
	if err != nil {
		return "", errors.New("创建临时配置失败: " + err.Error())
	}
	path := file.Name()
	_ = file.Chmod(0600)
	if _, err := file.WriteString(builder.String()); err != nil {
		_ = file.Close()
		_ = os.Remove(path)
		return "", errors.New("写入临时配置失败: " + err.Error())
	}
	if err := file.Close(); err != nil {
		_ = os.Remove(path)
		return "", errors.New("关闭临时配置失败: " + err.Error())
	}
	return path, nil
}

// findFrpcBinary 查找本地可用的 frpc 可执行文件路径。
//
// 查找顺序：
// 1. 环境变量 UPMORE_FRPC_BIN 指定的路径（联调或自定义安装位置时使用）；
// 2. 客户端程序所在目录下的 frpc/frpc.exe（Windows）或 frpc/frpc（macOS/Linux）；
// 3. 客户端程序同目录下的 frpc 可执行文件；
// 4. 非 Windows 系统还会检查 /usr/local/bin/frpc 和 /usr/bin/frpc。
//
// 返回值：找到时返回完整路径；找不到时返回带操作提示的错误。
func findFrpcBinary() (string, error) {
	// 1. 优先使用环境变量指定的 frpc 路径
	if custom := strings.TrimSpace(os.Getenv("UPMORE_FRPC_BIN")); custom != "" {
		if info, err := os.Stat(custom); err == nil && !info.IsDir() {
			return custom, nil
		}
		return "", errors.New("UPMORE_FRPC_BIN 指向的 frpc 不存在")
	}

	// 2. 获取当前客户端可执行文件所在目录
	execPath, err := os.Executable()
	if err != nil {
		return "", errors.New("无法获取客户端程序目录")
	}
	baseDir := filepath.Dir(execPath)

	// 3. 按平台生成候选路径列表
	candidates := []string{
		filepath.Join(baseDir, "frpc", "frpc.exe"),
		filepath.Join(baseDir, "frpc", "frpc"),
		filepath.Join(baseDir, "frpc.exe"),
		filepath.Join(baseDir, "frpc"),
	}
	if runtime.GOOS != "windows" {
		candidates = []string{
			filepath.Join(baseDir, "frpc", "frpc"),
			filepath.Join(baseDir, "frpc"),
			"/usr/local/bin/frpc",
			"/usr/bin/frpc",
		}
	}

	// 4. 依次检查候选路径是否存在且为文件
	for _, candidate := range candidates {
		if info, err := os.Stat(candidate); err == nil && !info.IsDir() {
			return candidate, nil
		}
	}
	return "", errors.New("未找到 frpc 程序，请将 frpc 放到客户端目录的 frpc 子目录中")
}
