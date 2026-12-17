# Upmore FRP Tunnel 桌面客户端

Upmore FRP 内网穿透独立桌面客户端，基于 **Go 1.22 + Wails v2 + 官方 frpc 0.68.1** 实现。

用户下载安装后登录账号，即可免费领取当天有效的隧道凭证，把本地 1~2 个端口通过公网 `*.frp.upmore.cn` 暴露到互联网。凭证每天 `23:59:59.999` 自动失效，次日重新领取。

> 本客户端只负责 FRP 内网穿透，是独立项目；未来 Upmore 主体客户端会另建项目，互不影响。
>
> 桌面客户端源码开源：<https://gitee.com/upmore_lu_admin/upmore-frp-tunnel-desktop>（Upmore 后端与网页端为私有实现）。

---

## 一、目录结构

```text
upmore_frp_tunnel_desktop/
├─ main.go                  # 程序入口：创建 App、配置 Wails 窗口并绑定后端对象
├─ app.go                   # 后端核心对象：登录会话、凭证、端口检测、复制/打开链接、退出
├─ api.go                   # Upmore 后端 HTTP 接口封装（登录/领凭证/检查子域名/保存隧道）
├─ tunnel.go                # frpc 启动/停止/状态/日志读取/临时 TOML 配置生成
├─ tray.go                  # 系统托盘与托盘菜单事件
├─ tray_hook_windows.go     # Windows 托盘左键/双击消息拦截
├─ tray_hook_other.go       # 非 Windows 平台托盘钩子空实现
├─ store.go                 # 记住登录状态（系统凭据存储 + 本地文件回落）
├─ types.go                 # 前后端交换的数据结构定义
├─ sysproc_windows.go       # Windows 专用：隐藏 frpc 控制台黑窗口
├─ sysproc_other.go         # macOS/Linux 专用：空的跨平台占位实现
├─ assets/
│  └─ tray.ico              # 托盘图标（已通过 go:embed 嵌入程序）
├─ frontend/
│  └─ dist/index.html       # 客户端界面静态页面（HTML + CSS + JS，由 Wails 嵌入）
├─ scripts/
│  ├─ build-windows.ps1     # Windows 构建脚本
│  ├─ package-windows.ps1   # Windows 构建并打包 zip 到客户端项目 dist/releases/v<版本>/
│  └─ build-unix.sh         # macOS/Linux 构建脚本
├─ update_log_list/
│  └─ update_log.json       # 客户端独立版本更新日志（当前版本 1.0.0）
├─ go.mod                   # Go 模块依赖声明
├─ wails.json               # Wails 项目配置
└─ .gitignore               # 忽略构建产物等文件
```

### 各 Go 文件作用说明

| 文件 | 作用 |
| --- | --- |
| `main.go` | 程序入口。把 `frontend/dist` 静态页面与 `update_log_list/update_log.json` 编译进可执行文件，启动 Wails 窗口，绑定 `App` 对象给前端调用。 |
| `app.go` | 前端能调用的主要业务方法：`Login`、`Logout`、`IssueCredential`、`GetCurrentCredential`、`CheckSubdomain`、`CheckLocalPort`、`GetVersionLog`、`CopyText`、`OpenURL`、`Quit` 等。 |
| `api.go` | 所有请求 Upmore 后端的 HTTP 代码，统一处理表单提交、超时、错误信息和 JSON 解析。 |
| `tunnel.go` | 启动和停止 frpc、生成临时 `frpc.toml`、读取 frpc 输出日志、到期自动停止、子域名/端口校验、查找 frpc 路径。 |
| `tray.go` | 创建系统托盘图标和“显示主窗口 / 检查更新 / 启动停止隧道 / 退出”菜单，处理托盘交互与菜单事件。 |
| `tray_hook_windows.go` / `tray_hook_other.go` | Windows 下拦截托盘左键单击/双击消息（单击不弹菜单、双击显示主窗口、右键保留菜单），其它平台为空实现。 |
| `store.go` | 登录状态保存：优先用操作系统自带凭据存储，失败时写入本机 `session.json`（权限 0600）。 |
| `types.go` | 所有结构体与字段说明，前端 JS 按 `json` 标签读取对应字段。 |
| `sysproc_windows.go` / `sysproc_other.go` | 用 Go 的编译标签区分平台，让 frpc 在 Windows 下不弹出黑色命令行窗口。 |

---

## 二、当前功能

