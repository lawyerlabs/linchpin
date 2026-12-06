#!/usr/bin/env bash
# Fail when terms from the upstream Estonian product reappear (#169, #170).
#
# 1. Estonian terms anywhere outside history documents and the regression tests that prove the
#    Estonian features are gone.
# 2. "VAT" in user-facing text: UI messages, frontend source, and Go string literals. Canadian
#    text says GST/HST, tax, or Business Number. Lowercase API identifiers such as `vat_rate`
#    stay until the rename in #173, and code comments are not user-facing.
#
# Run from anywhere in the repository.
set -euo pipefail
cd "$(git rev-parse --show-toplevel)"

failed=0

# check <title> <grep -E pattern> <case: i|s> <allowed lines, newline-separated `path:fixed text`> -- <pathspecs...>
check() {
  local title="$1" pattern="$2" case_flag="$3" allowed="$4"
  shift 5
  local flags=(-nIE)
  [ "$case_flag" = i ] && flags+=(-i)

  local unexpected="" line entry
  while IFS= read -r line; do
    [ -n "$line" ] || continue
    # Comment lines are not user-facing.
    [[ "$line" =~ ^[^:]+:[0-9]+:[[:space:]]*(//|/\*|\*|<!--) ]] && continue
    while IFS= read -r entry; do
      [ -n "$entry" ] || continue
      if [[ "$line" == "${entry%%:*}:"* && "$line" == *"${entry#*:}"* ]]; then
        continue 2
      fi
    done <<<"$allowed"
    unexpected+="$line"$'\n'
  done < <(git grep --untracked "${flags[@]}" "$pattern" -- "$@" || true)

  if [ -n "$unexpected" ]; then
    echo "$title (allowlist: scripts/check-jurisdiction-terms.sh):" >&2
    printf '%s' "$unexpected" >&2
    failed=1
  fi
}

check "Estonian terms" '\b(estonia|tallinn|emta|kmkr|konto|deebet)\b' i \
  'frontend/e2e/smoke/accountant-flow.spec.ts:test("Estonian payroll and filing routes return 404"
frontend/src/tests/utils/formatting.test.ts:it('"'"'starts at Ontario HST, not at the Estonian 22%'"'"'' \
  -- . \
  ':!migrations' ':!frontend/src/lib/paraglide' ':!docs/releases' ':!docs/adr-*' ':!docs/plans' \
  ':!MAINTAINING.md' ':!docs/CURRENT_PRODUCT_LIMITS.md' ':!docs/DEVELOPMENT_STATUS.md' \
  ':!docs/status_docs_test.go' ':!scripts/check-jurisdiction-terms.sh'

check 'User-facing "VAT"' '\bVAT\b' s '' \
  -- 'frontend/messages' 'frontend/src' ':!frontend/src/lib/paraglide' ':!frontend/src/tests' \
  'internal/*.go' 'cmd/*.go' ':!*_test.go'

if [ "$failed" -ne 0 ]; then
  exit 1
fi
echo "No Estonian terms or user-facing VAT outside the allowlist."
