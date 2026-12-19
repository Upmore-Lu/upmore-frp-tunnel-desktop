// 文件说明：Windows 客户端自动更新（下载安装包、校验解压、生成更新脚本并重启）。
//
// 说明：
// 1. 当前仅 Windows 支持自动更新，其它系统由 update_other.go 提供不支持提示；
// 2. 下载和解压都在临时目录完成，确认新包完整后才停止隧道并启动更新脚本；
// 3. 真正的文件替换与回滚由独立 PowerShell 脚本在旧进程退出后执行，避免 Windows 文件占用冲突；
// 4. 本地登录凭据与 WebView2 数据位于 %APPDATA%，更新只替换安装目录中的程序文件。
package main

import (
	"archive/zip"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"strings"
	"time"
)

const (
	// updateInstallExeName 发布包中的客户端可执行文件名。
	updateInstallExeName = "UpmoreFRPTunnel.exe"
	// updateMaxZipBytes 更新包解压后允许的最大体积（防止异常压缩包占满磁盘）。
	updateMaxZipBytes = 256 * 1024 * 1024
	// updateDownloadTimeout 单个客户端安装包下载超时时间。
	updateDownloadTimeout = 5 * time.Minute
)

// updateScriptOptions 生成 PowerShell 更新脚本所需的参数。
type updateScriptOptions struct {
	OldPID     int    // 当前正在运行的客户端进程 PID
	FrpcPID    int    // 当前运行的 frpc 子进程 PID；未运行时为 0
	InstallDir string // 客户端安装目录（当前 exe 所在目录）
	StageDir   string // 解压后的新版本文件目录
	ExeName    string // 当前客户端可执行文件名
	WorkDir    string // 本次更新的临时工作目录
	LogFile    string // 更新日志文件路径
}