- 登录账号（支持系统管理员与客户账号），支持账号密码登录与邮箱验证码登录，未注册用户可跳转官网免费注册
- 主题切换：默认亮色，标题栏右侧按钮切换亮色/暗色主题，与网页端一致使用 `localStorage` 键 `upmore-theme` 持久化用户选择
- 登录状态保存：Windows 凭据管理器 / macOS Keychain / Linux Secret Service，失败时回落本地 `session.json`
- 自动领取今日凭证，当天 `23:59:59.999` 过期，底部状态栏左侧显示剩余时间倒计时与进度
- 最多配置 2 条 HTTP 隧道（2 个本地端口 + 2 个子域名），通过「本地服务」卡片标题右侧的「+」图标按钮添加第二条隧道（满 2 条后置灰），隧道 2 右上角垃圾桶图标移除
- 所有图标按钮与底部凭证倒计时统一使用自定义气泡 tooltip（不使用浏览器原生 title 提示）
- 子域名格式校验、当天占用冲突提示、随机生成子域名
- 本地端口监听检测（输入端口后自动检测 `127.0.0.1:端口` 是否可连接）
- 启动 / 停止 frpc，公网访问地址直接显示在对应隧道项内，支持复制地址、浏览器打开
- 系统托盘：关闭窗口后隐藏到托盘；左键单击不弹菜单，左键双击显示主窗口，右键弹出菜单（显示主窗口 / 检查更新 / 启动停止隧道 / 退出）
- 连接日志面板：实时显示 frpc 输出，清空与展开/收起改为图标按钮（参考网页端 JSON 格式化工具，悬浮/展开才显示高亮框）
- 凭证到期自动停止隧道并提示重新领取，底部状态栏在过期或未领取时显示「重新领取 / 领取凭证」入口
- 启动时自动检查新版本：发现新版本弹出与网页端一致的更新提示框，点击「前往下载」打开网页端 FRP 工具详情页
- 标题栏使用网页端同款毛玻璃顶栏，品牌简化为 Upmore FRP Tunnel；Logo 支持网页端同款悬浮流线环与字标下划线动画，点击 Logo 弹出下拉菜单：包含账号信息、检查更新、退出登录；无更新时提示“当前已是最新版本”，发现更新时弹出更新提示框；系统托盘右键菜单同样提供「检查更新」
- 底部状态栏右侧显示 `Cv: 版本号` 版本入口（网页端 `Wv:` / `Bv:` 同款样式），点击打开与网页端 VersionLog 统一的「版本日志」弹框，内容读取客户端 `update_log_list/update_log.json`
- 独立版本日志 `update_log_list/update_log.json`

---

## 三、使用前准备（第一次跑 Go 项目请看这里）

本项目用 Go 语言编写，并借助 Wails 打包成桌面程序。**不需要你手动编译里面的每一行代码**，只需要安装工具后执行构建脚本即可。

### 1. 安装 Go

- 下载地址：<https://go.dev/dl/>
- 建议安装 Go **1.22 或更高版本**
- 安装完成后打开终端（PowerShell / CMD / Terminal）执行：

```bash
go version
```

能看到类似 `go version go1.22.x ...` 即表示安装成功。

> 安装 Go 后需要重新打开终端，环境变量 `PATH` 才会生效。

### 2. 安装 Wails v2 CLI

Wails 是把 Go 后端和前端页面打包成桌面程序的工具。执行：

```bash
go install github.com/wailsapp/wails/v2/cmd/wails@latest
```

安装完成后执行：

```bash
wails version
wails doctor
```

`wails doctor` 会检查系统缺少哪些依赖，按提示补齐即可。

### 3. 各平台额外依赖

- **Windows**
  - Windows 10/11 一般已自带 WebView2 Runtime；如果 `wails doctor` 提示缺少，请安装 Microsoft Edge WebView2 Runtime
  - 建议安装 Git（可选）
- **macOS**
  - 安装 Xcode Command Line Tools：`xcode-select --install`
- **Linux**
  - 需要 GTK3、WebKit2GTK、gcc、pkg-config 等，具体包名参考 `wails doctor` 提示
  - 例如 Ubuntu/Debian 通常需要：
    ```bash
    sudo apt install build-essential pkg-config libgtk-3-dev libwebkit2gtk-4.0-dev
    ```
    （不同发行版包名可能略有差异，以 `wails doctor` 结果为准）

### 4. 准备 frpc 可执行文件

客户端本身不内置 frpc 二进制文件，需要把官方 `frpc 0.68.1` 放到客户端程序同目录的 `frpc` 子目录中。

