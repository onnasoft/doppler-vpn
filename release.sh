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

# Publishes a new doppler-vpn release. It tags the current commit and pushes the
# tag; the release workflow (.github/workflows/release.yml) then builds the .deb,
# signs the apt repository and uploads it to packages.onnasoft.us.
#
#   ./release.sh                    # next patch version (v0.1.0 -> v0.1.1)
#   ./release.sh v0.2.0             # explicit version
#   ./release.sh v0.2.0 --dry-run   # run every check, create nothing
#   ./release.sh v0.2.0 --yes       # no confirmation prompt
#
# Checks before tagging: the version format, branch main, a clean working tree,
# HEAD equal to origin/main, the tag not existing yet, and go test passing.
set -eu

fail() {
  echo "error: $*" >&2
  exit 1
}

usage() {
  echo "usage: $0 [vX.Y.Z] [--yes] [--dry-run]" >&2
  exit 1
}

version=""
confirm=yes
dry_run=no
for arg in "$@"; do
  case "$arg" in
    --yes) confirm=no ;;
    --dry-run) dry_run=yes ;;
    v*) [ -z "$version" ] || usage; version="$arg" ;;
    *) usage ;;
  esac
done

cd "$(dirname "$0")"
git rev-parse --is-inside-work-tree >/dev/null 2>&1 || fail "not a git repository"

if [ -z "$version" ]; then
  latest=$(git tag -l 'v[0-9]*' | grep -E '^v[0-9]+\.[0-9]+\.[0-9]+$' | sort -V | tail -n 1 || true)
  if [ -z "$latest" ]; then
    version=v0.1.0
  else
    major=${latest%%.*}
    rest=${latest#*.}
    minor=${rest%%.*}
    patch=${rest#*.}
    version="$major.$minor.$((patch + 1))"
  fi
  echo "No version given; latest is ${latest:-none}, using $version."
fi

echo "$version" | grep -Eq '^v[0-9]+\.[0-9]+\.[0-9]+(-[0-9A-Za-z.]+)?$' ||
  fail "version must look like v1.2.3 (a suffix such as -rc1 is allowed)"

branch=$(git rev-parse --abbrev-ref HEAD)
[ "$branch" = main ] || fail "release from main (current branch: $branch)"

# Untracked files are not part of the commit that gets tagged, so they are ignored.
[ -z "$(git status --porcelain --untracked-files=no)" ] || fail "working tree has uncommitted changes; commit them first"

echo "Fetching origin..."
git fetch --quiet origin
[ "$(git rev-parse HEAD)" = "$(git rev-parse origin/main)" ] ||
  fail "HEAD is not origin/main; push or pull first"

git rev-parse -q --verify "refs/tags/$version" >/dev/null && fail "tag $version already exists locally"
if git ls-remote --tags origin "refs/tags/$version" | grep -q .; then
  fail "tag $version already exists on origin"
fi

# The GUI needs the X11 and Wayland headers. The release workflow installs them
# and builds it; here only the packages that do not need cgo are tested.
echo "Running tests..."
go test -race -count=1 ./internal/... ./cmd/doppler-vpnd/ ./cmd/doppler-vpn/

commit=$(git rev-parse --short HEAD)
echo
echo "Release $version from main at $commit"
git log --oneline -1
echo

if [ "$dry_run" = yes ]; then
  echo "Dry run: all checks passed, no tag created."
  exit 0
fi

if [ "$confirm" = yes ]; then
  printf 'Create and push tag %s? [y/N] ' "$version"
  read -r reply
  case "$reply" in
    y | Y | yes | YES) ;;
    *) echo "Cancelled."; exit 1 ;;
  esac
fi

git tag -a "$version" -m "Release $version"
git push origin "$version"

echo
echo "Tag $version pushed. The release workflow will publish it:"
echo "  https://github.com/onnasoft/doppler-vpn/actions"
