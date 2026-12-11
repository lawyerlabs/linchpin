#!/bin/sh
set -eu

profile="${1:-coverage.out}"
package_prefix="${CLI_COVERAGE_PACKAGE_PREFIX:-github.com/lawyerlabs/linchpin/cmd/oa/}"

if [ ! -f "$profile" ]; then
	echo "coverage profile not found: $profile" >&2
	exit 1
fi

# Read raw profile blocks instead of function percentages: go tool cover -func reports
# 0.0% for a function whose only blocks have no statements, even when it ran.
awk -v prefix="$package_prefix" '
	NR == 1 {
		next
	}
	index($1, prefix) == 1 {
		seen = 1
		statements = $2 + 0
		count = $3 + 0
		if (statements == 0) {
			next
		}
		total += statements
		if (count > 0) {
			next
		}
		printf("%s: %d statement(s) not covered\n", $1, statements)
		missed += statements
	}
	END {
		if (!seen) {
			printf("no cmd/oa coverage entries found in profile for prefix %s\n", prefix) > "/dev/stderr"
			exit 1
		}
		if (total == 0) {
			printf("no executable cmd/oa statements found in profile for prefix %s\n", prefix) > "/dev/stderr"
			exit 1
		}
		if (missed) {
			printf("cmd/oa coverage: %d of %d statements are not covered\n", missed, total) > "/dev/stderr"
			exit 1
		}
	}
' "$profile" >&2

echo "cmd/oa coverage is 100%"
