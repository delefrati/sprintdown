#!/usr/bin/env bash
# Build sprintdown and (re)start `sprintdown serve` in the background, so the board
# always runs what was just built. Needs only Docker, like build.sh.
#
#   ./serve.sh                       # build, restart, print the URL
#   ./serve.sh --repo X --no-push    # any arguments go to sprintdown serve
#   ./serve.sh stop                  # stop the server it started
#
# With no --repo, it serves ../sprintdown-docs when that's checked out next to this repo.
# It only ever stops the server it started itself, from .cache/serve.pid. Its output
# is in .cache/serve.log, and the URL it prints, with the token, in .cache/serve.url.
set -euo pipefail

cd "$(dirname "$0")"
mkdir -p .cache
pidfile=.cache/serve.pid
log=.cache/serve.log
urlfile=.cache/serve.url

# ours prints the PID of the server this script started, if it's still running.
ours() {
  [ -f "$pidfile" ] || return 1
  local pid
  pid=$(cat "$pidfile")
  # Only if that PID is still a sprintdown serve, not a reused PID.
  case "$(ps -p "$pid" -o command= 2>/dev/null || true)" in
    *sprintdown*serve*) echo "$pid" ;;
    *) return 1 ;;
  esac
}

stop() {
  local pid
  if pid=$(ours); then
    kill "$pid"
    for _ in $(seq 50); do
      kill -0 "$pid" 2>/dev/null || break
      sleep 0.1
    done
    if kill -0 "$pid" 2>/dev/null; then
      echo "serve.sh: server $pid didn't stop" >&2
      return 1
    fi
    echo "stopped the server ($pid)"
  fi
  rm -f "$pidfile" "$urlfile"
}

if [ "${1:-}" = stop ]; then
  stop
  exit 0
fi

args=("$@")
has_repo=false
for a in ${args[@]+"${args[@]}"}; do
  case "$a" in --repo|--repo=*) has_repo=true ;; esac
done
if ! $has_repo && [ -f ../sprintdown-docs/sprintdown.yml ]; then
  args=(--repo ../sprintdown-docs ${args[@]+"${args[@]}"})
fi

./build.sh
stop

# Start it in its own session, so it outlives this terminal. The inner shell writes
# its own PID, then becomes the server, so the PID file names the server itself.
starter=(nohup)
command -v setsid >/dev/null && starter=(setsid nohup)
# The log has the URL with the token, which is kept across restarts: only the user may read it.
(umask 077 && : >"$log")
chmod 600 "$log"
"${starter[@]}" sh -c 'echo $$ >"$0"; exec ./bin/sprintdown serve "$@"' "$pidfile" \
  ${args[@]+"${args[@]}"} >"$log" 2>&1 </dev/null &

# Wait for the URL it prints, or for it to stop.
for _ in $(seq 150); do
  if line=$(grep -m1 '^Open http' "$log"); then
    grep -v '^Open http' "$log" || true
    echo
    echo "$line"
    # Just the URL, for dev.sh. The line goes on with a hint, such as (Ctrl+C to stop).
    read -r _ url _ <<<"$line"
    (umask 077 && echo "$url" >"$urlfile")
    exit 0
  fi
  if [ -s "$pidfile" ] && ! ours >/dev/null; then
    break
  fi
  sleep 0.2
done
echo "serve.sh: the server didn't start:" >&2
cat "$log" >&2
rm -f "$pidfile"
exit 1
