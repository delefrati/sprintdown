#!/usr/bin/env bash
# Build a native sprintdown binary inside Docker, so Go doesn't need to be installed.
# Output: bin/sprintdown (bin/sprintdown.exe on Windows hosts).
set -euo pipefail

GO_IMAGE="golang:1.27"
cd "$(dirname "$0")"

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

mkdir -p bin .cache/go-build .cache/go-mod

# Run as the host user so files in bin/ and .cache/ aren't owned by root.
docker run --rm \
  -u "$(id -u):$(id -g)" \
  -v "$PWD":/src -w /src \
  -e GOCACHE=/src/.cache/go-build \
  -e GOMODCACHE=/src/.cache/go-mod \
  -e GOOS="$goos" -e GOARCH="$goarch" -e CGO_ENABLED=0 \
  "$GO_IMAGE" \
  go build -trimpath -ldflags "-s -w -X main.version=$version" \
    -o "bin/sprintdown$ext" ./cmd/sprintdown

echo "built bin/sprintdown$ext ($goos/$goarch, $version)"
