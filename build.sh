#!/usr/bin/env bash
# Build a native sprintdown binary inside Docker, so neither Node nor Go needs to be
# installed. The page is built first, from frontend/, and embedded in the binary.
# Output: bin/sprintdown (bin/sprintdown.exe on Windows hosts).
#
# The binary and the page have every module in internal/modules but the ones for tests,
# whose names start with test-. SPRINTDOWN_BUILD_MODULES names the ones to build instead,
# comma-separated, or none when it's empty (see scripts/modules.sh):
#
#   SPRINTDOWN_BUILD_MODULES= ./build.sh            # no modules
#   SPRINTDOWN_BUILD_MODULES=test-echo ./build.sh   # only test-echo
#
# SPRINTDOWN_NO_PAGE_BUILD=1 skips the page build, as dev.sh does: the binary embeds the
# last build in internal/server/web/dist, or no page, and its API works either way.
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

if [ "${SPRINTDOWN_NO_PAGE_BUILD:-}" = 1 ]; then
  if [ -f "$PAGE/index.html" ]; then
    echo "build.sh: skipped the page build; the binary embeds the last one"
  else
    echo "build.sh: skipped the page build; the binary has no page, only the API"
  fi
else
  page_build
fi

mkdir -p bin
go_binary "$goos" "$goarch" "$version" "bin/sprintdown$ext"

mods="$(modules_list)"
echo "built bin/sprintdown$ext ($goos/$goarch, $version, modules: ${mods:-none})"