// ApplyClientUpdate 下载最新版本并准备重启更新（供前端更新弹框调用）。
//
// 返回：
// - Success=true 表示已下载解压并拉起更新脚本，客户端即将退出重启；
// - Success=false 时 Message 为可展示给用户的失败原因。
func (a *App) ApplyClientUpdate() ActionResult {
	// 1. 仅 Windows 支持自动更新
	if !autoUpdateSupported() {
		return ActionResult{Success: false, Message: "当前系统暂不支持自动更新，请前往网页下载"}
	}

	// 2. 获取最新版本与下载地址
	a.emitUpdateProgress("prepare", -1, "正在获取更新信息…")
	data, err := apiClientVersion()
	if err != nil {
		return ActionResult{Success: false, Message: "获取更新信息失败，请前往网页下载"}
	}
	downloadURL := strings.TrimSpace(data.DownloadURL)
	if downloadURL == "" {
		return ActionResult{Success: false, Message: "未获取到下载地址，请前往网页下载"}
	}
	if strings.TrimSpace(data.Version) == appVersion {
		return ActionResult{Success: false, Message: "当前已是最新版本"}
	}

	// 3. 获取程序目录并检查写入权限（只读目录直接提示，不再下载）
	exePath, err := os.Executable()
	if err != nil {
		return ActionResult{Success: false, Message: "无法获取客户端程序目录，请前往网页下载"}
	}
	exePath, err = filepath.Abs(exePath)
	if err != nil {
		return ActionResult{Success: false, Message: "无法获取客户端程序目录，请前往网页下载"}
	}
	installDir := filepath.Dir(exePath)
	exeName := filepath.Base(exePath)
	writeTest, err := os.CreateTemp(installDir, ".upmore_update_write_test_*")
	if err != nil {
		return ActionResult{Success: false, Message: "当前目录没有写入权限，请移到可写目录或前往网页下载"}
	}
	writeTestName := writeTest.Name()
	_ = writeTest.Close()
	_ = os.Remove(writeTestName)

	// 4. 创建临时工作目录
	workDir, err := os.MkdirTemp("", "upmore_frp_update_*")
	if err != nil {
		return ActionResult{Success: false, Message: "创建更新临时目录失败，请前往网页下载"}
	}
	cleanupWorkDir := true
	defer func() {
		if cleanupWorkDir {
			_ = os.RemoveAll(workDir)
		}
	}()
	zipPath := filepath.Join(workDir, "update.zip")
	stageDir := filepath.Join(workDir, "stage")
	if err := os.MkdirAll(stageDir, 0755); err != nil {
		return ActionResult{Success: false, Message: "创建更新临时目录失败，请前往网页下载"}
	}

	// 5. 下载更新包（期间隧道保持运行，下载失败不影响当前连接）
	a.emitUpdateProgress("download", -1, "正在下载新版本…")
	if err := downloadUpdatePackage(downloadURL, zipPath, func(percent int) {
		a.emitUpdateProgress("download", percent, fmt.Sprintf("正在下载新版本 %d%%", percent))
	}); err != nil {
		return ActionResult{Success: false, Message: "下载更新失败，请前往网页下载：" + err.Error()}
	}

	// 6. 解压并校验必要文件
	a.emitUpdateProgress("extract", -1, "正在解压更新包…")
	if err := extractUpdatePackage(zipPath, stageDir); err != nil {
		return ActionResult{Success: false, Message: "解压更新包失败，请前往网页下载：" + err.Error()}
	}
	if _, err := os.Stat(filepath.Join(stageDir, updateInstallExeName)); err != nil {
		return ActionResult{Success: false, Message: "更新包缺少客户端程序，请前往网页下载"}
	}
	if _, err := os.Stat(filepath.Join(stageDir, "frpc", "frpc.exe")); err != nil {
		return ActionResult{Success: false, Message: "更新包缺少 frpc 程序，请前往网页下载"}
	}

	// 7. 生成并启动更新脚本（失败时隧道保持运行，不影响当前连接）
	a.emitUpdateProgress("apply", -1, "正在停止隧道并准备重启…")
	a.mu.Lock()
	frpcPID := 0
	if a.cmd != nil && a.cmd.Process != nil {
		frpcPID = a.cmd.Process.Pid
	}
	a.mu.Unlock()
	scriptPath := filepath.Join(workDir, "apply_update.ps1")
	opts := updateScriptOptions{
		OldPID:     os.Getpid(),
		FrpcPID:    frpcPID,
		InstallDir: installDir,
		StageDir:   stageDir,
		ExeName:    exeName,
		WorkDir:    workDir,
		LogFile:    filepath.Join(os.TempDir(), "upmore_frp_update.log"),
	}
	if err := writeUpdateScript(scriptPath, opts); err != nil {
		return ActionResult{Success: false, Message: "生成更新脚本失败，请前往网页下载"}
	}
	if err := launchDetachedPowerShell(scriptPath); err != nil {
		return ActionResult{Success: false, Message: "启动更新程序失败，请前往网页下载"}
	}
	cleanupWorkDir = false // 临时目录由更新脚本清理

	// 8. 停止隧道并退出当前进程，让更新脚本完成文件替换与新版本启动
	a.mu.Lock()
	a.quitting = true
	a.mu.Unlock()
	a.stopTunnelInternal("更新客户端")
	a.emitUpdateProgress("restart", -1, "更新准备完成，客户端即将重启…")
	go func() {
		time.Sleep(600 * time.Millisecond)
		a.Quit()
	}()
	return ActionResult{Success: true, Message: "更新准备完成，客户端即将重启"}
}

// emitUpdateProgress 向前端广播更新阶段与下载进度，供更新弹框显示状态。
func (a *App) emitUpdateProgress(stage string, percent int, message string) {
	a.emit("update-progress", map[string]interface{}{
		"stage":   stage,
		"percent": percent,
		"message": message,
	})
}

// downloadUpdatePackage 下载更新 zip 并回调下载百分比进度。
func downloadUpdatePackage(downloadURL string, destPath string, onPercent func(int)) error {
	// 1. 发起下载请求
	client := &http.Client{Timeout: updateDownloadTimeout}
	req, err := http.NewRequest(http.MethodGet, downloadURL, nil)
	if err != nil {
		return errors.New("下载地址不合法")
	}
	resp, err := client.Do(req)
	if err != nil {
		return errors.New("网络连接失败")
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return fmt.Errorf("下载地址返回 HTTP %d", resp.StatusCode)
	}

	// 2. 写入临时文件并统计进度
	out, err := os.Create(destPath)
	if err != nil {
		return errors.New("无法写入临时文件")
	}
	total := resp.ContentLength
	buf := make([]byte, 32*1024)
	var written int64
	lastPercent := -1
	lastReport := time.Now()
	for {
		n, readErr := resp.Body.Read(buf)
		if n > 0 {
			if _, writeErr := out.Write(buf[:n]); writeErr != nil {
				_ = out.Close()
				return errors.New("写入临时文件失败")
			}
			written += int64(n)
			if total > 0 && onPercent != nil {
				percent := int(written * 100 / total)
				if percent > 99 {
					percent = 99
				}
				if percent != lastPercent && (percent-lastPercent >= 2 || time.Since(lastReport) >= 250*time.Millisecond) {
					lastPercent = percent
					lastReport = time.Now()
					onPercent(percent)
				}
			}
		}
		if readErr == io.EOF {
			break
		}
		if readErr != nil {
			_ = out.Close()
			return errors.New("下载中断")
		}
	}
	if err := out.Close(); err != nil {
		return errors.New("保存更新包失败")
	}
	if written <= 0 {
		return errors.New("下载文件为空")
	}
	if total > 0 && written != total {
		return errors.New("下载文件不完整")
	}
	if onPercent != nil {
		onPercent(100)
	}
	return nil
}

