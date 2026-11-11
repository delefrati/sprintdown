#!/usr/bin/env bash
# The dev loop: the page's Vite dev server with hot reload, next to sprintdown serve.
# Needs only Docker, like build.sh.
#
#   ./dev.sh                         # (re)start serve as serve.sh does, without the
#                                    # page's production build, then the dev server
#   ./dev.sh --repo X --no-push      # any arguments go to serve.sh, so to sprintdown serve
#   SPRINTDOWN_DEV_PORT=5174 ./dev.sh
#   SPRINTDOWN_BUILD_MODULES=test-echo ./dev.sh   # with these modules, as build.sh takes it
#   ./dev.sh stop                    # stop serve, as ./serve.sh stop does
#
# serve runs on this machine, as serve.sh starts it, since it needs your own git and its
# credentials. The dev server runs in the node image, in the foreground, and forwards
# /api to serve (see frontend/devproxy.ts). Ctrl-C stops the dev server; serve keeps
# running, as after serve.sh. A change to the Go code needs ./serve.sh again, with the
# same arguments; the dev server keeps working across it, since the port and the token
# stay.
#
# The dev page is Vite's, from frontend/src, so serve's binary skips the page's production
# build: it embeds the last one, if any. Run ./serve.sh to check a change on serve's own
# page, which has the real CSP.
set -euo pipefail

cd "$(dirname "$0")"
source scripts/node-docker.sh

if [ "${1:-}" = stop ]; then
  exec ./serve.sh stop
fi

port="${SPRINTDOWN_DEV_PORT:-5173}"

# The dev page has the same modules as serve's binary (see scripts/modules.sh).
mods="$(modules_list)"

# The dev server needs the page's packages, which page_build would otherwise install.
page_deps
SPRINTDOWN_NO_PAGE_BUILD=1 ./serve.sh "$@"

# serve's URL, which serve.sh keeps, as http://127.0.0.1:<port>/?token=...: the dev
# server gets only the address, and the page the token.
url="$(cat .cache/serve.url)"
api="${url%%/\?*}"
query="${url#*\?}"

# The container shares this machine's network, so the dev server can reach serve on
# 127.0.0.1, and the browser can reach the dev server there. With a terminal, -it lets
# Ctrl-C reach it; --init makes it stop on that.
tty=()
[ -t 0 ] && [ -t 1 ] && tty=(-it)

echo
echo "Dev page, with hot reload (Ctrl-C stops it; serve keeps running):"
echo "Open http://127.0.0.1:$port/?$query"
echo
node_docker --init --network host -e SPRINTDOWN_API="$api" -e SPRINTDOWN_BUILD_MODULES="$mods" ${tty[@]+"${tty[@]}"} -- \
  npm run --silent dev -- --host 127.0.0.1 --port "$port" --strictPort --clearScreen false
