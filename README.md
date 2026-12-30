# Upmore FRP Tunnel 桌面客户端

Upmore FRP 内网穿透独立桌面客户端，基于 **Go 1.22 + Wails v2 + 官方 frpc 0.68.1** 实现。

用户登录后即可把本地 1~2 个端口通过公网 `*.frp.upmore.cn` 暴露到互联网。每次手动启动隧道时自动获取新的 6 小时有效期凭证，可跨自然日；停止后再次启动同样重新计时，到期后隧道自动停止，需要手动重新启动隧道，不提供自动或手动续期。

桌面客户端源码开源：<https://gitee.com/upmore_lu_admin/upmore-frp-tunnel-desktop>。

客户端默认连接 Upmore 服务端，也可以通过环境变量指向本地服务端或自有兼容服务端。服务端接口约定见第七节，二次开发代码示例见第八节。

典型使用场景：本地开发调试、临时演示分享、访问内网 HTTP 服务。本客户端只映射本机已运行的 HTTP 服务端口，不提供静态文件夹托管或文件上传能力。

---

## 一、目录结构

```text
upmore_frp_tunnel_desktop/
├─ main.go                  # 程序入口：创建 App、配置 Wails 窗口并绑定应用对象
├─ app.go                   # 应用核心对象：登录会话、凭证获取与隧道生命周期、端口检测、复制/打开链接、退出
├─ api.go                   # Upmore 服务端 HTTP 接口封装（登录/获取凭证/检查子域名/保存隧道）
├─ tunnel.go                # frpc 启动/停止/状态/日志读取与清理/临时 TOML 配置生成
├─ tray.go                  # 系统托盘与托盘菜单事件
├─ tray_hook_windows.go     # Windows 托盘左键/双击消息拦截
├─ tray_hook_other.go       # 非 Windows 平台托盘钩子空实现
├─ store.go                 # 记住登录状态（系统凭据存储 + 本地文件回落）
├─ types.go                 # Go、前端页面与服务端接口之间的数据结构定义
├─ update.go                # Windows 自动更新：下载校验更新包、生成并启动 PowerShell 更新脚本
├─ update_windows.go        # Windows 专用：隐藏窗口启动独立 PowerShell 更新进程
├─ update_other.go          # 非 Windows 平台自动更新占位实现
├─ sysproc_windows.go       # Windows 专用：隐藏 frpc 控制台窗口
├─ sysproc_other.go         # macOS/Linux 专用：空的跨平台占位实现
├─ assets/
│  └─ tray.ico              # 托盘图标（已通过 go:embed 嵌入程序）
├─ frontend/
│  └─ dist/index.html       # 客户端界面静态页面（HTML + CSS + JS，由 Wails 嵌入）
├─ scripts/
│  ├─ build-windows.ps1     # Windows 构建脚本
│  ├─ package-windows.ps1   # Windows 构建并打包 zip 到客户端项目 dist/releases/v<版本>/
│  ├─ 清理本地数据.bat      # 随发布 zip 分发的本地数据清理脚本（人工确认后清理登录态/配置/缓存）
│  └─ build-unix.sh         # macOS/Linux 构建脚本
├─ update_log_list/
│  └─ update_log.json       # 客户端独立版本更新日志（当前版本 1.0.6）
├─ go.mod                   # Go 模块依赖声明
├─ wails.json               # Wails 项目配置
└─ .gitignore               # 忽略构建产物等文件
```

### 各 Go 文件作用说明

