# Shared by go-docker.sh and node-docker.sh: docker run with the repo mounted at /src.
#
#   docker_as_me [docker run options...] <image> <command> [args...]
#
# It runs as the host user, so files it writes in the repo, such as bin/, dist/ and
# .cache/, aren't owned by root. HOME points somewhere writable, since that user has no
# home in the image.

docker_as_me() {
  docker run --rm \
    -u "$(id -u):$(id -g)" \
    -v "$PWD":/src \
    -e HOME=/tmp \
    "$@"
}
