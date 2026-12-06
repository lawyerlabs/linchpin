#!/bin/sh
# Writes license notices for every Go module linked into the given binaries, plus the Go standard
# library, to stdout. Fails if a linked module has no license file, so a release cannot ship one
# silently. Usage: scripts/third-party-notices-go.sh /api /migrate > notices.txt
set -eu
modcache=$(go env GOMODCACHE)
section() {
	printf '\n================================================================================\n%s\n================================================================================\n\n' "$1"
	cat "$2"
}
section "Go standard library ($(go env GOVERSION))" "$(go env GOROOT)/LICENSE"
# `go version -m` lists each linked module as `dep`; a following `=>` replaces that module.
go version -m "$@" | awk '
	$1 == "dep" { if (path != "") print path "\t" version; path = $2; version = $3; next }
	$1 == "=>" { path = $2; version = $3; next }
	path != "" { print path "\t" version; path = ""; version = "" }
	END { if (path != "") print path "\t" version }
' | sort -u | while IFS="$(printf '\t')" read -r path version; do
	mod="$path@$version"
	case "$path" in
		/*) dir="$path" ;;
		./*|../*)
			echo "third-party-notices-go: relative module replacement $path cannot be resolved from a built binary; use an absolute replacement path" >&2
			exit 1
			;;
		*)
			# The module cache escapes upper-case letters as !lower.
			dir="$modcache/$(printf '%s' "$mod" | sed 's/[A-Z]/!&/g' | tr 'A-Z' 'a-z')"
			;;
	esac
	license=$(find "$dir" -maxdepth 1 -type f \( -iname 'licen[cs]e*' -o -iname 'copying*' \) 2>/dev/null | sort | head -n 1)
	if [ -z "$license" ]; then
		echo "third-party-notices-go: no license file for $mod in $dir" >&2
		exit 1
	fi
	section "$mod" "$license"
done
