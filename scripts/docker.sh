# Shared by go-docker.sh and node-docker.sh: docker run with the repo mounted at /src.
#
#   docker_as_me [docker run options...] <image> <command> [args...]
#   split_docker_args <name> [docker run options...] -- <command> [args...]
#
# It runs as the host user, so files it writes in the repo, such as bin/, dist/ and
# .cache/, aren't owned by root. HOME points somewhere writable, since that user has no
# home in the image.

# split_docker_args splits a wrapper's arguments at --: the docker options go in
# the caller's opts array and the command in its cmd array. name is the
# wrapper's, for the usage message.
split_docker_args() {
  local name=$1
  shift
  while [ $# -gt 0 ] && [ "$1" != "--" ]; do
    opts+=("$1")
    shift
  done
  if [ "${1:-}" != "--" ] || [ $# -lt 2 ]; then
    echo "$name: usage: $name [docker options...] -- <command> [args...]" >&2
    return 2
  fi
  shift
  cmd=("$@")
}

docker_as_me() {
  docker run --rm \
    -u "$(id -u):$(id -g)" \
    -v "$PWD":/src \
    -e HOME=/tmp \
    "$@"
}
