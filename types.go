// 文件说明：types.go 定义客户端 Go 与前端 JavaScript、以及客户端与 Upmore 服务端接口之间
// 使用的全部数据结构。
//
// 命名约定说明：
//  1. Go 结构体字段首字母必须大写，前端 JS 才能读取；
//  2. 每个字段后面的 json:"xxx" 标签决定序列化到 JS/JSON 时的字段名，
//     前端代码统一按 json 标签中的驼峰名称读取，例如 result.data.expireTime；
//  3. 本文件只放纯数据结构，不放任何业务逻辑。
package main

// AppInfo 客户端基础信息，前端启动时通过 GetAppInfo 获取。
type AppInfo struct {
	Version       string `json:"version"`       // 客户端版本号，例如 1.0.3，与 update_log_list/update_log.json 保持一致
	ServerAddr    string `json:"serverAddr"`    // frps 服务端地址（默认 47.109.183.75，可用环境变量覆盖）
	ServerPort    int    `json:"serverPort"`    // frps 服务端端口（默认 60005，可用环境变量覆盖）
	FrpcAvailable bool   `json:"frpcAvailable"` // 本地是否找到可用的 frpc 可执行文件
	FrpcPath      string `json:"frpcPath"`      // 找到的 frpc 完整路径；未找到时为空字符串
	LoggedIn      bool   `json:"loggedIn"`      // 是否已恢复/保持登录状态
	Account       string `json:"account"`       // 当前登录账号（登录名）
	Username      string `json:"username"`      // 当前登录用户显示名称
	ApiBase       string `json:"apiBase"`       // 当前使用的 Upmore 服务端 API 基础地址
}

// ActionResult 通用操作结果，所有前端可调用的业务接口默认返回该结构。
type ActionResult struct {
	Success bool                   `json:"success"`        // 操作是否成功：true 成功，false 失败
	Message string                 `json:"message"`        // 给用户看的结果提示或错误原因
	Data    map[string]interface{} `json:"data,omitempty"` // 可选业务数据，前端通过 result.data.xxx 读取
}

// TunnelInput 前端提交的单条隧道配置。
// 例如：{ localPort: 3000, subdomain: "demo" } 表示把本地 3000 端口映射到 demo.frp.upmore.cn。
type TunnelInput struct {
	LocalPort int    `json:"localPort"` // 本地待转发服务端口（1–65535）
	Subdomain string `json:"subdomain"` // 自定义公网子域名前缀（不含 .frp.upmore.cn）
}

// LogLine 连接日志面板中的单行日志。
type LogLine struct {
	Time  int64  `json:"time"`  // 日志产生时间（毫秒级 Unix 时间戳）
	Clock string `json:"clock"` // 日志时间文本（HH:mm:ss，供日志面板左侧展示）
	Text  string `json:"text"`  // 日志正文，例如 [INFO] 隧道已启动，共 1 条
}

// TunnelState 客户端当前隧道运行状态，前端用于渲染运行中页面和倒计时。
type TunnelState struct {
	Running              bool      `json:"running"`              // frpc 当前是否在运行/重连流程中
	Reconnecting         bool      `json:"reconnecting"`         // 是否正在自动重连
	ReconnectAttempt     int       `json:"reconnectAttempt"`     // 当前自动重连尝试序号(从1开始)
	ReconnectMaxAttempts int       `json:"reconnectMaxAttempts"` // 最大自动重连尝试次数
	PublicURLs           []string  `json:"publicUrls"`           // 全部公网访问地址（https://子域名.frp.upmore.cn）
	ExpireTime           int64     `json:"expireTime"`           // 当前凭证过期时间（毫秒级 Unix 时间戳）
	RemainingSeconds     int64     `json:"remainingSeconds"`     // 距离凭证过期的剩余秒数，最小为 0
	StartedAt            int64     `json:"startedAt"`            // 本次隧道启动时间（毫秒级 Unix 时间戳）
	CredentialID         string    `json:"credentialId"`         // 当前凭证 ID，同时作为 frpc 配置中的 user
	Logs                 []LogLine `json:"logs"`                 // 当前日志缓冲区快照
}

// SessionData 记住登录状态时持久化保存的会话数据。
// 保存位置优先使用操作系统凭据存储，失败时回落到本地 session.json（权限 0600）。
type SessionData struct {
	AccessToken string `json:"accessToken"` // Upmore 统一登录 access_token，用于调用凭证相关接口
	Account     string `json:"account"`     // 登录账号
	Username    string `json:"username"`    // 显示名称
	LoginType   int64  `json:"loginType"`   // 登录身份类型（由服务端定义）
}

// CredentialData 服务端签发的凭证数据。
// 注意：Token 只在客户端内存中使用，不写入日志和磁盘。
type CredentialData struct {
	CredentialID   string `json:"credentialId"`   // 凭证 ID，作为 frpc 配置的 user 字段
	Token          string `json:"token"`          // 明文令牌，用作 frpc 配置的 metadatas.token
	CredentialDate string `json:"credentialDate"` // 最近领取或续期日期（yyyy-MM-dd，按服务端本地时区）
	ExpireTime     int64  `json:"expireTime"`     // 凭证过期时间（领取或续期后 6 小时的毫秒时间戳）
	MaxTunnelNums  int    `json:"maxTunnelNums"`  // 最多同时隧道数（默认 2）
	Username       string `json:"username"`       // 领取凭证的账号名
}

