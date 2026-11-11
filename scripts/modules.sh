# Shared by go-docker.sh and node-docker.sh: which modules a build has, so the
# binary and the page it embeds are built with the same ones. Source this file
# from the repo root.
#
#   all_modules           # every module in internal/modules
#   modules_list          # the modules to build in
#   module_tags <list>    # the Go build tags for a list

# all_modules is every module in internal/modules, comma-separated.
all_modules() {
  (cd internal/modules 2>/dev/null && ls -d */ 2>/dev/null | tr -d / | paste -sd, -)
}

# modules_list is the modules to build in, comma-separated (see the design's
# modules.md): SPRINTDOWN_BUILD_MODULES when it's set, empty for none, or else
# every module in internal/modules but the ones for sprintdown's own tests,
# whose names start with test-. It fails on a name internal/modules doesn't have.
modules_list() {
  local list name
  if [ "${SPRINTDOWN_BUILD_MODULES+set}" = set ]; then
    list="$SPRINTDOWN_BUILD_MODULES"
  else
    list="$(all_modules | tr ',' '\n' | sed '/^test-/d' | paste -sd, -)"
  fi
  for name in $(echo "$list" | tr ',' ' '); do
    if [ ! -d "internal/modules/$name" ]; then
      echo "SPRINTDOWN_BUILD_MODULES: no module $name in internal/modules" >&2
      return 1
    fi
  done
  echo "$list" | tr -d ' '
}

# module_tags is the Go build tags for a list of modules: mod_<name> each,
# with dashes as underscores.
module_tags() {
  echo "$1" | tr ',' '\n' | sed '/^$/d; s/-/_/g; s/^/mod_/' | paste -sd, -
}
