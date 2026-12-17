// 文件说明：store.go 负责“记住登录状态”的本地持久化读写。
//
// 存储策略：
// 1. 优先写入操作系统凭据存储（Windows Credential Manager / macOS Keychain /
//    Linux Secret Service），避免把 access_token 明文落到普通文件；
// 2. 如果系统凭据存储不可用（例如 Linux 无桌面密钥环服务），则回落到用户配置目录
//    下的 session.json，并将文件权限设置为 0600（仅当前用户可读写）；
// 3. 退出登录时同时清理系统凭据存储和本地回落文件。
package main

import (
	"encoding/json"
	"os"
	"path/filepath"

	"github.com/zalando/go-keyring"
)

const (
	// keyringService 系统凭据存储中的服务名，用于区分不同应用。
	keyringService = "upmore_frp_tunnel_desktop"
	// keyringUser 系统凭据存储中的账号条目名，本客户端只保存一份登录会话。
	keyringUser = "session"
)

// sessionFilePath 返回回落会话文件的完整路径，并确保所在目录存在。
//
// 目录位置：<用户配置目录>/upmore_frp_tunnel_desktop/session.json
// - Windows 通常在 %AppData%\upmore_frp_tunnel_desktop\session.json；
// - macOS 通常在 ~/Library/Application Support/upmore_frp_tunnel_desktop/session.json；
// - Linux 通常在 ~/.config/upmore_frp_tunnel_desktop/session.json。
func sessionFilePath() (string, error) {
	configDir, err := os.UserConfigDir()
	if err != nil {
		return "", err
	}
	dir := filepath.Join(configDir, "upmore_frp_tunnel_desktop")
	if err := os.MkdirAll(dir, 0700); err != nil {
		return "", err
	}
	return filepath.Join(dir, "session.json"), nil
}

// saveSession 保存登录会话数据。
//
// 保存顺序：
// 1. 先把 SessionData 序列化成 JSON；
// 2. 优先调用 keyring.Set 写入系统凭据存储；
// 3. 若系统凭据存储写入失败，再写入本地 session.json，权限 0600。
func saveSession(data SessionData) error {
	// 1. 序列化会话数据
	raw, err := json.Marshal(data)
	if err != nil {
		return err
	}

	// 2. 优先使用系统凭据存储：Windows 凭据管理器 / macOS Keychain / Linux Secret Service
	if err := keyring.Set(keyringService, keyringUser, string(raw)); err == nil {
		return nil
	}

	// 3. 回落本地配置文件（权限 0600，仅当前用户可读写）
	path, err := sessionFilePath()
	if err != nil {
		return err
	}
	return os.WriteFile(path, raw, 0600)
}

// loadSession 读取已保存的登录会话。
//
// 读取顺序与保存顺序一致：
// 1. 先读取系统凭据存储；
// 2. 系统凭据不存在或解析失败时，再读取本地 session.json；
// 3. 必须能解析出结构且 AccessToken 非空才视为有效会话。
//
// 返回值：第一个为会话数据，第二个表示是否读取到有效会话。
func loadSession() (SessionData, bool) {
	var data SessionData

	// 1. 尝试从系统凭据存储读取
	if raw, err := keyring.Get(keyringService, keyringUser); err == nil && raw != "" {
		if json.Unmarshal([]byte(raw), &data) == nil && data.AccessToken != "" {
			return data, true
		}
	}

	// 2. 尝试从本地回落文件读取
	path, err := sessionFilePath()
	if err != nil {
		return data, false
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		return data, false
	}

	// 3. 校验 JSON 结构与令牌字段
	if json.Unmarshal(raw, &data) != nil || data.AccessToken == "" {
		return data, false
	}
	return data, true
}

// clearSession 清除登录会话，用于用户主动退出登录。
//
// 说明：删除操作允许失败（例如系统凭据存储本来就不存在该条目），因此显式忽略错误。
func clearSession() {
	_ = keyring.Delete(keyringService, keyringUser)
	if path, err := sessionFilePath(); err == nil {
		_ = os.Remove(path)
	}
}
