@echo off
setlocal
chcp 65001 >nul
title 清理 Upmore FRP 隧道客户端本地数据

echo.
echo  ============================================================
echo   Upmore FRP 隧道客户端 - 清理本地数据
echo  ============================================================
echo.
echo  本脚本会清理当前 Windows 用户下客户端保存的本地数据：
echo.
echo   [1] 登录凭据（Windows 凭据管理器通用凭据）
echo       upmore_frp_tunnel_desktop:session
echo   [2] 会话回落文件
echo       %APPDATA%\upmore_frp_tunnel_desktop\session.json
echo   [3] WebView2 本地数据目录
echo       %APPDATA%\UpmoreFRPTunnel.exe\EBWebView
echo       包含已保存的隧道配置、主题与网页缓存
echo.
echo  清理完成后重新打开客户端需要重新登录，已保存的隧道配置与主题会恢复默认。
echo  本脚本只清理本机客户端数据，不影响服务端账号与凭证记录。
echo.

tasklist /FI "IMAGENAME eq UpmoreFRPTunnel.exe" 2>nul | find /I "UpmoreFRPTunnel.exe" >nul
if not errorlevel 1 (
    echo  检测到 UpmoreFRPTunnel.exe 正在运行，请先退出客户端后再运行本脚本。
    echo.
    pause
    exit /b 1
)

set "ANSWER="
set /p "ANSWER=  确认清理请输入 Y 并回车，直接回车或其他输入取消："
if /I not "%ANSWER%"=="Y" (
    echo.
    echo  已取消，未做任何修改。
    echo.
    pause
    exit /b 0
)

echo.
echo  正在清理...

cmdkey /delete:upmore_frp_tunnel_desktop:session >nul 2>&1
if errorlevel 1 cmdkey /delete:LegacyGeneric:target=upmore_frp_tunnel_desktop:session >nul 2>&1
cmdkey /list | find /I "upmore_frp_tunnel_desktop:session" >nul
if errorlevel 1 (
    echo   [1] 已清理登录凭据或原本不存在
) else (
    echo   [1] 登录凭据删除失败，请在 控制面板 - 凭据管理器 - Windows 凭据 中手动删除 upmore_frp_tunnel_desktop:session
)

set "SESSION_FILE=%APPDATA%\upmore_frp_tunnel_desktop\session.json"
if exist "%SESSION_FILE%" (
    del /f /q "%SESSION_FILE%" >nul 2>&1
    if exist "%SESSION_FILE%" (
        echo   [2] 会话文件删除失败，请手动删除：%SESSION_FILE%
    ) else (
        echo   [2] 已删除会话文件
    )
) else (
    echo   [2] 未找到会话文件，已跳过
)

set "WEBVIEW_DIR=%APPDATA%\UpmoreFRPTunnel.exe\EBWebView"
if exist "%WEBVIEW_DIR%" (
    rmdir /s /q "%WEBVIEW_DIR%" >nul 2>&1
    if exist "%WEBVIEW_DIR%" (
        echo   [3] WebView2 数据目录删除失败，请先退出客户端后手动删除：%WEBVIEW_DIR%
    ) else (
        echo   [3] 已删除 WebView2 本地数据目录
    )
) else (
    echo   [3] 未找到 WebView2 数据目录，已跳过
)

echo.
echo  清理完成。重新打开客户端后需要重新登录。
echo.
pause
exit /b 0
