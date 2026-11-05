#!/usr/bin/env bash
# Build a native sprintdown binary inside Docker, so neither Node nor Go needs to be
# installed. The page is built first, from frontend/, and embedded in the binary.
# Output: bin/sprintdown (bin/sprintdown.exe on Windows hosts).
set -euo pipefail

cd "$(dirname "$0")"
source scripts/go-docker.sh
source scripts/node-docker.sh

case "$(uname -s)" in
  Linux)                goos=linux ;;
  Darwin)               goos=darwin ;;
  MINGW*|MSYS*|CYGWIN*) goos=windows ;;
  *) echo "unsupported OS: $(uname -s)" >&2; exit 1 ;;
esac

case "$(uname -m)" in
  x86_64|amd64)  goarch=amd64 ;;
  arm64|aarch64) goarch=arm64 ;;
  *) echo "unsupported CPU: $(uname -m)" >&2; exit 1 ;;
esac

ext=""
[ "$goos" = windows ] && ext=".exe"

version="$(git describe --tags --always --dirty 2>/dev/null || echo dev)"

page_build

mkdir -p bin
go_docker -e GOOS="$goos" -e GOARCH="$goarch" -e CGO_ENABLED=0 -- \
  go build -trimpath -ldflags "-s -w -X main.version=$version" \
    -o "bin/sprintdown$ext" ./cmd/sprintdown

echo "built bin/sprintdown$ext ($goos/$goarch, $version)"
