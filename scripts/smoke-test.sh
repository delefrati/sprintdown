#!/usr/bin/env bash
# Run a release binary on the platform it's for: its version, check on a good and on a
# bad repo, serve with its page and API, stop, and serve --background. It uses a temp
# folder for everything, so it leaves a board or token on this machine alone.
#
#   scripts/smoke-test.sh <binary> <version>
set -euo pipefail

bin="$(cd "$(dirname "$1")" && pwd)/$(basename "$1")"
want="$2"
port="${SMOKE_PORT:-28787}"
chmod +x "$bin"

tmp="$(mktemp -d)"
pid=""
background=""
cleanup() {
  [ -n "$pid" ] && kill "$pid" 2>/dev/null || true
  [ -n "$pid" ] && wait "$pid" 2>/dev/null || true
  [ -n "$background" ] && "$bin" stop --repo "$repo" --port "$port" >/dev/null 2>&1 || true
  rm -rf "$tmp" || true
}
trap cleanup EXIT
export HOME="$tmp/home" XDG_CACHE_HOME="$tmp/cache" LOCALAPPDATA="$tmp/cache"
mkdir -p "$HOME" "$tmp/cache"

fail() {
  echo "smoke-test: $1" >&2
  [ -f "$tmp/serve.log" ] && cat "$tmp/serve.log" >&2
  exit 1
}

got="$("$bin" version | tr -d '\r')"
[ "$got" = "$want" ] || fail "version says \"$got\", want \"$want\""

repo="$tmp/repo"
mkdir -p "$repo/tickets"
cat >"$repo/tickets/sprints.yml" <<'YAML'
- number: 1
  start: 2026-01-01
  end: 2026-01-14
  state: active
  goal: Smoke test
YAML
cat >"$repo/tickets/SPD-1.md" <<'YAML'
---
id: SPD-1
title: "A smoke test"
status: todo
sprint: 1
---
YAML

"$bin" check --repo "$repo" || fail "check failed on a good repo"
cp "$repo/tickets/SPD-1.md" "$tmp/good.md"
printf -- '---\nid: SPD-1\ntitle: "A smoke test"\nstatus: nope\nsprint: 1\n---\n' >"$repo/tickets/SPD-1.md"
rc=0
"$bin" check --repo "$repo" >/dev/null || rc=$?
[ "$rc" -eq 1 ] || fail "check exited $rc on a bad repo, want 1"
cp "$tmp/good.md" "$repo/tickets/SPD-1.md"

"$bin" serve --repo "$repo" --port "$port" >"$tmp/serve.log" 2>&1 &
pid=$!
token=""
for _ in $(seq 1 30); do
  token="$(sed -n 's/.*?token=\([^ ]*\).*/\1/p' "$tmp/serve.log" | tr -d '\r' | head -1)"
  [ -n "$token" ] && curl -fsS -o /dev/null "http://127.0.0.1:$port/" 2>/dev/null && break
  kill -0 "$pid" 2>/dev/null || fail "serve stopped"
  sleep 1
done
[ -n "$token" ] || fail "serve printed no URL"

curl -fsS "http://127.0.0.1:$port/" | grep -q 'id="app"' || fail "the page isn't in the binary"
curl -fsS -H "X-Sprintdown-Token: $token" "http://127.0.0.1:$port/api/board" | grep -q 'SPD-1' ||
  fail "the board doesn't list the ticket"
code="$(curl -s -o /dev/null -w '%{http_code}' "http://127.0.0.1:$port/api/board")"
[ "$code" = 401 ] || fail "the API answered $code with no token, want 401"

"$bin" stop --repo "$repo" --port "$port" >/dev/null || fail "stop failed on a running serve"
wait "$pid" 2>/dev/null || true
pid=""

# It's up once the starting command has ended, with nothing left holding it.
out="$("$bin" serve --background --repo "$repo" --port "$port" 2>&1)" || fail "serve --background failed: $out"
background=1
token="$(printf '%s\n' "$out" | sed -n 's/.*?token=\([^ ]*\).*/\1/p' | tr -d '\r' | head -1)"
[ -n "$token" ] || fail "serve --background printed no URL: $out"
curl -fsS "http://127.0.0.1:$port/" | grep -q 'id="app"' || fail "the background board doesn't answer"
curl -fsS -H "X-Sprintdown-Token: $token" "http://127.0.0.1:$port/api/board" | grep -q 'SPD-1' ||
  fail "the background board doesn't list the ticket"
"$bin" stop --repo "$repo" --port "$port" >/dev/null || fail "stop failed on a background serve"
background=""
if curl -s -o /dev/null --max-time 5 "http://127.0.0.1:$port/"; then
  fail "the board still answers after stop"
fi

echo "smoke-test: ok: $want on $(uname -s)/$(uname -m)"
