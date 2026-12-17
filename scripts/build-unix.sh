#!/usr/bin/env bash
# Build Upmore FRP Tunnel desktop client on macOS / Linux
# Usage: ./scripts/build-unix.sh [path/to/frpc]
set -e
cd "$(dirname "$0")/.."
go mod tidy
wails build -clean
if [ -n "${1:-}" ]; then
    mkdir -p build/bin/frpc
    cp "$1" build/bin/frpc/frpc
    chmod +x build/bin/frpc/frpc
    echo "frpc copied to build/bin/frpc/frpc"
fi
