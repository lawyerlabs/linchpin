#!/usr/bin/env bash
set -euo pipefail

fail() {
  echo "ERROR: $*" >&2
  exit 1
}

repo_root="$(git rev-parse --show-toplevel 2>/dev/null)" || fail "not inside a git repository"
cd "$repo_root"

if [ "$#" -gt 2 ]; then
  fail "usage: $0 [ref] | [base-ref head-ref]"
fi

if [ "$#" -eq 2 ]; then
  range="$1..$2"
  git rev-parse --verify "$1^{commit}" >/dev/null 2>&1 || fail "invalid base ref: $1"
  git rev-parse --verify "$2^{commit}" >/dev/null 2>&1 || fail "invalid head ref: $2"
else
  range="${1:-HEAD}"
fi
blocked_pattern='Claude|claude|anthropic|claude-code'

shortlog="$(git shortlog -sne "$range")"
if printf '%s\n' "$shortlog" | grep -E "$blocked_pattern" >/dev/null; then
  printf '%s\n' "$shortlog" >&2
  fail "contributor list still contains blocked generated identities"
fi

raw_identities="$(git log --no-use-mailmap "$range" --format='%aN <%aE>%n%cN <%cE>' | sort -u)"
if printf '%s\n' "$raw_identities" | grep -E "$blocked_pattern" >/dev/null; then
  printf '%s\n' "$raw_identities" >&2
  fail "raw author or committer identities still contain blocked generated identities"
fi

# Documented exception (MAINTAINING.md): the Registry V2 commit's AI co-author trailer is
# grandfathered on its original (c746a17f) and current (77e4917b) hashes only.
known_exception_commits=(
  c746a17fc6a55b40bf4b76fed2a7415f4d233a8f
  77e4917b27b0c5f2367b6a31c4ecab1c709d2fb0
)
known_exception_trailer='co-authored-by: claude sonnet 4.6 <noreply@anthropic.com>'
message_pattern='Co-authored-by:.*(Claude|anthropic|claude-code)|Generated with \[Claude Code\]'

message_matches=""
while read -r sha subject; do
  body="$(git log -1 --format=%B "$sha")"
  for exception in "${known_exception_commits[@]}"; do
    if [ "$sha" = "$exception" ]; then
      body="$(printf '%s\n' "$body" | grep -v -x -i -F "$known_exception_trailer" || true)"
    fi
  done
  if printf '%s\n' "$body" | grep -E -i "$message_pattern" >/dev/null; then
    message_matches+="${sha:0:7} $subject"$'\n'
  fi
done < <(git log "$range" --format='%H %s' --extended-regexp --regexp-ignore-case --grep="$message_pattern")
message_matches="${message_matches%$'\n'}"
if [ -n "$message_matches" ]; then
  printf '%s\n' "$message_matches" >&2
  fail "commit messages still contain blocked generated attribution trailers"
fi

echo "Contributor attribution OK"
printf '%s\n' "$shortlog"