| 文件 | 作用 |
| --- | --- |
| `main.go` | 程序入口。把 `frontend/dist` 静态页面与 `update_log_list/update_log.json` 编译进可执行文件，启动 Wails 窗口，绑定 `App` 对象给前端调用。 |
| `app.go` | 前端能调用的主要业务方法：`Login`、`Logout`、`StartTunnel`、`StopTunnel`、`GetTunnelState`、`CheckSubdomain`、`CheckLocalPort`、`GetVersionLog`、`CopyText`、`OpenURL`、`Quit` 等。 |
| `api.go` | 所有请求 Upmore 服务端的 HTTP 代码，统一处理表单提交、超时、错误信息和 JSON 解析。 |
| `tunnel.go` | 启动和停止 frpc、生成临时 `frpc.toml`、读取 frpc 输出日志、到期自动停止、子域名/端口校验、查找 frpc 路径。 |
| `tray.go` | 创建系统托盘图标和“显示主窗口 / 检查更新 / 启动停止隧道 / 退出”菜单，处理托盘交互与菜单事件。 |
| `tray_hook_windows.go` / `tray_hook_other.go` | Windows 下拦截托盘左键单击/双击消息（单击不弹菜单、双击显示主窗口、右键保留菜单），其它平台为空实现。 |
| `store.go` | 登录状态保存：优先用操作系统自带凭据存储，失败时写入本机 `session.json`（权限 0600）。 |
| `types.go` | 所有结构体与字段说明，前端 JS 按 `json` 标签读取对应字段。 |
| `update.go` | Windows 自动更新：下载更新包到临时目录，解压校验 `UpmoreFRPTunnel.exe` 与 `frpc/frpc.exe`，确认无误后停止当前隧道并生成独立 PowerShell 更新脚本；脚本在旧进程退出后备份并替换安装目录中的程序文件，启动新版本，失败时自动回滚并恢复旧版本。 |
| `update_windows.go` / `update_other.go` | 用 Go 的编译标签区分平台：Windows 隐藏窗口启动独立 PowerShell 更新进程，其它平台返回“仅 Windows 支持自动更新”提示，源码仍可编译。 |
| `sysproc_windows.go` / `sysproc_other.go` | 用 Go 的编译标签区分平台，让 frpc 在 Windows 下不弹出黑色命令行窗口。 |

---

## 二、当前功能

- 登录账号，支持账号密码登录与邮箱验证码登录，按钮文案为「登录」；未注册邮箱验证通过后自动创建账号，登录本身不领取凭证
- 登录界面：双栏登录卡片铺满可用窗口区域且无圆角，登录窗口与主界面同为 900×720
- 顶部栏与左侧导航：网页端同款顶部标题栏（品牌 Logo / 主题切换 / 账号胶囊）与左侧导航（隧道 / 我的 / 设置 / 收起展开），Logo 点击返回隧道页不再弹下拉菜单
- 设置抽屉：右侧滑出，包含主题（亮色/暗色/跟随系统）、动画效果开关与检查更新；底部 `Cv: 版本号` 点击打开版本日志
- 我的页面：网页端同款账号封面与信息，提供设置、检查更新、前往 UPMORE 官网、退出登录，并提示修改用户信息请前往 UPMORE 官网
- 凭证机制：每次手动启动隧道时自动获取新的 6 小时有效期凭证；停止后再次启动重新计时；过期后隧道自动停止并提示手动重新启动；不提供自动或手动续期
- 登录状态保存：Windows 凭据管理器 / macOS Keychain / Linux Secret Service，失败时回落本地 `session.json`
- 主题切换：默认亮色，标题栏按钮可在亮色/暗色间切换，设置抽屉支持跟随系统；本地记忆用户选择与动画开关
- 自动记住上次填写的本地端口与子域名配置，重开客户端自动回填
- 最多配置 2 条 HTTP 隧道（2 个本地端口 + 2 个子域名），通过「本地服务」卡片标题右侧的「+」图标按钮添加第二条隧道（满 2 条后置灰），隧道 2 右上角垃圾桶图标移除
- 所有图标按钮统一使用自定义气泡提示，不使用浏览器原生 `title` 提示
- 子域名格式校验、在线占用冲突提示、随机生成子域名；仅其他隧道运行中使用时视为占用，离线后立即可被其他账号使用
- 本地端口监听检测（输入端口后自动检测 `127.0.0.1:端口` 是否可连接）
- 启动 / 停止 frpc，公网访问地址直接显示在对应隧道项内，支持复制地址、浏览器打开；运行中按钮显示剩余倒计时，点击即可停止隧道
- 系统托盘：关闭窗口后隐藏到托盘；左键单击不弹菜单，左键双击显示主窗口，右键弹出菜单（显示主窗口 / 检查更新 / 启动停止隧道 / 退出）
- 单实例运行：重复启动客户端时激活已有窗口，避免多个实例抢占同一凭证与子域名
- 断线自动重连：运行中 frpc 意外退出且凭证仍在有效期内时自动退避重连（最多 5 次，沿用本次启动凭证），状态徽标显示重连进度
- 连接日志面板：实时显示 frpc 输出（自动剥离彩色控制字符），提供复制、清空与展开/收起图标按钮，悬浮显示气泡提示；启动失败时自动展开日志面板
- 凭证倒计时：运行中按钮显示剩余有效期，最后 5 分钟变为琥珀色高亮；到期后自动停止隧道并提示手动重新启动隧道
- 版本日志弹框：网页端同款时间线、单条展开与自动滚动、管理员简略/详细切换、分页与每页条数/跳页；由设置抽屉底部 `Cv` 打开，内容读取客户端 `update_log_list/update_log.json`
- 自动检查并更新（Windows）：启动或手动检查发现新版本后弹出更新提示框，提示更新会断开当前隧道；点击「下载并更新」会直接下载新版本、校验更新包并自动停止隧道、替换程序文件、重启客户端，更新失败时自动回滚恢复旧版本；也可点击「前往网页下载」打开下载页。更新只替换安装目录中的程序文件，不会清除登录状态、隧道配置与主题；程序所在目录不可写时会提示移到可写目录或前往网页下载。macOS / Linux 仅保留源码与构建脚本，暂不支持自动更新
- 标题栏采用毛玻璃风格，品牌字标 `UPMORE FRP TUNNEL` 使用本地自托管开源字体 Audiowide（许可文件见 `frontend/dist/fonts/OFL.txt`），Logo 带悬浮动画；检查更新可在设置抽屉或系统托盘右键菜单中使用
- 压缩包附带 `清理本地数据.bat`：输入 `Y` 确认后清理本机保存的登录凭据、会话文件与 WebView2 本地数据（隧道配置、主题与缓存）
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

