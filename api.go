// 文件说明：api.go 封装客户端与 Upmore 服务端之间的全部 HTTP 接口调用。
//
// 接口调用约定：
// 1. Upmore 服务端接口使用 application/x-www-form-urlencoded 表单格式提交；
// 2. 登录后的接口都通过表单字段 access_token 传入统一登录令牌；
// 3. 服务端统一返回 JSON 外层结构：functionSuccess、resultSuccess、msg、resultData；
// 4. 本文件负责把外层结构解析成 Go 结构体，并把服务端错误信息原样返回给界面提示。
package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"strings"
	"time"
)

const (
	// defaultAPIBase 生产环境 Upmore 服务端 API 基础地址。
	// 本地联调时可通过环境变量 UPMORE_TUNNEL_API_BASE 覆盖为 http://127.0.0.1:4000。
	defaultAPIBase = "https://upmore.cn/api"
)

// httpClient 全局 HTTP 客户端，统一 20 秒超时，避免服务端无响应时界面一直卡在加载中。
var httpClient = &http.Client{Timeout: 20 * time.Second}

// apiEnvelope 对应 Upmore 服务端统一响应外层结构。
// ResultData 使用 json.RawMessage 延迟解析，因为不同接口的 data 结构不同。
type apiEnvelope struct {
	FunctionSuccess bool            `json:"functionSuccess"` // 函数是否执行成功
	ResultSuccess   bool            `json:"resultSuccess"`   // 业务结果是否成功
	Msg             string          `json:"msg"`             // 服务端返回的提示语或错误原因
	ResultData      json.RawMessage `json:"resultData"`      // 业务数据（原始 JSON，稍后按接口类型解析）
}

// apiBaseURL 返回当前使用的服务端 API 基础地址。
// 优先级：环境变量 UPMORE_TUNNEL_API_BASE > 默认生产地址 https://upmore.cn/api。
func apiBaseURL() string {
	if custom := strings.TrimSpace(os.Getenv("UPMORE_TUNNEL_API_BASE")); custom != "" {
		return strings.TrimRight(custom, "/")
	}
	return defaultAPIBase
}

// formPost 向 Upmore 服务端发送表单 POST 请求并解析统一响应。
//
// 参数说明：
// - path：接口路径，以 / 开头，例如 /UnifiedUser/doLogin；
// - values：接口业务参数，函数内会在需要时追加 access_token；
// - accessToken：登录令牌，传空字符串表示该接口不需要登录令牌。
//
// 返回值：
// - 成功时返回解析后的 apiEnvelope，error 为 nil；
// - 网络异常、HTTP 非 2xx、JSON 格式错误、业务失败时返回 nil 和 error。
func formPost(path string, values url.Values, accessToken string) (*apiEnvelope, error) {
	// 1. 登录后的接口自动附带 access_token 表单字段
	if accessToken != "" {
		values.Set("access_token", accessToken)
	}

	// 2. 编码表单并构造 HTTP 请求
	body := values.Encode()
	req, err := http.NewRequest(http.MethodPost, apiBaseURL()+path, strings.NewReader(body))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded;charset=UTF-8")

	// 3. 发送请求并确保响应体关闭，防止连接泄漏
	resp, err := httpClient.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()

	// 4. 读取响应体（最多读取 2MB，防止异常大响应占满内存）
	raw, err := io.ReadAll(io.LimitReader(resp.Body, 2*1024*1024))
	if err != nil {
		return nil, err
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, fmt.Errorf("请求失败 HTTP %d", resp.StatusCode)
	}

	// 5. 解析统一外层 JSON
	var envelope apiEnvelope
	if err := json.Unmarshal(raw, &envelope); err != nil {
		return nil, errors.New("接口返回格式错误")
	}

	// 6. 业务失败时优先使用服务端返回的 msg 作为界面提示
	if !envelope.FunctionSuccess || !envelope.ResultSuccess {
		msg := strings.TrimSpace(envelope.Msg)
		if msg == "" {
			msg = "请求失败"
		}
		return &envelope, errors.New(msg)
	}
	return &envelope, nil
}

