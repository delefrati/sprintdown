# Shared by build.sh and test.sh: run a Go command in Docker, so Go doesn't need to
# be installed. Source this file from the repo root, then call go_docker.
#
#   go_docker [docker run options...] -- <command> [args...]
#   go_binary <goos> <goarch> <version> <output>   # build sprintdown for that platform,
#                                                  # with the modules modules_list says

source scripts/docker.sh
source scripts/modules.sh

GO_IMAGE="golang:1.27"

go_docker() {
  local opts=() cmd=()
  split_docker_args go_docker "$@" || return

  mkdir -p .cache/go-build .cache/go-mod

  docker_as_me -w /src \
    -e GOCACHE=/src/.cache/go-build \
    -e GOMODCACHE=/src/.cache/go-mod \
    ${opts[@]+"${opts[@]}"} \
    "$GO_IMAGE" \
    "${cmd[@]}"
}

go_binary() {
  local mods
  mods="$(modules_list)" || return
  go_docker -e GOOS="$1" -e GOARCH="$2" -e CGO_ENABLED=0 -- \
    go build -trimpath -tags "$(module_tags "$mods")" -ldflags "-s -w -X main.version=$3" -o "$4" ./cmd/sprintdown
}