- 官方下载页：<https://github.com/fatedier/frp/releases/tag/v0.68.1>
- Windows 64 位：下载 `frp_0.68.1_windows_amd64.zip`，取出其中的 `frpc.exe`
- 放到最终客户端程序旁边的目录，例如：

```text
UpmoreFRPTunnel.exe
frpc/
└─ frpc.exe
```

macOS / Linux 则放置无 `.exe` 后缀的 `frpc`，并确保有可执行权限（`chmod +x frpc`）。

也可以在启动客户端前通过环境变量 `UPMORE_FRPC_BIN` 指定 frpc 的完整路径，方便开发调试。

---

## 四、构建客户端

### Windows 构建

在项目根目录打开 PowerShell，执行脚本：

```powershell
powershell -ExecutionPolicy Bypass -File .\scripts\build-windows.ps1 -FrpcExe "C:\你的路径\frpc.exe"
```

脚本会依次执行：

1. `go mod tidy`：自动下载并整理 Go 依赖
2. `wails build -platform windows/amd64 -clean`：编译 Windows 64 位客户端
3. 把指定的 `frpc.exe` 复制到 `build\bin\frpc\frpc.exe`

如果暂时没有传入 `-FrpcExe`，脚本只构建客户端，之后需要手动把 `frpc.exe` 放到 `build\bin\frpc\frpc.exe`。

构建完成后，产物通常在：

```text
build\bin\UpmoreFRPTunnel.exe
build\bin\frpc\frpc.exe
```

双击 `UpmoreFRPTunnel.exe` 即可运行。

### 打包网页端下载 zip

如果要把“下载解压即可用”的完整包发布到网页端，执行：

```powershell
powershell -ExecutionPolicy Bypass -File .\scripts\package-windows.ps1 -FrpcExe "C:\你的路径\frpc.exe" -Version "1.0.0"
```

脚本会完成构建，并把 `UpmoreFRPTunnel.exe`、`frpc/frpc.exe`、`frpc/LICENSE` 打包为：

```text
dist\releases\v1.0.0\UpmoreFRPTunnel-v1.0.0-windows-x64.zip
```

把 zip 上传到你的下载/发布服务器，并让网页端「FRP 内网穿透」工具详情页的 Windows 下载按钮指向该压缩包的公开地址（Upmore 当前使用 `https://upmore.cn/downloads/upmore_frp_tunnel_desktop/UpmoreFRPTunnel-v1.0.0-windows-x64.zip`）。升级时同步更新 `update_log_list/update_log.json`，服务端会自动同步版本日志与工具版本。

没有 Wails CLI 时也可以直接使用 Go 构建（与脚本 fallback 一致）：

```powershell
go vet ./...
go build -tags "desktop,production" -ldflags "-H windowsgui -s -w" -o build\bin\UpmoreFRPTunnel.exe .
```

### macOS / Linux 构建

```bash
chmod +x ./scripts/build-unix.sh
./scripts/build-unix.sh /你的路径/frpc
```

或者手动执行：

```bash
go mod tidy
wails build -clean
```

`wails build` 默认按当前系统架构构建；需要交叉编译时参考 Wails 官方文档使用 `-platform` 参数。

### 开发模式

修改前端页面或 Go 代码后，可以用 Wails 开发模式调试：

```bash
wails dev
```

> 说明：本项目前端采用纯静态 `frontend/dist/index.html`，`wails.json` 中前端构建命令为空，不需要 Node.js/npm。开发模式下若浏览器热更新不可用，直接重新运行 `wails dev` 即可。

---

## 五、运行与界面使用

1. 运行客户端后进入 **登录** 页面。
2. 选择登录方式并点击“登录并领取今日凭证”：
   - **密码登录**：输入账号和密码。
   - **验证码登录**：输入注册邮箱，点击“获取验证码”后填写邮箱收到的 6 位验证码（60 秒内不可重复发送）。
   - 还没有账号可点击“还没有账号？去官网注册”打开官网注册。
3. 登录成功后进入主界面：
   - **本地服务** 卡片：配置第 1 条隧道（本地端口、自定义子域名）
     - 输入本地端口后会自动检测 `127.0.0.1:端口` 是否有服务监听
     - 输入子域名后自动防抖检查格式和当天占用情况
     - 点击“随机”图标可自动生成一个 8 位随机子域名
     - 需要第二条隧道时点击卡片标题右侧的“+”图标按钮（满 2 条后置灰，隧道 2 右上角垃圾桶图标可移除）
   - **底部状态栏**：左侧显示今日凭证剩余时间倒计时（过期后显示“重新领取”），右侧 `Cv: 版本号` 点击打开版本日志弹框
   - 顶部标题栏 Logo 可打开账号菜单（检查更新 / 退出登录），右侧切换主题；图标与倒计时统一使用悬浮气泡提示
   - 点击“启动隧道”后生成临时 frpc 配置并启动 frpc，公网访问地址直接显示在对应隧道项内，可复制或打开
   - 运行中可点击“停止隧道”，当天重新启动不会扣新额度
