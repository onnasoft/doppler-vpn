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

# Installs doppler-vpn from the public repository into a clean Ubuntu, the way a
# user does, and prints the installed version. Needs Docker.
#
#   packaging/apt/smoke-install.sh [image]
#
# The release workflow runs it after publishing a tag; it fails if the package
# cannot be installed or does not come from the signed repository.
set -eu

image=${1:-ubuntu:24.04}

docker run --rm "$image" bash -c '
  set -eu
  export DEBIAN_FRONTEND=noninteractive
  apt-get update -qq >/dev/null
  apt-get install -y -qq ca-certificates curl >/dev/null
  install -d -m 0755 /etc/apt/keyrings
  curl -fsSL -o /etc/apt/keyrings/onnasoft-archive-keyring.gpg \
    https://packages.onnasoft.us/onnasoft-archive-keyring.gpg
  echo "deb [arch=amd64 signed-by=/etc/apt/keyrings/onnasoft-archive-keyring.gpg] https://packages.onnasoft.us stable main" \
    > /etc/apt/sources.list.d/onnasoft.list
  apt-get update -qq
  apt-get install -y -qq --no-install-recommends doppler-vpn >/dev/null
  dpkg -s doppler-vpn | grep "^Version:"
  test -x /usr/bin/doppler-vpn-gui
'