Wails 是把 Go 代码和前端页面打包成桌面程序的工具。执行：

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

### 生成 Windows 发布包

如果要把“下载解压即可用”的完整包发布出去，执行：

```powershell
powershell -ExecutionPolicy Bypass -File .\scripts\package-windows.ps1 -FrpcExe "C:\你的路径\frpc.exe" -Version "1.0.6"
```

脚本会完成构建，并把 `UpmoreFRPTunnel.exe`、`frpc/frpc.exe`、`frpc/LICENSE` 与 `清理本地数据.bat` 打包为：

```text
dist\releases\v1.0.6\UpmoreFRPTunnel-v1.0.6-windows-x64.zip
```

把 zip 上传到下载服务器，并把公开下载地址配置到下载页面。升级时同步更新 `update_log_list/update_log.json`，服务端会读取版本文件并同步版本信息。

发布包内的 `清理本地数据.bat` 用于清理本机保存的客户端数据，双击运行后会先列出将清理的三项内容：Windows 凭据管理器中的登录会话 `upmore_frp_tunnel_desktop:session`、会话回落文件 `%APPDATA%\upmore_frp_tunnel_desktop\session.json`，以及 WebView2 本地数据目录 `%APPDATA%\UpmoreFRPTunnel.exe\EBWebView`（包含已保存的隧道配置、主题与网页缓存）。脚本要求输入 `Y` 并回车确认，检测到客户端正在运行时会提示先退出；清理只影响本机客户端，不影响服务端账号与凭证记录，重新打开客户端后需要重新登录。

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
2. 选择登录方式并点击“登录”：
   - **密码登录**：输入账号和密码。
   - **邮箱验证码**：输入邮箱，点击“获取验证码”后填写邮箱收到的 6 位验证码（60 秒内不可重复发送，未注册邮箱验证通过后自动创建账号）。