// TunnelBinding 保存隧道配置后，服务端返回的子域名绑定信息。
type TunnelBinding struct {
	ID           string `json:"id"`           // 绑定记录 ID
	CredentialID string `json:"credentialId"` // 所属凭证 ID
	ProxyName    string `json:"proxyName"`    // 代理名，由服务端依次分配为 tunnel-1、tunnel-2
	Subdomain    string `json:"subdomain"`    // 规范化后的子域名前缀
	OnlineState  int    `json:"onlineState"`  // 在线状态：0 离线/已绑定，1 在线
}

// LoginData 调用 /UnifiedUser/doLogin 登录接口成功后返回的数据。
type LoginData struct {
	ID              string `json:"id"`              // 登录对象 ID
	AccessToken     string `json:"accessToken"`     // 登录授权令牌（后续接口需带 access_token）
	Account         string `json:"account"`         // 登录账号
	LoginType       int64  `json:"loginType"`       // 登录身份类型（由服务端定义）
	LoginTypeName   string `json:"loginTypeName"`   // 登录身份类型中文名称
	LoginObjectName string `json:"loginObjectName"` // 登录对象显示名称
}

// SaveTunnelData 调用 /Tool/FrpTunnel/saveTunnels 保存隧道配置成功后返回的数据。
type SaveTunnelData struct {
	CredentialID   string          `json:"credentialId"`   // 所属凭证 ID
	CredentialDate string          `json:"credentialDate"` // 最近领取或续期日期
	ExpireTime     int64           `json:"expireTime"`     // 凭证过期时间（毫秒时间戳）
	TunnelList     []TunnelBinding `json:"tunnelList"`     // 保存后的隧道绑定列表（按提交顺序返回）
}

// CurrentCredentialData 调用 /Tool/FrpTunnel/getCurrent 获取当前凭证状态接口返回的数据。
type CurrentCredentialData struct {
	CredentialID   string          `json:"credentialId"`   // 凭证 ID；未领取时为空
	CredentialDate string          `json:"credentialDate"` // 最近领取或续期日期
	ExpireTime     int64           `json:"expireTime"`     // 凭证过期时间（毫秒时间戳）
	MaxTunnelNums  int             `json:"maxTunnelNums"`  // 最多同时隧道数
	Active         bool            `json:"active"`         // 凭证当前是否有效（状态正常且未过期）
	TunnelList     []TunnelBinding `json:"tunnelList"`     // 当前绑定的子域名列表
}

// SubdomainCheckData 调用 /Tool/FrpTunnel/checkSubdomain 检查子域名返回的数据。
type SubdomainCheckData struct {
	Available           bool   `json:"available"`           // 子域名当前是否可用
	NormalizedSubdomain string `json:"normalizedSubdomain"` // 去空白并转小写后的规范化子域名
	Reason              string `json:"reason"`              // 不可用原因；可用时为空字符串
}

// UpdateExplain 版本更新说明中的单条条目。
type UpdateExplain struct {
	Type        string `json:"type"`        // 条目类型：add/update/fix/remove
	TypeExplain string `json:"typeExplain"` // 条目类型中文词：新增/更新/修复/移除
	Explain     string `json:"explain"`     // 简短说明
	Specify     string `json:"specify"`     // 详细说明
}

// ClientVersionData 调用 /Tool/FrpTunnel/clientVersion 返回的最新客户端版本信息。
// 数据来源与 FRP 工具的版本日志保持一致。
type ClientVersionData struct {
	Version          string          `json:"version"`          // 最新版本号，例如 1.0.3
	UpdateTimeString string          `json:"updateTimeString"` // 最新版本发布时间文本
	CreateTime       int64           `json:"createTime"`       // 最新版本发布时间（毫秒级时间戳）
	ExplainList      []UpdateExplain `json:"explainList"`      // 更新内容说明列表
	DetailURL        string          `json:"detailUrl"`        // FRP 工具详情页地址（前往下载跳转目标）
	DownloadURL      string          `json:"downloadUrl"`      // 当前版本 Windows 客户端下载地址（服务端按最新版本拼装）
}

// VersionLogFile 客户端版本日志文件 update_log_list/update_log.json 的解析结构。
type VersionLogFile struct {
	VersionExplainList []VersionLogFileEntry `json:"version_explain_list"` // 版本列表，首项为最新版本
}

// VersionLogFileEntry update_log.json 中的单个版本条目。
type VersionLogFileEntry struct {
	Version          string                  `json:"version"`            // 版本号
	UpdateTimeString string                  `json:"update_time_string"` // 发布时间文本
	ExplainList      []VersionLogFileExplain `json:"explain_list"`       // 更新说明列表
}

// VersionLogFileExplain update_log.json 中的单条更新说明。
type VersionLogFileExplain struct {
	Type    string `json:"type"`    // 条目类型：add/update/fix/remove
	Explain string `json:"explain"` // 简短说明
	Specify string `json:"specify"` // 详细说明
}