4. 底部 **连接日志** 面板可展开/收起、清空，显示 frpc 连接日志。
5. 关闭窗口时程序默认隐藏到系统托盘；左键单击不弹菜单，左键双击显示主窗口，右键弹出托盘菜单：
   - 显示主窗口
   - 启动 / 停止隧道
   - 检查更新
   - 退出（真正结束进程）

### 凭证与额度规则

- 必须登录账号才能免费领取凭证
- 每个账号每天只能领取 **1 个凭证**，当天再次领取会轮换令牌（旧令牌立即失效）
- 凭证有效期到当天 **23:59:59.999**
- 每个凭证最多同时运行 **2 条 HTTP 隧道**
- 当天可无限次停止 / 重新启动 / 重连
- 仅允许 HTTP 子域名隧道，拒绝 TCP/UDP 任意端口转发
- 子域名当天唯一，冲突时客户端立即提示

---

## 六、环境变量说明

客户端支持以下环境变量，方便联调或自定义部署：

| 环境变量 | 默认值 | 说明 |
| --- | --- | --- |
| `UPMORE_TUNNEL_API_BASE` | `https://upmore.cn/api` | Upmore 后端 API 地址。本地联调可设为 `http://127.0.0.1:4000` |
| `UPMORE_FRP_SERVER_ADDR` | `47.109.183.75` | frps 服务端地址 |
| `UPMORE_FRP_SERVER_PORT` | `60005` | frps 客户端连接端口 |
| `UPMORE_FRPC_BIN` | 空 | 指定 frpc 可执行文件完整路径；不设置时按程序目录查找 |

Windows PowerShell 临时设置环境变量示例：

```powershell
$env:UPMORE_TUNNEL_API_BASE = "http://127.0.0.1:4000"
$env:UPMORE_FRPC_BIN = "C:\frp\frpc.exe"
.\UpmoreFRPTunnel.exe
```

---

## 七、与 Upmore 后端的接口关系

客户端依赖以下后端接口（由 Upmore 后端 `FrpTunnelController` 提供）：

| 客户端动作 | 后端接口 | 说明 |
| --- | --- | --- |
| 发送邮箱登录验证码 | `POST /UnifiedUser/sendVerificationCode` | `to=1`、`account_type=1`、`account=邮箱`；仅支持已注册客户邮箱 |
| 密码登录 | `POST /UnifiedUser/doLogin` | `way=0`，账号密码统一登录，返回 access_token |
| 邮箱验证码登录 | `POST /UnifiedUser/doLogin` | `way=1`，`account=邮箱`、`password=验证码`，返回 access_token |
| 领取/轮换今日凭证 | `POST /Tool/FrpTunnel/issue` | 每账号每天 1 个凭证，返回凭证 ID 和令牌 |
| 获取今日凭证状态 | `POST /Tool/FrpTunnel/getCurrent` | 不轮换令牌，仅查询当前状态 |
| 检查子域名 | `POST /Tool/FrpTunnel/checkSubdomain` | 校验格式、保留词、当天占用 |
| 保存隧道配置 | `POST /Tool/FrpTunnel/saveTunnels` | 提交最多 2 个子域名，返回 tunnel-1/tunnel-2 绑定 |
| 检查客户端更新 | `POST /Tool/FrpTunnel/clientVersion` | 免登录；返回最新版本、发布时间、更新说明与工具详情页地址，启动时检查一次，也可在 Logo 菜单或托盘右键菜单手动检查 |

frpc 启动后会向 frps 发起登录与代理请求；凭证校验、子域名绑定等鉴权逻辑由 Upmore 服务端的 FRP 插件完成，客户端只使用后端领取的凭证启动 frpc。

---

## 八、版本与更新日志