3. 登录成功后进入主界面：
   - **顶部栏与左侧导航**：左侧导航包含「隧道」「我的」，底部为「设置」与「收起/展开」；顶部右侧为亮/暗主题切换与当前账号胶囊
   - **本地服务** 卡片：配置第 1 条隧道（本地端口、自定义子域名）
     - 输入本地端口后会自动检测 `127.0.0.1:端口` 是否有服务监听
     - 输入子域名后自动防抖检查格式和当前在线占用情况
     - 点击“随机”图标可自动生成一个 8 位随机子域名
     - 需要第二条隧道时点击卡片标题右侧的“+”图标按钮（满 2 条后置灰，隧道 2 右上角垃圾桶图标可移除）
   - 点击“启动隧道”时会获取新的 6 小时有效期凭证并启动 frpc，公网访问地址直接显示在对应隧道项内，可复制或打开
   - 运行中按钮显示剩余有效期倒计时（最后 5 分钟为琥珀色），点击即可停止隧道；手动停止后再次启动会重新获取 6 小时有效期并重新计时，不提供自动或手动续期
   - **设置抽屉**：点击左侧导航底部齿轮打开右侧设置抽屉，可切换主题（亮色/暗色/跟随系统）、开关动画效果、检查更新；底部 `Cv: 版本号` 点击打开版本日志弹框
   - **我的页面**：展示账号封面与信息，提供设置、检查更新、前往 UPMORE 官网、退出登录；修改用户信息请前往 UPMORE 官网
4. 底部 **连接日志** 面板可展开/收起、清空、复制，显示清理过控制字符的 frpc 连接日志。
5. 关闭窗口时程序默认隐藏到系统托盘；左键单击不弹菜单，左键双击显示主窗口，右键弹出托盘菜单：
   - 显示主窗口
   - 启动 / 停止隧道
   - 检查更新
   - 退出（真正结束进程）

### 凭证与额度规则

- 必须登录账号才能启动隧道
- 每账号同一时间保留 **1 个有效凭证**，每次手动启动隧道时获取并刷新为 **6 小时内有效**，可跨自然日
- 停止后再次手动启动同样重新获取 6 小时有效期并重新计时；当前凭证有效时再次启动会轮换令牌（旧令牌立即失效）
- 凭证到期后隧道自动停止，需要手动重新启动隧道重新获取 6 小时有效期，不提供自动续期或手动续期
- 每个凭证最多同时运行 **2 条 HTTP 隧道**
- 仅允许 HTTP 子域名隧道，拒绝 TCP/UDP 任意端口转发
- 子域名同一时间只能被一条运行中的隧道占用，没有运行中的同子域名时可被其他账号使用，冲突时客户端立即提示

---

## 六、环境变量说明

客户端支持以下环境变量，方便联调或自定义部署：

| 环境变量 | 默认值 | 说明 |
| --- | --- | --- |
| `UPMORE_TUNNEL_API_BASE` | `https://upmore.cn/api` | 服务端 API 基础地址。本地联调可设为 `http://127.0.0.1:4000` |
| `UPMORE_FRP_SERVER_ADDR` | `47.109.183.75` | frps 服务端地址 |
| `UPMORE_FRP_SERVER_PORT` | `60005` | frps 客户端连接端口 |
| `UPMORE_FRPC_BIN` | 空 | 指定 frpc 可执行文件完整路径；不设置时按程序目录查找 |

Windows PowerShell 临时设置环境变量示例：

```powershell
$env:UPMORE_TUNNEL_API_BASE = "http://127.0.0.1:4000"
$env:UPMORE_FRPC_BIN = "C:\frp\frpc.exe"
.\UpmoreFRPTunnel.exe
```

如果不方便使用环境变量，也可以直接修改代码中的默认值：

- 服务端 API 地址：`api.go` 中的 `defaultAPIBase`
- frps 地址与端口：`tunnel.go` 中的 `defaultFrpServerAddr`、`defaultFrpServerPort`

---

