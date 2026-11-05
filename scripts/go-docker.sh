# Shared by build.sh and test.sh: run a Go command in Docker, so Go doesn't need to
# be installed. Source this file from the repo root, then call go_docker.
#
#   go_docker [docker run options...] -- <command> [args...]

GO_IMAGE="golang:1.27"

go_docker() {
  local opts=()
  while [ $# -gt 0 ] && [ "$1" != "--" ]; do
    opts+=("$1")
    shift
  done
  if [ "${1:-}" != "--" ] || [ $# -lt 2 ]; then
    echo "go_docker: usage: go_docker [docker options...] -- <command> [args...]" >&2
    return 2
  fi
  shift

  mkdir -p .cache/go-build .cache/go-mod

  # Run as the host user so files in bin/ and .cache/ aren't owned by root.
  # HOME points somewhere writable, since that user has no home in the image.
  docker run --rm \
    -u "$(id -u):$(id -g)" \
    -v "$PWD":/src -w /src \
    -e HOME=/tmp \
    -e GOCACHE=/src/.cache/go-build \
    -e GOMODCACHE=/src/.cache/go-mod \
    ${opts[@]+"${opts[@]}"} \
    "$GO_IMAGE" \
    "$@"
}