- 当前客户端版本：`1.0.0`，定义在 `app.go` 的 `appVersion` 常量中
- 当前版本发布时间：`2026-12-17 17:45:27`，定义在 `app.go` 的 `appReleaseTime` 常量中
- 版本更新日志文件：`update_log_list/update_log.json`
- 发版时需要同步更新：
  1. `app.go` 中的 `appVersion` 与 `appReleaseTime`
  2. `wails.json` 的 `info.productVersion`
  3. `update_log_list/update_log.json` 中的版本与更新说明
  4. 把新的客户端成品与 `update_log_list/update_log.json` 上传到下载服务器，并按服务端发版流程同步版本信息；网页端不允许手工修改 `frp_tunnel` 的版本日志。
- 版本检查逻辑：客户端在启动时静默调用一次 `POST /Tool/FrpTunnel/clientVersion`，用户也可点击标题栏 Logo 下拉菜单或托盘右键菜单中的「检查更新」手动检查；只有远端版本号不同且发布时间晚于本地 `appReleaseTime` 才弹出更新提示框，按钮为「稍后再说」和「前往下载」；点击「前往下载」使用系统浏览器打开网页端工具详情页 `https://upmore.cn/workbench/tools/frp_tunnel`。手动检查无更新时提示当前已是最新版本。
- 凭证到期机制：登录成功后自动领取当日凭证（有效期至当天 23:59:59.999）；点击启动隧道时如果凭证过期或跨天会自动重新领取当天凭证；运行中到达到期时间会由后端定时器停止隧道并提示，底部状态栏显示「已过期」与「重新领取」入口，也可直接再次点击启动隧道自动补领。
- 本客户端是独立项目、独立版本线；网页端工具详情页的下载入口与版本日志都来自服务器客户端独立目录。

---

## 九、常见问题

### 1. 启动提示“未找到 frpc 程序”

- 确认把 `frpc.exe` 放在了 `UpmoreFRPTunnel.exe` 同目录下的 `frpc/frpc.exe`
- 或者设置环境变量 `UPMORE_FRPC_BIN` 指向真实 frpc 路径
- 确认下载的是与系统架构匹配的 frpc（Windows 通常为 `windows_amd64`）

### 2. 登录失败

- 检查账号密码是否正确，是否已在 Upmore 官网注册
- 检查网络能否访问 `https://upmore.cn/api`
- 本地联调时可通过 `UPMORE_TUNNEL_API_BASE` 指向本地后端

### 3. 子域名提示冲突

- 子域名当天被其他账号占用，换一个子域名或点击“随机”
- 注意 3~16 位小写字母、数字、连字符，首尾不能是连字符，不能使用 `www`、`api`、`admin` 等系统保留词

### 4. 启动隧道失败或 frpc 闪退

- 查看窗口底部“连接日志”面板中的 frpc 输出
- 确认当日凭证没有过期，且当前账号凭证没有被管理员吊销
- 确认服务端 FRP 插件鉴权配置正常（如为自建服务端，请联系服务端管理员检查）

### 5. 点击关闭窗口后程序还在

- 这是预期行为：关闭窗口只是隐藏到系统托盘，frpc 仍可继续运行
- 需要完全退出时，请在托盘菜单点击“退出”

### 6. Windows 构建提示缺少 WebView2

- 安装 Microsoft Edge WebView2 Runtime
- 运行 `wails doctor` 查看具体缺失项

---

## 十、安全说明

- 登录令牌（access_token）优先保存在操作系统凭据存储，不写入日志
- 当日明文凭证令牌只保存在内存和权限 0600 的临时 `frpc.toml` 中
- 隧道停止、进程退出或凭证到期时会删除临时配置文件
- 客户端界面日志不会打印明文令牌
- 正式分发前建议对 Windows 可执行文件进行代码签名，减少 SmartScreen 提示；macOS 发布需签名与公证

---

## 十一、开发备注

- 项目由 Go + Wails v2 实现，界面为单页静态 `frontend/dist/index.html`，不需要 Node.js 前端构建流程
- 修改 Go 代码后建议执行 `go vet ./...` 和 `wails build`（或 `go build`）验证
- Windows 1.0.0 已使用 Go 1.22.12 便携工具链完成 `go mod tidy`、`go vet ./...` 与 `go build -tags "desktop,production"` 编译验证，并做了启动存活冒烟测试；macOS / Linux 构建产物尚未在对应系统上实测
- 本机使用的便携 Go 工具链不在项目目录内，新环境首次构建请先按第三节安装 Go/Wails，并执行 `go mod tidy`
- 提交代码前请确认不要提交 `build/`、`frontend/wailsjs/` 等生成产物（已在 `.gitignore` 忽略）
- 发版与后端切换步骤请参考内部运维文档（不随本开源仓库分发）