## 七、与 Upmore 服务端的接口约定

客户端依赖以下服务端接口（默认基础地址 `https://upmore.cn/api`）：

| 客户端动作 | 服务端接口 | 说明 |
| --- | --- | --- |
| 发送邮箱登录验证码 | `POST /UnifiedUser/sendVerificationCode` | `to=1`、`account_type=1`、`account=邮箱`、`source=frp_client`；未注册邮箱验证通过后由服务端自动创建账号 |
| 密码登录 | `POST /UnifiedUser/doLogin` | `way=0`，账号密码统一登录，返回 `accessToken` |
| 邮箱验证码登录 | `POST /UnifiedUser/doLogin` | `way=1`，`account=邮箱`、`password=验证码`，返回 `accessToken` |
| 获取启动凭证 | `POST /Tool/FrpTunnel/issue` | 客户端每次手动启动隧道时调用，有效期自本次启动时刻起 6 小时，再次调用会轮换令牌；返回凭证 ID 和令牌 |
| 检查子域名 | `POST /Tool/FrpTunnel/checkSubdomain` | 校验格式、保留词与当前在线隧道占用（仅其他运行中的同子域名占用） |
| 保存隧道配置 | `POST /Tool/FrpTunnel/saveTunnels` | 提交最多 2 个子域名，返回 tunnel-1/tunnel-2 绑定；离线绑定可被新凭证接管 |
| 检查客户端更新 | `POST /Tool/FrpTunnel/clientVersion` | 免登录；返回最新版本、发布时间、更新说明、详情页地址与 Windows 下载地址 `downloadUrl`，启动时检查一次，也可在设置抽屉或托盘右键菜单手动检查 |

请求统一使用 `application/x-www-form-urlencoded` 表单 POST；登录后的接口通过表单字段 `access_token` 传登录令牌。

服务端统一返回外层结构：

```json
{
  "functionSuccess": true,
  "resultSuccess": true,
  "msg": "获取成功",
  "resultData": {}
}
```

`functionSuccess` 表示接口逻辑是否执行成功，`resultSuccess` 表示业务结果是否成功；客户端优先把 `msg` 作为界面错误提示。

### 登录示例

```bash
curl -X POST "https://upmore.cn/api/UnifiedUser/doLogin" \
  -H "Content-Type: application/x-www-form-urlencoded" \
  -d "way=0&account=你的账号&password=你的密码&login_role=-1"
```

```json
{
  "functionSuccess": true,
  "resultSuccess": true,
  "msg": "登录成功",
  "resultData": {
    "id": "10001",
    "accessToken": "demo-access-token",
    "account": "demo",
    "loginObjectName": "demo"
  }
}
```

### 启动隧道获取凭证示例

```bash
curl -X POST "https://upmore.cn/api/Tool/FrpTunnel/issue" \
  -H "Content-Type: application/x-www-form-urlencoded" \
  -d "access_token=demo-access-token"
```

```json
{
  "functionSuccess": true,
  "resultSuccess": true,
  "msg": "领取凭证成功",
  "resultData": {
    "credentialId": "FTC202612170001",
    "token": "demo-credential-token",
    "credentialDate": "2026-12-17",
    "expireTime": 1797609599999,
    "maxTunnelNums": 2,
    "username": "demo"
  }
}
```

以上 JSON 仅作结构示意，实际字段值以服务端返回为准。

frpc 启动后会向 frps 发起登录与代理请求；凭证校验、子域名绑定与代理类型校验由服务端完成，客户端每次启动隧道时通过 `issue` 获取凭证后使用该凭证启动 frpc。

---

## 八、二次开发指南

客户端代码分为三层：`frontend/dist/index.html` 是界面与交互，`app.go` / `tunnel.go` / `tray.go` 是桌面本地能力，`api.go` 是服务端接口封装。所有业务方法都通过 Wails 绑定暴露给前端。

