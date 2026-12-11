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
# Then, on Windows, run build-installer.bat in <outdir>/stage. It passes the
# version to Inno Setup, so the installer and the Apps list show it.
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

# The installer needs the version from this build, so the batch file passes it
# to ISCC. It finds Inno Setup 6 or 7 in the usual folders.
cat > "$STAGE/build-installer.bat" <<'BAT'
@echo off
rem Builds dist\doppler-vpn-setup-VERSION.exe from this folder.
set "ISCC=%ProgramFiles(x86)%\Inno Setup 6\ISCC.exe"
if not exist "%ISCC%" set "ISCC=%ProgramFiles%\Inno Setup 7\ISCC.exe"
if not exist "%ISCC%" set "ISCC=%ProgramFiles%\Inno Setup 6\ISCC.exe"
if not exist "%ISCC%" (
  echo ISCC.exe not found. Install Inno Setup 6 or later.
  exit /b 1
)
"%ISCC%" /DMyAppVersion=VERSION doppler-vpn.iss
BAT
sed -i "s/VERSION/$VERSION/g" "$STAGE/build-installer.bat"
sed -i 's/$/\r/' "$STAGE/build-installer.bat"

echo "staged $VERSION in $STAGE; run build-installer.bat on Windows"
