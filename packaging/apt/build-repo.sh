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

# Builds a signed apt repository (suite stable, component main, amd64) from a
# directory of .deb files:
#
#   packaging/apt/build-repo.sh <debs-dir> <repo-dir>
#
# Every .deb in <debs-dir> is listed in the index, so several versions of a
# package stay available. The packages go in <repo-dir>/pool, and the indexes in
# <repo-dir>/dists/stable. The release is signed with the default GPG key of
# GNUPGHOME: InRelease (clearsigned) and Release.gpg.
#
# <repo-dir> must already hold the public key (onnasoft-archive-keyring.gpg);
# only pool/ and dists/ are rebuilt.
set -eu

[ $# -eq 2 ] || { echo "usage: $0 <debs-dir> <repo-dir>" >&2; exit 1; }
debs=$1
repo=$2
[ -d "$debs" ] || { echo "no such directory: $debs" >&2; exit 1; }

rm -rf "$repo/pool" "$repo/dists"
mkdir -p "$repo/pool/main"

for deb in "$debs"/*.deb; do
  [ -e "$deb" ] || { echo "no .deb files in $debs" >&2; exit 1; }
  name=$(dpkg-deb -f "$deb" Package)
  dir="$repo/pool/main/$(printf '%s' "$name" | cut -c1)/$name"
  mkdir -p "$dir"
  if [ ! -e "$dir/$(basename "$deb")" ]; then
    cp "$deb" "$dir/"
  fi
done

cd "$repo"
dist=dists/stable
mkdir -p "$dist/main/binary-amd64"

# Packages lists every .deb under pool/, so all versions are included.
apt-ftparchive --arch amd64 packages pool > "$dist/main/binary-amd64/Packages"
gzip -9 -n -c "$dist/main/binary-amd64/Packages" > "$dist/main/binary-amd64/Packages.gz"

# Release is written outside dists/ first, so it is not hashed into itself.
apt-ftparchive \
  -o APT::FTPArchive::Release::Origin=OnnaSoft \
  -o APT::FTPArchive::Release::Label=OnnaSoft \
  -o APT::FTPArchive::Release::Suite=stable \
  -o APT::FTPArchive::Release::Codename=stable \
  -o APT::FTPArchive::Release::Architectures=amd64 \
  -o APT::FTPArchive::Release::Components=main \
  -o APT::FTPArchive::Release::Description="OnnaSoft packages" \
  release "$dist" > Release.tmp
mv Release.tmp "$dist/Release"

gpg --batch --yes --clearsign -o "$dist/InRelease" "$dist/Release"
gpg --batch --yes -abs -o "$dist/Release.gpg" "$dist/Release"

echo "repository in $repo:"
find pool dists -type f | sort