```text
frontend/dist/index.html
  │  window.go.main.App.<方法名>(...)
  ▼
main.go  Bind: app（Wails 绑定 App 导出方法）
  ▼
app.go / tunnel.go
  ├─ api.go    ──表单 POST──▶ Upmore 服务端接口
  └─ tunnel.go ──生成 frpc.toml──▶ 启动 frpc 进程
```

### 1. 前端调用 Go 方法与监听事件

`frontend/dist/index.html` 里通过 `window.go.main.App.<方法名>` 调用 Go 导出方法：

```js
// frontend/dist/index.html
var App = window.go.main.App;

async function call(method) {
    var args = Array.prototype.slice.call(arguments, 1);
    try {
        return await App[method].apply(App, args);
    } catch (error) {
        return { success: false, message: String(error) };
    }
}

// 对应 Go 的 func (a *App) StartTunnel(tunnels []TunnelInput) ActionResult
var result = await call('StartTunnel', [
    { localPort: 3000, subdomain: 'demo' }
]);
if (!result.success) {
    console.error(result.message);
}
```

Go 端通过 Wails 事件推送隧道日志与状态，前端监听方式如下：

```js
window.runtime.EventsOn('tunnel-log', function (line) {
    console.log(line.clock, line.text);
});

window.runtime.EventsOn('tunnel-state', function (state) {
    console.log(state.running, state.publicUrls, state.remainingSeconds);
});
```

可用事件名：`tunnel-log`、`logs-cleared`、`tunnel-state`、`tunnel-expired`、`tray-check-update`、`update-progress`。

### 2. 新增一个 Go 方法并调用服务端接口

`api.go` 中已有的接口封装写法如下，新增接口可照此复用 `formPost` 和 `decodeResultData`：

```go
// api.go：调用服务端接口并解析 resultData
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
```

然后在 `app.go` 新增导出的 `App` 方法，前端即可通过 `call('MyCurrentCredential')` 调用：

```go
// app.go：导出方法名首字母必须大写，前端才能通过 window.go.main.App 访问
func (a *App) MyCurrentCredential() ActionResult {
    a.mu.Lock()
    loggedIn := a.loggedIn
    accessToken := a.session.AccessToken
    a.mu.Unlock()

    if !loggedIn || strings.TrimSpace(accessToken) == "" {
        return ActionResult{Success: false, Message: "请先登录"}
    }
    data, err := apiGetCurrentCredential(accessToken)
    if err != nil {
        return ActionResult{Success: false, Message: err.Error()}
    }
    return ActionResult{
        Success: true,
        Message: "获取成功",
        Data: map[string]interface{}{
            "active":     data.Active,
            "expireTime": data.ExpireTime,
        },
    }
}
```

返回值统一使用 `ActionResult`（`success` / `message` / `data`），与 `frontend/dist/index.html` 里的 `result.success`、`result.message` 读取方式一致。前端新增调用后不需要额外注册，重新运行 `wails dev` 或重新构建即可。

### 3. 修改服务端地址或接入自有服务端

最简单的方式是通过环境变量覆盖，不必改代码：

```powershell
$env:UPMORE_TUNNEL_API_BASE = "http://127.0.0.1:4000"
$env:UPMORE_FRP_SERVER_ADDR = "你的 frps 地址"
$env:UPMORE_FRP_SERVER_PORT = "7000"
$env:UPMORE_FRPC_BIN = "C:\frp\frpc.exe"
.\UpmoreFRPTunnel.exe
```

如果要接入自有服务端，有两种做法：

1. 保持第七节的接口路径与响应外层结构不变，在服务端实现登录、领凭证、检查子域名、保存隧道、客户端版本等接口；
2. 或者直接修改 `api.go` 里的接口路径与解析逻辑，并同步修改 `types.go` 中对应的数据结构。

如果服务端返回格式不同，改 `api.go` 中的 `formPost`、`decodeResultData` 与各 `apiXxx` 方法即可，界面层不需要跟着改。

### 4. 修改 frpc 配置生成逻辑

`tunnel.go` 的 `writeFrpcConfig` 负责生成临时 `frpc.toml`，当前生成内容如下：

