# Build Upmore FRP Tunnel desktop client for Windows amd64
# Usage: .\scripts\build-windows.ps1 [-FrpcExe "C:\path\to\frpc.exe"]
param(
    [string]$FrpcExe = ""
)

$ErrorActionPreference = "Stop"
Set-Location -LiteralPath (Split-Path -Parent $PSScriptRoot)

go mod tidy
if ($LASTEXITCODE -ne 0) { throw "go mod tidy failed" }

wails build -platform windows/amd64 -clean
if ($LASTEXITCODE -ne 0) { throw "wails build failed" }

if ($FrpcExe -ne "") {
    $targetDir = Join-Path (Get-Location) "build\bin\frpc"
    [System.IO.Directory]::CreateDirectory($targetDir) | Out-Null
    Copy-Item -LiteralPath $FrpcExe -Destination (Join-Path $targetDir "frpc.exe") -Force
    Write-Output "frpc copied to build\bin\frpc\frpc.exe"
} else {
    Write-Output "Tip: copy frpc.exe to build\bin\frpc\frpc.exe (or pass -FrpcExe)"
}
