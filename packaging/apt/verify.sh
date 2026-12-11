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

# Checks the public apt repository the way a client sees it: the Release file
# is signed by the repository key, and the Packages.gz it lists is the one
# served (same SHA256). If a version is given, the index must list it.
#
#   packaging/apt/verify.sh https://packages.onnasoft.us [version]
#
# Exits 0 when everything matches, 1 otherwise. The release workflow runs it
# after the upload and again until it passes, because the CDN can serve an old
# copy for a while.
set -eu

base=${1:?usage: verify.sh <base-url> [version]}
version=${2:-}

work=$(mktemp -d)
trap 'rm -rf "$work"' EXIT

curl -fsS --max-time 60 -o "$work/Release" "$base/dists/stable/Release"
curl -fsS --max-time 60 -o "$work/Release.gpg" "$base/dists/stable/Release.gpg"
curl -fsS --max-time 60 -o "$work/keyring.gpg" "$base/onnasoft-archive-keyring.gpg"

# A private keyring and home directory, so nothing is read from or written to
# the caller's GnuPG setup.
gpg --homedir "$work" --batch --no-default-keyring --keyring "$work/keyring.gpg" \
  --verify "$work/Release.gpg" "$work/Release" 2>/dev/null ||
  { echo "verify: Release signature does not check out" >&2; exit 1; }

# The SHA256 section of Release lists "hash size path" for each index file.
want=$(awk '
  /^SHA256:/ { inside = 1; next }
  /^[^ ]/    { inside = 0 }
  inside && $3 == "main/binary-amd64/Packages.gz" { print $1; exit }
' "$work/Release")
[ -n "$want" ] || { echo "verify: Release does not list main/binary-amd64/Packages.gz" >&2; exit 1; }

curl -fsS --max-time 60 -o "$work/Packages.gz" "$base/dists/stable/main/binary-amd64/Packages.gz"
got=$(sha256sum "$work/Packages.gz" | cut -d' ' -f1)
if [ "$got" != "$want" ]; then
  echo "verify: served Packages.gz is $got, the signed Release says $want" >&2
  exit 1
fi

if [ -n "$version" ]; then
  gzip -dc "$work/Packages.gz" | grep -qx "Version: $version" ||
    { echo "verify: the index does not list version $version" >&2; exit 1; }
fi

echo "verify: repository OK${version:+, lists $version}"