```toml
serverAddr = "47.109.183.75"
serverPort = 60005
user = "<credentialId>"
metadatas.token = "<当日令牌>"

[[proxies]]
name = "tunnel-1"
type = "http"
localIP = "127.0.0.1"
localPort = 3000
subdomain = "demo"
```

需要改代理类型、增加自定义参数或兼容不同版本 frpc 时，修改 `writeFrpcConfig` 里的拼接逻辑即可；凭证 ID、令牌与子域名绑定结果来自服务端的 `issue` 与 `saveTunnels` 返回。

### 5. 常见二次开发改法

| 需求 | 修改位置 |
| --- | --- |
| 修改服务端 API 默认地址 | `api.go` 的 `defaultAPIBase` 或环境变量 `UPMORE_TUNNEL_API_BASE` |
| 修改 frps 默认地址与端口 | `tunnel.go` 的 `defaultFrpServerAddr`、`defaultFrpServerPort` 或对应环境变量 |
| 修改最大隧道数量 | `tunnel.go` 的 `maxTunnelNums`（同时调整服务端限额） |
| 修改界面布局、文案、样式 | `frontend/dist/index.html` 中的 HTML、CSS、JS |
| 新增业务接口 | `api.go` 增加请求封装，`app.go` 增加导出方法，前端用 `call('方法名', ...)` 调用 |
| 修改隧道启动/停止与日志 | `tunnel.go` 的 `StartTunnel`、`stopTunnelInternal`、`waitFrpcReady` |
| 修改凭证获取与启动逻辑 | `app.go` 的 `StartTunnel`、`tunnel.go` 的启动流程与凭证过期处理 |
| 修改版本号与更新日志 | `app.go` 的 `appVersion` / `appReleaseTime`、`wails.json`、`update_log_list/update_log.json` |
| 修改主题与本地偏好 | `frontend/dist/index.html` 中的主题切换脚本 |

### 6. 调试建议

- 改 Go 代码后执行 `go vet ./...`，再用 `wails dev` 或 `wails build` / `go build` 验证
- 改 `frontend/dist/index.html` 后直接在客户端中刷新验证，建议同时做一次浏览器控制台检查
- 本地联调服务端时，把 `UPMORE_TUNNEL_API_BASE` 指向本地地址，把 `UPMORE_FRPC_BIN` 指向真实的 frpc，避免依赖系统路径
- 日志中的凭证令牌不会明文输出，排查问题时看服务端返回的 `msg` 与连接日志中的 frpc 输出

---

## 九、版本与更新日志

- 当前客户端版本：`1.0.6`，定义在 `app.go` 的 `appVersion` 常量中
- 当前版本发布时间：2026-12-30 13:17:25，定义在 `app.go` 的 `appReleaseTime` 常量中
- 版本更新日志文件：`update_log_list/update_log.json`
- 发版时需要同步更新：
  1. `app.go` 中的 `appVersion` 与 `appReleaseTime`
  2. `wails.json` 的 `info.productVersion`
  3. `update_log_list/update_log.json` 中的版本与更新说明
  4. 把新的客户端成品与 `update_log_list/update_log.json` 上传到下载服务器，服务端会自动读取版本文件并同步版本信息
- 版本检查逻辑：客户端在启动时静默调用一次 `POST /Tool/FrpTunnel/clientVersion`，用户也可在设置抽屉或托盘右键菜单中的「检查更新」手动检查；只有远端版本号不同且发布时间晚于本地 `appReleaseTime` 才弹出更新提示框。更新提示框提示“更新会断开当前隧道，下载完成后自动重启客户端”，按钮为「前往网页下载 / 稍后再说 / 下载并更新」：点击「下载并更新」调用 `ApplyClientUpdate`，下载并解压校验更新包后停止隧道，生成独立 PowerShell 更新脚本在旧进程退出后替换安装目录程序文件并启动新版本，替换或启动失败会自动回滚并恢复旧版本；下载或校验失败时隧道保持运行，并在弹框中显示错误与重试；点击「前往网页下载」使用系统浏览器打开服务端返回的详情页地址（`ClientVersionData.detailUrl`）。手动检查无更新时提示当前已是最新版本。
- 凭证到期机制：登录后不领取凭证；每次手动点击启动隧道时调用服务端获取新的 6 小时有效期凭证并重新计时，手动停止后再次启动同样重新计时；凭证到期后由客户端定时器自动停止隧道并提示手动重新启动隧道；不提供自动续期或手动续期。
- 本客户端是独立项目、独立版本线，版本日志随客户端文件维护。