// extractUpdatePackage 安全解压更新 zip 到指定目录。
func extractUpdatePackage(zipPath string, destDir string) error {
	reader, err := zip.OpenReader(zipPath)
	if err != nil {
		return errors.New("更新包不是有效的 zip 文件")
	}
	defer reader.Close()
	absDest, err := filepath.Abs(destDir)
	if err != nil {
		return errors.New("解压目录不合法")
	}
	var totalUncompressed uint64
	for _, file := range reader.File {
		// 1. 跳过目录与符号链接
		if file.FileInfo().IsDir() || file.Mode()&os.ModeSymlink != 0 {
			continue
		}
		// 2. 路径安全检查 防止 zip 路径穿越
		name := strings.ReplaceAll(file.Name, "\\", "/")
		cleaned := path.Clean(name)
		if cleaned == "." || cleaned == ".." || strings.HasPrefix(cleaned, "../") || strings.HasPrefix(cleaned, "/") || strings.Contains(cleaned, ":") {
			return errors.New("更新包包含非法路径")
		}
		target := filepath.Join(absDest, filepath.FromSlash(cleaned))
		if !strings.HasPrefix(target, absDest+string(os.PathSeparator)) {
			return errors.New("更新包包含越界路径")
		}
		// 3. 限制解压总体积
		totalUncompressed += file.UncompressedSize64
		if totalUncompressed > updateMaxZipBytes {
			return errors.New("更新包解压体积过大")
		}
		// 4. 写入文件
		src, err := file.Open()
		if err != nil {
			return errors.New("读取更新包文件失败")
		}
		if err := os.MkdirAll(filepath.Dir(target), 0755); err != nil {
			_ = src.Close()
			return errors.New("创建更新目录失败")
		}
		out, err := os.OpenFile(target, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0644)
		if err != nil {
			_ = src.Close()
			return errors.New("写入更新文件失败")
		}
		_, copyErr := io.Copy(out, io.LimitReader(src, int64(updateMaxZipBytes)+1))
		closeErr := out.Close()
		_ = src.Close()
		if copyErr != nil || closeErr != nil {
			return errors.New("解压更新文件失败")
		}
	}
	return nil
}