// decodeResultData 把统一响应中的 resultData 字段解析为目标结构体。
//
// 参数说明：
// - envelope：formPost 返回的外层响应；
// - target：目标结构体指针，例如 *LoginData。
func decodeResultData(envelope *apiEnvelope, target interface{}) error {
	if envelope == nil || len(envelope.ResultData) == 0 || string(envelope.ResultData) == "null" {
		return errors.New("接口返回数据为空")
	}
	if err := json.Unmarshal(envelope.ResultData, target); err != nil {
		return errors.New("接口返回数据解析失败")
	}
	return nil
}

// apiLogin 调用 Upmore 统一登录接口 /UnifiedUser/doLogin 完成账号密码登录。
//
// 参数说明：
// - account：Upmore 账号（账号名或邮箱）；
// - password：账号密码。
//
// 返回：
// - 登录成功时返回 LoginData，其中 AccessToken 用于后续接口鉴权。
func apiLogin(account string, password string) (LoginData, error) {
	// 1. 组装登录参数
	// way=0 表示账号密码登录；login_role=-1 表示不限制登录角色，由服务端自动识别登录身份。
	values := url.Values{}
	values.Set("way", "0")
	values.Set("account", account)
	values.Set("password", password)
	values.Set("login_role", "-1")

	// 2. 调用登录接口（登录接口无需 access_token）
	envelope, err := formPost("/UnifiedUser/doLogin", values, "")
	if err != nil {
		return LoginData{}, err
	}

	// 3. 解析返回数据并校验关键字段
	var data LoginData
	if err := decodeResultData(envelope, &data); err != nil {
		return LoginData{}, err
	}
	if strings.TrimSpace(data.AccessToken) == "" {
		return LoginData{}, errors.New("登录成功但未获取到授权令牌")
	}
	return data, nil
}

// apiSendLoginCode 调用 /UnifiedUser/sendVerificationCode 发送登录邮箱验证码。
//
// 说明：
// - to=1 表示验证码用途为登录；account_type=1 表示邮箱验证码；
// - 服务端仅支持已注册邮箱，未注册邮箱会直接返回业务错误提示。
//
// 参数说明：
// - email：接收验证码的注册邮箱。
//
// 返回：
// - 成功时返回服务端提示语，失败时返回服务端错误信息。
func apiSendLoginCode(email string) (string, error) {
	// 1. 组装发送验证码参数
	values := url.Values{}
	values.Set("to", "1")
	values.Set("account_type", "1")
	values.Set("account", email)
	values.Set("source", "frp_client") // 标记请求来源为 FRP 桌面客户端 邮件中展示对应来源

	// 2. 调用发送验证码接口（无需 access_token）
	envelope, err := formPost("/UnifiedUser/sendVerificationCode", values, "")
	if err != nil {
		return "", err
	}

	// 3. 返回服务端提示语（为空时由调用方使用默认提示）
	return strings.TrimSpace(envelope.Msg), nil
}

// apiLoginByCode 调用 Upmore 统一登录接口 /UnifiedUser/doLogin 完成邮箱验证码登录。
//
// 参数说明：
// - email：注册邮箱；
// - code：邮箱收到的 6 位验证码。
//
// 返回：
// - 登录成功时返回 LoginData，其中 AccessToken 用于后续接口鉴权。
func apiLoginByCode(email string, code string) (LoginData, error) {
	// 1. 组装验证码登录参数
	// way=1 表示验证码登录，code 放在 password 字段提交。
	values := url.Values{}
	values.Set("way", "1")
	values.Set("account", email)
	values.Set("password", code)

	// 2. 调用登录接口（登录接口无需 access_token）
	envelope, err := formPost("/UnifiedUser/doLogin", values, "")
	if err != nil {
		return LoginData{}, err
	}

	// 3. 解析返回数据并校验关键字段
	var data LoginData
	if err := decodeResultData(envelope, &data); err != nil {
		return LoginData{}, err
	}
	if strings.TrimSpace(data.AccessToken) == "" {
		return LoginData{}, errors.New("登录成功但未获取到授权令牌")
	}
	return data, nil
}

