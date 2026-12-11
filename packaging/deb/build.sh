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

# Builds doppler-vpn_<version>_amd64.deb from already built binaries.
#
#   packaging/deb/build.sh <version> <doppler-vpnd> <doppler-vpn-gui> <outdir>
#
# doppler-vpnd is built with CGO_ENABLED=0. doppler-vpn-gui needs cgo and the
# system GL and X11 libraries, so it is built where those are installed.
set -eu
VERSION=$1
VPND=$2
GUI=$3
OUT=$4
HERE=$(cd "$(dirname "$0")/../.." && pwd)
STAGE=$(mktemp -d)
trap 'rm -rf "$STAGE"' EXIT

ROOT="$STAGE/doppler-vpn_${VERSION}_amd64"
install -d "$ROOT/DEBIAN" "$ROOT/usr/bin" "$ROOT/lib/systemd/system" \
  "$ROOT/usr/lib/sysusers.d" "$ROOT/usr/share/applications"
install -m 0755 "$VPND" "$ROOT/usr/bin/doppler-vpnd"
install -m 0755 "$GUI" "$ROOT/usr/bin/doppler-vpn-gui"
install -m 0644 "$HERE/packaging/systemd/doppler-vpnd.service" "$ROOT/lib/systemd/system/"
install -m 0644 "$HERE/packaging/sysusers/doppler-vpn.conf" "$ROOT/usr/lib/sysusers.d/"
install -m 0644 "$HERE/packaging/desktop/doppler-vpn.desktop" "$ROOT/usr/share/applications/"

cat > "$ROOT/DEBIAN/control" <<CONTROL
Package: doppler-vpn
Version: $VERSION
Section: net
Priority: optional
Architecture: amd64
Maintainer: Onnasoft <support@onnasoft.us>
Depends: iproute2, libgl1, libx11-6, libxcursor1, libxrandr2, libxinerama1, libxi6, libxxf86vm1, libxkbcommon0
Description: Linux client for the Doppler VPN
 Connects to a Doppler server over CONNECT-IP (RFC 9484) on HTTP/3 and sends
 the machine's IPv4 traffic through it. doppler-vpnd runs the network part as
 root; doppler-vpn-gui is the window that talks to it.
CONTROL

cat > "$ROOT/DEBIAN/postinst" <<'POST'
#!/bin/sh
set -e
systemd-sysusers /usr/lib/sysusers.d/doppler-vpn.conf 2>/dev/null || groupadd -r doppler-vpn 2>/dev/null || true
systemctl daemon-reload >/dev/null 2>&1 || true
systemctl enable --now doppler-vpnd.service >/dev/null 2>&1 || true
POST
cat > "$ROOT/DEBIAN/prerm" <<'PRE'
#!/bin/sh
set -e
if [ "$1" = remove ] || [ "$1" = deconfigure ]; then
  systemctl disable --now doppler-vpnd.service >/dev/null 2>&1 || true
fi
PRE
cat > "$ROOT/DEBIAN/postrm" <<'POSTRM'
#!/bin/sh
set -e
systemctl daemon-reload >/dev/null 2>&1 || true
POSTRM
chmod 0755 "$ROOT/DEBIAN/postinst" "$ROOT/DEBIAN/prerm" "$ROOT/DEBIAN/postrm"

mkdir -p "$OUT"
dpkg-deb --root-owner-group --build "$ROOT" "$OUT"
echo "built $OUT/doppler-vpn_${VERSION}_amd64.deb"
