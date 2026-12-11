#!/bin/sh
# Stages the Windows client for the Inno Setup script.
#
#   packaging/windows/build.sh <version> <wintun.dll> <wintun-LICENSE.txt> <outdir>
#
# Cross-compiles the three programs and copies them with the Wintun driver and
# its license into <outdir>/stage, next to doppler-vpn.iss. The GUI needs cgo,
# so set CC and CXX to a Windows cross compiler (for example llvm-mingw's
# x86_64-w64-mingw32-clang and x86_64-w64-mingw32-clang++).
#
# Then, on Windows, in <outdir>/stage:
#   ISCC /DMyAppVersion=<version> doppler-vpn.iss
set -eu

VERSION=${1:?version}
WINTUN=${2:?path to wintun.dll}
WINTUN_LICENSE=${3:?path to the Wintun license}
OUT=${4:?output directory}

ROOT=$(cd "$(dirname "$0")/../.." && pwd)
STAGE="$OUT/stage"
rm -rf "$STAGE"
mkdir -p "$STAGE"

cd "$ROOT"
export GOOS=windows GOARCH=amd64
go build -trimpath -ldflags "-s -w" -o "$STAGE/doppler-vpnd.exe" ./cmd/doppler-vpnd
go build -trimpath -ldflags "-s -w" -o "$STAGE/doppler-vpn.exe" ./cmd/doppler-vpn
CGO_ENABLED=1 go build -trimpath -ldflags "-s -w -H windowsgui" -o "$STAGE/doppler-vpn-gui.exe" ./cmd/doppler-vpn-gui

cp "$WINTUN" "$STAGE/wintun.dll"
cp "$WINTUN_LICENSE" "$STAGE/wintun-LICENSE.txt"
cp "$ROOT/packaging/windows/doppler-vpn.iss" "$STAGE/"

echo "staged $VERSION in $STAGE"