// writeUpdateScript 生成独立 PowerShell 更新脚本（带 UTF-8 BOM 兼容 Windows PowerShell 5）。
func writeUpdateScript(scriptPath string, opts updateScriptOptions) error {
	quote := func(value string) string {
		return "'" + strings.ReplaceAll(value, "'", "''") + "'"
	}
	content := fmt.Sprintf(`$ErrorActionPreference = 'Stop'
$oldPid = %d
$frpcPid = %d
$installDir = %s
$stageDir = %s
$exeName = %s
$workDir = %s
$logFile = %s
$backupDir = Join-Path $env:TEMP ('upmore_frp_update_backup_' + [guid]::NewGuid().ToString('N'))
$targetMap = @()
function Write-Log([string]$msg) {
  try { Add-Content -LiteralPath $logFile -Value ((Get-Date -Format 'yyyy-MM-dd HH:mm:ss') + ' ' + $msg) -Encoding UTF8 } catch {}
}
function Write-ErrorBox([string]$msg) {
  try {
    Add-Type -AssemblyName PresentationFramework
    [System.Windows.MessageBox]::Show($msg, 'Upmore FRP Tunnel') | Out-Null
  } catch {}
}
try {
  Write-Log 'updater started'
  $deadline = (Get-Date).AddSeconds(25)
  while (Get-Process -Id $oldPid -ErrorAction SilentlyContinue) {
    if ((Get-Date) -gt $deadline) { throw '等待旧版本退出超时' }
    Start-Sleep -Milliseconds 200
  }
  if ($frpcPid -gt 0) {
    try { Stop-Process -Id $frpcPid -Force -ErrorAction SilentlyContinue } catch {}
    Start-Sleep -Milliseconds 400
  }
  $stageFiles = @(Get-ChildItem -LiteralPath $stageDir -Recurse -File -ErrorAction Stop)
  if ($stageFiles.Count -eq 0) { throw '更新包为空' }
  foreach ($file in $stageFiles) {
    $rel = $file.FullName.Substring($stageDir.Length).TrimStart('\')
    if ($rel -ieq 'UpmoreFRPTunnel.exe') { $rel = $exeName }
    $targetMap += [pscustomobject]@{ Source = $file.FullName; Rel = $rel }
  }
  New-Item -ItemType Directory -Force -Path $backupDir | Out-Null
  foreach ($item in $targetMap) {
    $dest = Join-Path $installDir $item.Rel
    if (Test-Path -LiteralPath $dest) {
      $bak = Join-Path $backupDir $item.Rel
      New-Item -ItemType Directory -Force -Path (Split-Path -Parent $bak) | Out-Null
      Copy-Item -LiteralPath $dest -Destination $bak -Force
    }
  }
  foreach ($item in $targetMap) {
    $dest = Join-Path $installDir $item.Rel
    New-Item -ItemType Directory -Force -Path (Split-Path -Parent $dest) | Out-Null
    $copied = $false
    for ($i = 0; $i -lt 40; $i++) {
      try {
        Copy-Item -LiteralPath $item.Source -Destination $dest -Force -ErrorAction Stop
        $copied = $true
        break
      } catch {
        Start-Sleep -Milliseconds 250
      }
    }
    if (-not $copied) { throw ('无法写入 ' + $dest) }
  }
  Write-Log 'files replaced'
  $exePath = Join-Path $installDir $exeName
  Start-Process -FilePath $exePath -WorkingDirectory $installDir
  Start-Sleep -Milliseconds 2000
  $running = Get-Process -Name ([IO.Path]::GetFileNameWithoutExtension($exeName)) -ErrorAction SilentlyContinue
  if (-not $running) { throw '新版本启动失败' }
  Write-Log 'new version started'
} catch {
  $errMsg = $_.Exception.Message
  Write-Log ('update failed: ' + $errMsg)
  try {
    if (Test-Path -LiteralPath $backupDir) {
      foreach ($item in $targetMap) {
        $bak = Join-Path $backupDir $item.Rel
        $dest = Join-Path $installDir $item.Rel
        if (Test-Path -LiteralPath $bak) {
          Copy-Item -LiteralPath $bak -Destination $dest -Force -ErrorAction SilentlyContinue
        } elseif (Test-Path -LiteralPath $dest) {
          Remove-Item -LiteralPath $dest -Force -ErrorAction SilentlyContinue
        }
      }
    }
  } catch {}
  try {
    $exePath = Join-Path $installDir $exeName
    if (Test-Path -LiteralPath $exePath) { Start-Process -FilePath $exePath -WorkingDirectory $installDir }
  } catch {}
  Write-ErrorBox ('自动更新失败：' + $errMsg + '，已恢复旧版本，请前往网页下载更新。')
}
if (Test-Path -LiteralPath $backupDir) { Remove-Item -LiteralPath $backupDir -Recurse -Force -ErrorAction SilentlyContinue }
try {
  Start-Process -FilePath 'cmd.exe' -ArgumentList '/c', ('ping -n 3 127.0.0.1 >nul & rmdir /s /q "' + $workDir + '"') -WindowStyle Hidden
} catch {}
`,
		opts.OldPID,
		opts.FrpcPID,
		quote(opts.InstallDir),
		quote(opts.StageDir),
		quote(opts.ExeName),
		quote(opts.WorkDir),
		quote(opts.LogFile),
	)
	// Windows PowerShell 5 读取无 BOM UTF-8 脚本可能乱码 写入 UTF-8 BOM
	data := append([]byte{0xEF, 0xBB, 0xBF}, []byte(content)...)
	return os.WriteFile(scriptPath, data, 0644)
}
