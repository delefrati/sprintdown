#!/usr/bin/env bash
# Fail if a word on the forbidden list shows up in this repo: in a file, a file's
# name, or anywhere in the history, as a change, a commit message or an author.
# Words match in any case, inside longer words too.
#
# The list is never committed. It comes from $FORBIDDEN_WORDS, as CI gets it from a
# secret, or else from .forbidden-words, which git ignores. One word or phrase on a
# line. Blank lines and lines starting with # are skipped.
#
# It never prints a word: only where it was found. Exits 0 when clean, 1 when a word
# was found, and 2 when it can't check, such as with no list.
#
# Keep the copy in sprintdown-docs the same as this one. A test checks that.
set -euo pipefail

cd "$(git rev-parse --show-toplevel)"
export LC_ALL=C.UTF-8 # so case doesn't matter beyond ASCII

list="$(mktemp)"
trap 'rm -f "$list"' EXIT
if [ -n "${FORBIDDEN_WORDS:-}" ]; then
  printf '%s\n' "$FORBIDDEN_WORDS"
elif [ -f .forbidden-words ]; then
  cat .forbidden-words
fi | sed -E 's/\r$//; s/^[[:space:]]+//; s/[[:space:]]+$//; /^(#|$)/d' >"$list"
if [ ! -s "$list" ]; then
  echo "check-words: there's no list to check, so nothing was checked. Set FORBIDDEN_WORDS, or list the words in .forbidden-words." >&2
  exit 2
fi

# A word in a file's name would show when the name is printed, so GitHub is told to
# hide them from the job's log too. That's only a second line of defence: names with
# a word in them aren't printed.
if [ -n "${GITHUB_ACTIONS:-}" ]; then
  while IFS= read -r word; do
    echo "::add-mask::$word"
    echo "::add-mask::${word,,}"
    echo "::add-mask::${word^^}"
  done <"$list"
fi

has_word() { grep -a -i -F -f "$list" >/dev/null; }

found=0
say() {
  echo "check-words: $1"
  found=1
}

# name prints a file's name, or only its place in the list if the name has a word.
name() {
  if printf '%s\n' "$1" | has_word; then
    printf 'file %s in `git ls-files`' "$2"
  else
    printf '%s' "$1"
  fi
}

names="$(mktemp)"
trap 'rm -f "$list" "$names"' EXIT
git -c core.quotepath=off ls-files --cached --others --exclude-standard >"$names"

n=0
while IFS= read -r file; do
  n=$((n + 1))
  if printf '%s\n' "$file" | has_word; then
    say "a forbidden word is in the name of file $n in \`git ls-files\`"
  fi
done <"$names"

rc=0
matches="$(git -c core.quotepath=off grep -l -i -F -f "$list" --untracked)" || rc=$?
if [ "$rc" -gt 1 ]; then
  echo "check-words: git grep failed" >&2
  exit 2
fi
if [ -n "$matches" ]; then
  while IFS= read -r file; do
    place="$(grep -n -x -F -- "$file" "$names" | cut -d: -f1 | head -1)"
    say "a forbidden word is in $(name "$file" "$place")"
  done <<<"$matches"
fi

# Each commit's author, committer, message and changes. The hashes are left out, on
# the commit line and the index lines, as a short word could match one by chance.
commits=0
if git rev-parse -q --verify HEAD >/dev/null; then
  while IFS= read -r commit; do
    commits=$((commits + 1))
    if git show -m -U0 --no-color --no-ext-diff --format='%an <%ae>%n%cn <%ce>%n%B' "$commit" |
      grep -a -v -E '^index [0-9a-f,]+\.\.[0-9a-f]+' | has_word; then
      say "a forbidden word is in commit $commit"
    fi
  done < <(git rev-list HEAD)
fi

if [ "$found" -ne 0 ]; then
  echo "check-words: found. The history counts too: removing a word in a new commit doesn't clear it from older ones." >&2
  exit 1
fi
echo "check-words: ok: $n files and $commits commits"
