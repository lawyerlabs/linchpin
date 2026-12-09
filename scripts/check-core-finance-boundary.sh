#!/usr/bin/env bash
# Fail when the core tree at REF still carries Finance routes, Finance implementation directories, Finance tables or licensed build tags (#382).
#
# Scans the committed tree of REF (default HEAD), so untracked and ignored files are not checked and
# deleted Finance files pass. Scope is deliberately narrow: documents and settings/email are practice
# capabilities and are not forbidden.
#
# Usage: check-core-finance-boundary.sh [REF]
set -euo pipefail

ref=${1:-HEAD}
# Process substitutions below hide git errors, so reject an unknown ref up front.
git rev-parse --verify --quiet "$ref^{tree}" >/dev/null || { echo "::error::unknown revision: $ref" >&2; exit 2; }

# Finance routes and modules, the subset frontend/Dockerfile omits from the practice image.
finance_routes='^frontend/src/routes/(accounts|assets|banking|finance|invoices|journal|migration|payments|quotes|recurring|reports|modules)(/|$)|^frontend/src/routes/settings/(cost-centers|interest|reminders|tax-codes)(/|$)'
# Finance implementation directories removed by the backend cut (73f6f1d5). Path prefixes only: no word matching.
finance_dirs='^(internal/accounting|internal/invoicing|modules/finance)/'
# Finance-only tables from the dev migrations, including cost_centers and cost_allocations.
# Core keeps the platform tables (tenants, users, ...).
finance_tables='invoices|invoice_lines|journal_entries|journal_entry_lines|accounts|bank_accounts|bank_transactions|payments|payment_allocations|quotes|orders|expenses|payroll_runs|employees|fixed_assets|inventory_movements|kmd_declarations|tsd_declarations|recurring_invoices|tax_codes|cost_centers|cost_allocations'
# Positive licensed build tags only: `!licensed` is the core default and stays allowed.
licensed_tag='^(//go:build|// \+build) ([^!]*[^![:alnum:]_])?licensed([^[:alnum:]_]|$)'

failed=0
fail() { echo "::error::$*" >&2; failed=1; }

while IFS= read -r path; do
  if [[ $path =~ $finance_routes ]]; then
    fail "$path: Finance route on core."
  fi
  if [[ $path =~ $finance_dirs ]]; then
    fail "$path: Finance implementation directory on core."
  fi
done < <(git ls-tree -r --name-only "$ref")

while IFS= read -r path; do
  tables=$(git show "$ref:$path" |
    grep -oiE 'create table( if not exists)? +(public\.)?[a-z_]+' | awk '{print tolower($NF)}' | sed 's/^public\.//' || true)
  while IFS= read -r table; do
    if [[ -n $table && $table =~ ^($finance_tables)$ ]]; then
      fail "$path: creates Finance table '$table' on core."
    fi
  done <<<"$tables"
done < <(git ls-tree -r --name-only "$ref" -- migrations | grep -E '^migrations/[^/]+\.up\.sql$' || true)

while IFS= read -r match; do
  fail "${match#"$ref:"}: licensed build tag on core."
done < <(git grep -lE "$licensed_tag" "$ref" -- '*.go' || true)

exit "$failed"
