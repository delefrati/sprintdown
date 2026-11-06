#!/usr/bin/env bash
# Build every release binary inside Docker, so neither Node nor Go needs to be installed.
# The page is built once, and embedded in each of them.
#
#   ./release.sh v0.1.0
#
# Output: dist/sprintdown-v0.1.0-<os>-<arch>, with .exe on Windows, and dist/SHA256SUMS.
set -euo pipefail

cd "$(dirname "$0")"
source scripts/go-docker.sh
source scripts/node-docker.sh

version="${1:-}"
if ! [[ "$version" =~ ^v[0-9A-Za-z.+-]+$ ]]; then
  echo "usage: ./release.sh <version>, such as v0.1.0" >&2
  exit 2
fi

rm -rf dist
mkdir dist
page_build

for target in linux/amd64 linux/arm64 darwin/amd64 darwin/arm64 windows/amd64 windows/arm64; do
  goos="${target%/*}"
  goarch="${target#*/}"
  ext=""
  [ "$goos" = windows ] && ext=".exe"
  go_binary "$goos" "$goarch" "$version" "dist/sprintdown-$version-$goos-$goarch$ext"
done

go_docker -- sh -c 'cd dist && sha256sum sprintdown-* > SHA256SUMS'
ls -l dist
