#!/bin/sh
# Copyright (C) 2026 Julio Torres
#
# This file is part of Doppler VPN.
#
# Doppler VPN is free software: you can redistribute it and/or modify
# it under the terms of the GNU General Public License as published by
# the Free Software Foundation, either version 3 of the License, or
# (at your option) any later version.
#
# Doppler VPN is distributed in the hope that it will be useful,
# but WITHOUT ANY WARRANTY; without even the implied warranty of
# MERCHANTABILITY or FITNESS FOR A PARTICULAR PURPOSE.  See the
# GNU General Public License for more details.
#
# You should have received a copy of the GNU General Public License
# along with Doppler VPN.  If not, see <https://www.gnu.org/licenses/>.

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

cp "$ROOT/packaging/windows/sign.ps1" "$STAGE/"

# The installer needs the version from this build, so the batch file passes it
# to ISCC. It finds Inno Setup 6 or 7 in the usual folders. When
# DOPPLER_SIGN_PFX is set, the programs and the installer are signed too (see
# sign.ps1); the uninstaller is signed by Inno Setup through SignTool.
cat > "$STAGE/build-installer.bat" <<'BAT'
@echo off
rem Builds dist\doppler-vpn-setup-VERSION.exe from this folder.
cd /d "%~dp0"
powershell -NoProfile -ExecutionPolicy Bypass -File sign.ps1 doppler-vpnd.exe doppler-vpn.exe doppler-vpn-gui.exe
if errorlevel 1 exit /b 1
set "ISCC=%ProgramFiles(x86)%\Inno Setup 6\ISCC.exe"
if not exist "%ISCC%" set "ISCC=%ProgramFiles%\Inno Setup 7\ISCC.exe"
if not exist "%ISCC%" set "ISCC=%ProgramFiles%\Inno Setup 6\ISCC.exe"
if not exist "%ISCC%" (
  echo ISCC.exe not found. Install Inno Setup 6 or later.
  exit /b 1
)
if defined DOPPLER_SIGN_PFX goto signed
"%ISCC%" /DMyAppVersion=VERSION doppler-vpn.iss
exit /b %ERRORLEVEL%
:signed
rem Inno Setup runs the sign tool from its own output folder, so the script needs
rem an absolute path. The 8.3 short name avoids quoting problems with spaces.
for %%I in ("%~dp0sign.ps1") do set "SIGNPS=%%~sI"
"%ISCC%" /DSIGN=1 /Ssign="powershell -NoProfile -ExecutionPolicy Bypass -File %SIGNPS% $f" /DMyAppVersion=VERSION doppler-vpn.iss
exit /b %ERRORLEVEL%
BAT
sed -i "s/VERSION/$VERSION/g" "$STAGE/build-installer.bat"
sed -i 's/$/\r/' "$STAGE/build-installer.bat"

echo "staged $VERSION in $STAGE; run build-installer.bat on Windows"