---

## 十、常见问题

### 1. 启动提示“未找到 frpc 程序”

- 确认把 `frpc.exe` 放在了 `UpmoreFRPTunnel.exe` 同目录下的 `frpc/frpc.exe`
- 或者设置环境变量 `UPMORE_FRPC_BIN` 指向真实 frpc 路径
- 确认下载的是与系统架构匹配的 frpc（Windows 通常为 `windows_amd64`）

### 2. 登录失败

- 检查账号密码是否正确；邮箱验证码登录时未注册邮箱验证通过后会自动创建账号
- 检查网络能否访问 `https://upmore.cn/api`
- 本地联调时可通过 `UPMORE_TUNNEL_API_BASE` 指向本地服务端

### 3. 子域名提示冲突

- 子域名当前有其他账号的隧道正在运行使用，换一个子域名或等待对方停止后重试，也可点击“随机”
- 注意 3~16 位小写字母、数字、连字符，首尾不能是连字符，不能使用 `www`、`api`、`admin` 等系统保留词

### 4. 启动隧道失败或 frpc 闪退

- 查看窗口底部“连接日志”面板中的 frpc 输出
- 确认当前凭证没有过期，且当前账号凭证未被禁用
- 确认服务端 FRP 插件鉴权配置正常（如为自建服务端，请联系服务端维护者检查）
- 运行中网络波动导致 frpc 退出时会自动重连 5 次，持续失败后可查看连接日志并手动重新启动

### 5. 重复打开客户端没有出现新窗口

- 客户端启用了单实例锁，重复启动会激活已打开的窗口，属于预期行为

### 6. 点击关闭窗口后程序还在

- 这是预期行为：关闭窗口只是隐藏到系统托盘，frpc 仍可继续运行
- 需要完全退出时，请在托盘菜单点击“退出”

### 7. Windows 构建提示缺少 WebView2

- 安装 Microsoft Edge WebView2 Runtime
- 运行 `wails doctor` 查看具体缺失项

### 8. 如何清除本机保存的登录状态、隧道配置与缓存

- 退出客户端后运行压缩包内的 `清理本地数据.bat`，按提示输入 `Y` 并回车确认
- 脚本会清理 Windows 凭据管理器中的登录会话、`%APPDATA%\upmore_frp_tunnel_desktop\session.json` 与 `%APPDATA%\UpmoreFRPTunnel.exe\EBWebView`
- 清理完成后重新打开客户端需要重新登录，已保存的隧道配置与主题会恢复默认

---

## 十一、安全说明

- 登录令牌（access_token）优先保存在操作系统凭据存储，不写入日志
- 当前明文凭证令牌只保存在内存和权限 0600 的临时 `frpc.toml` 中
- 隧道停止、进程退出或凭证到期时会删除临时配置文件
- 客户端界面日志不会打印明文令牌
- 正式分发前建议对 Windows 可执行文件进行代码签名，减少 SmartScreen 提示；macOS 发布需签名与公证

---

## 十二、开发备注

- 项目由 Go + Wails v2 实现，界面为单页静态 `frontend/dist/index.html`，不需要 Node.js 前端构建流程
- 修改 Go 代码后建议执行 `go vet ./...` 和 `wails build`（或 `go build`）验证
- 当前 Windows 已完成编译与启动冒烟验证；macOS / Linux 构建脚本尚未在对应系统上实测
- 提交代码前请确认不要提交 `build/`、`frontend/wailsjs/` 等生成产物（已在 `.gitignore` 忽略）