// apiIssueCredential 调用 /Tool/FrpTunnel/issue 领取或续期凭证。
//
// 说明：凭证有效期自领取或续期时刻起 6 小时；再次调用会轮换令牌，旧令牌立即失效。
func apiIssueCredential(accessToken string) (CredentialData, error) {
	// 1. 调用领证接口
	envelope, err := formPost("/Tool/FrpTunnel/issue", url.Values{}, accessToken)
	if err != nil {
		return CredentialData{}, err
	}

	// 2. 解析凭证数据并校验凭证 ID 与令牌都不为空
	var data CredentialData
	if err := decodeResultData(envelope, &data); err != nil {
		return CredentialData{}, err
	}
	if strings.TrimSpace(data.CredentialID) == "" || strings.TrimSpace(data.Token) == "" {
		return CredentialData{}, errors.New("领取凭证返回数据不完整")
	}
	return data, nil
}

// apiGetCurrentCredential 调用 /Tool/FrpTunnel/getCurrent 获取当前账号凭证状态。
//
// 说明：该接口不会轮换令牌，只用于恢复界面展示和判断凭证是否仍有效。
func apiGetCurrentCredential(accessToken string) (CurrentCredentialData, error) {
	envelope, err := formPost("/Tool/FrpTunnel/getCurrent", url.Values{}, accessToken)
	if err != nil {
		return CurrentCredentialData{}, err
	}
	var data CurrentCredentialData
	if err := decodeResultData(envelope, &data); err != nil {
		return CurrentCredentialData{}, err
	}
	return data, nil
}

// apiCheckSubdomain 调用 /Tool/FrpTunnel/checkSubdomain 检查子域名是否可用。
//
// 返回数据包含可用标记、规范化后的子域名以及不可用原因，供输入框即时提示。
func apiCheckSubdomain(accessToken string, subdomain string) (SubdomainCheckData, error) {
	// 1. 组装子域名参数
	values := url.Values{}
	values.Set("subdomain", subdomain)

	// 2. 调用检查接口并解析结果
	envelope, err := formPost("/Tool/FrpTunnel/checkSubdomain", values, accessToken)
	if err != nil {
		return SubdomainCheckData{}, err
	}
	var data SubdomainCheckData
	if err := decodeResultData(envelope, &data); err != nil {
		return SubdomainCheckData{}, err
	}
	return data, nil
}

// apiSaveTunnels 调用 /Tool/FrpTunnel/saveTunnels 保存当日子域名绑定。
//
// 参数说明：
// - accessToken：登录令牌；
// - subdomains：按隧道顺序排列的子域名列表（最多 2 条）。
//
// 返回：
// - 服务端绑定结果，包含由服务端分配的 proxyName（tunnel-1/tunnel-2）和规范化子域名。
// apiClientVersion 调用免登录公开接口 /Tool/FrpTunnel/clientVersion 获取客户端最新版本信息。
//
// 说明：该接口不需要登录，客户端启动时即可检查更新；数据来自 FRP 工具的版本日志。
func apiClientVersion() (ClientVersionData, error) {
	envelope, err := formPost("/Tool/FrpTunnel/clientVersion", url.Values{}, "")
	if err != nil {
		return ClientVersionData{}, err
	}
	var data ClientVersionData
	if err := decodeResultData(envelope, &data); err != nil {
		return ClientVersionData{}, err
	}
	return data, nil
}

func apiSaveTunnels(accessToken string, subdomains []string) (SaveTunnelData, error) {
	// 1. 把子域名列表转换为服务端要求的 JSON 字符串：[{"subdomain":"demo"}, ...]
	list := make([]map[string]string, 0, len(subdomains))
	for _, subdomain := range subdomains {
		list = append(list, map[string]string{"subdomain": subdomain})
	}
	rawList, err := json.Marshal(list)
	if err != nil {
		return SaveTunnelData{}, errors.New("隧道配置序列化失败")
	}

	// 2. 以表单字段 tunnel_list 提交 JSON 字符串
	values := url.Values{}
	values.Set("tunnel_list", string(rawList))
	envelope, err := formPost("/Tool/FrpTunnel/saveTunnels", values, accessToken)
	if err != nil {
		return SaveTunnelData{}, err
	}

	// 3. 解析绑定结果，必须至少返回一条绑定
	var data SaveTunnelData
	if err := decodeResultData(envelope, &data); err != nil {
		return SaveTunnelData{}, err
	}
	if len(data.TunnelList) == 0 {
		return SaveTunnelData{}, errors.New("保存隧道配置未返回绑定结果")
	}
	return data, nil
}
