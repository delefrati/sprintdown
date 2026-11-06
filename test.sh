#!/usr/bin/env bash
# Run the tests inside Docker, so neither Node nor Go needs to be installed.
#
#   ./test.sh                               # the page's checks and build, then go test ./...
#   ./test.sh -run TestX -v ./internal/...  # the page's build, then go test with these
#
# With arguments, name the packages too: go test on its own only tests the repo
# root, which has no Go files.
set -euo pipefail

cd "$(dirname "$0")"
source scripts/go-docker.sh
source scripts/node-docker.sh

# With no arguments: the page's type check and tests, then the build the Go tests
# check, then all the Go tests. With arguments, only the build, then go test with them.
if [ $# -eq 0 ]; then
  page_build --check
  set -- ./...
else
  page_build
fi

# Some tests also run against sprintdown-docs when it's checked out next to this
# repo. Mount it read-only and tell them where it is.
docs=()
if [ -f ../sprintdown-docs/sprintdown.yml ]; then
  docs=(-v "$(cd ../sprintdown-docs && pwd)":/sprintdown-docs:ro -e SPRINTDOWN_DOCS=/sprintdown-docs)
fi

go_docker ${docs[@]+"${docs[@]}"} -- go test "$@"
