#!/usr/bin/env bash
# Run the tests inside Docker, so neither Node nor Go needs to be installed.
#
#   ./test.sh                               # the page's checks and build, then go test ./...,
#                                           # with every module and with none
#   ./test.sh -run TestX -v ./internal/...  # the page's build, then go test with these
#   SPRINTDOWN_BUILD_MODULES=test-echo ./test.sh -run TestX ./cmd/...   # with these modules
#
# With arguments, name the packages too: go test on its own only tests the repo
# root, which has no Go files.
set -euo pipefail

cd "$(dirname "$0")"
source scripts/go-docker.sh
source scripts/node-docker.sh

# With no arguments: the page's type check, tests and build, then all the Go tests,
# twice: with every module in internal/modules, the ones for tests too, and with
# none. Modules don't import each other, so each one is tested in and out of the
# build (see the design's modules.md). The run with none comes last, so the page
# it leaves in internal/server/web/dist matches a go build with no tags. With
# arguments: the build and go test with them, with the modules build.sh would
# build, or the ones SPRINTDOWN_BUILD_MODULES names.
if [ $# -eq 0 ]; then
  runs=("$(all_modules)" "")
  check=--check
  set -- ./...
else
  runs=("$(modules_list)")
  check=
fi

# Some tests also run against sprintdown-docs when it's checked out next to this
# repo. Mount it read-only and tell them where it is.
docs=()
if [ -f ../sprintdown-docs/sprintdown.yml ]; then
  docs=(-v "$(cd ../sprintdown-docs && pwd)":/sprintdown-docs:ro -e SPRINTDOWN_DOCS=/sprintdown-docs)
fi

for mods in "${runs[@]}"; do
  echo "test.sh: modules: ${mods:-none}"
  SPRINTDOWN_BUILD_MODULES="$mods" page_build $check
  go_docker ${docs[@]+"${docs[@]}"} -- go test -tags "$(module_tags "$mods")" "$@"
done
