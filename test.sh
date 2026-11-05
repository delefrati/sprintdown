#!/usr/bin/env bash
# Run the Go tests inside Docker, so Go doesn't need to be installed.
#
#   ./test.sh                               # go test ./...
#   ./test.sh -run TestX -v ./internal/...  # any arguments go to go test
#
# With arguments, name the packages too: go test on its own only tests the repo
# root, which has no Go files.
set -euo pipefail

cd "$(dirname "$0")"
source scripts/go-docker.sh

[ $# -eq 0 ] && set -- ./...

# Some tests also run against sprintdown-docs when it's checked out next to this
# repo. Mount it read-only and tell them where it is.
docs=()
if [ -f ../sprintdown-docs/.board.yml ]; then
  docs=(-v "$(cd ../sprintdown-docs && pwd)":/sprintdown-docs:ro -e SPRINTDOWN_DOCS=/sprintdown-docs)
fi

go_docker ${docs[@]+"${docs[@]}"} -- go test "$@"
