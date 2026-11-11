# Shared by build.sh, test.sh and dev.sh: build and check the page in frontend/ in Docker, so
# Node doesn't need to be installed. Source this file from the repo root.
#
#   node_docker [docker run options...] -- <command> [args...]   # run a command in frontend/
#   page_deps                         # install the page's packages, if the lockfile changed
#   page_build [--check]              # build the page into internal/server/web/dist, with
#                                     # the modules modules_list says (modules.sh);
#                                     # --check runs its type check and tests first

source scripts/docker.sh
source scripts/modules.sh

NODE_IMAGE="node:26-alpine"

# PAGE is where the build goes, and what the server embeds.
PAGE=internal/server/web/dist

node_docker() {
  local opts=() cmd=()
  split_docker_args node_docker "$@" || return

  mkdir -p .cache/npm .cache/node-modules frontend/node_modules

  # The packages live in .cache/node-modules, mounted over frontend/node_modules,
  # so they never mix with packages installed on the host for another OS.
  docker_as_me -w /src/frontend \
    -v "$PWD/.cache/node-modules":/src/frontend/node_modules \
    -e npm_config_cache=/src/.cache/npm \
    -e npm_config_update_notifier=false \
    ${opts[@]+"${opts[@]}"} \
    "$NODE_IMAGE" \
    "${cmd[@]}"
}

page_deps() {
  # npm ci only when the lockfile is newer than the last install.
  if [ ! .cache/node-modules/.package-lock.json -nt frontend/package-lock.json ]; then
    node_docker -- npm ci --no-audit --no-fund || return
  fi
}

page_build() {
  page_deps || return
  local steps="npm run --silent build"
  if [ "${1:-}" = --check ]; then
    steps="npm run --silent typecheck && npm test --silent && $steps"
  fi
  local mods
  mods="$(modules_list)" || return
  node_docker -e SPRINTDOWN_BUILD_MODULES="$mods" -- sh -c "$steps" || return
  if [ ! -f "$PAGE/index.html" ]; then
    echo "page_build: the build has no $PAGE/index.html, which the server embeds" >&2
    return 1
  fi
}
