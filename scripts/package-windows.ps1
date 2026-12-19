# Build and package Upmore FRP Tunnel for Windows x64.
# Usage: .\scripts\package-windows.ps1 -FrpcExe "C:\path\to\frpc.exe" [-Version "1.0.3"]
param(
    [Parameter(Mandatory = $true)]
    [string]$FrpcExe,
    [string]$Version = "1.0.3"
)

$ErrorActionPreference = "Stop"
Set-Location -LiteralPath (Split-Path -Parent $PSScriptRoot)

if (-not (Test-Path -LiteralPath $FrpcExe)) {
    throw "frpc.exe not found: $FrpcExe"
}

go mod tidy
if ($LASTEXITCODE -ne 0) { throw "go mod tidy failed" }

go vet ./...
if ($LASTEXITCODE -ne 0) { throw "go vet failed" }

$wails = Get-Command wails -ErrorAction SilentlyContinue
if ($wails) {
    wails build -platform windows/amd64 -clean
} else {
    # Fallback: plain go build works for the static embedded frontend.
    New-Item -ItemType Directory -Force -Path "build\bin" | Out-Null
    go build -tags "desktop,production" -ldflags "-H windowsgui -s -w" -o "build\bin\UpmoreFRPTunnel.exe" .
}
if ($LASTEXITCODE -ne 0) { throw "build failed" }

$frpcDir = Join-Path (Get-Location) "build\bin\frpc"
New-Item -ItemType Directory -Force -Path $frpcDir | Out-Null
$frpcDest = Join-Path $frpcDir "frpc.exe"
$frpcSource = [System.IO.Path]::GetFullPath($FrpcExe)
if ($frpcSource -ne [System.IO.Path]::GetFullPath($frpcDest)) {
    Copy-Item -LiteralPath $FrpcExe -Destination $frpcDest -Force
}
if (-not (Test-Path -LiteralPath (Join-Path $frpcDir "LICENSE"))) {
    $frpcSourceLicense = Join-Path (Split-Path -Parent $FrpcExe) "LICENSE"
    if (Test-Path -LiteralPath $frpcSourceLicense) {
        Copy-Item -LiteralPath $frpcSourceLicense -Destination (Join-Path $frpcDir "LICENSE") -Force
    }
}

$localReleaseDir = Join-Path (Get-Location) "dist\releases\v$Version"
New-Item -ItemType Directory -Force -Path $localReleaseDir | Out-Null
$zipPath = Join-Path (Resolve-Path $localReleaseDir) "UpmoreFRPTunnel-v$Version-windows-x64.zip"
if (Test-Path -LiteralPath $zipPath) { Remove-Item -LiteralPath $zipPath -Force }

Add-Type -AssemblyName System.IO.Compression.FileSystem
$stage = Join-Path (Get-Location) "build\package-stage"
if (Test-Path -LiteralPath $stage) { Remove-Item -LiteralPath $stage -Recurse -Force }
New-Item -ItemType Directory -Force -Path (Join-Path $stage "frpc") | Out-Null
Copy-Item -LiteralPath "build\bin\UpmoreFRPTunnel.exe" -Destination (Join-Path $stage "UpmoreFRPTunnel.exe") -Force
$cleanupScript = Get-ChildItem -LiteralPath (Join-Path (Get-Location) "scripts") -Filter "*.bat" | Select-Object -First 1
if (-not $cleanupScript) { throw "cleanup batch script not found in scripts folder" }
Copy-Item -LiteralPath $cleanupScript.FullName -Destination (Join-Path $stage $cleanupScript.Name) -Force
Copy-Item -LiteralPath (Join-Path $frpcDir "frpc.exe") -Destination (Join-Path $stage "frpc\frpc.exe") -Force
if (Test-Path -LiteralPath (Join-Path $frpcDir "LICENSE")) {
    Copy-Item -LiteralPath (Join-Path $frpcDir "LICENSE") -Destination (Join-Path $stage "frpc\LICENSE") -Force
}
[System.IO.Compression.ZipFile]::CreateFromDirectory($stage, $zipPath, [System.IO.Compression.CompressionLevel]::Optimal, $false)
Remove-Item -LiteralPath $stage -Recurse -Force
Write-Output "Package created: $zipPath"
Write-Output "Upload this zip to your download/release server and keep update_log_list/update_log.json in sync."
