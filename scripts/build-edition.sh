#!/bin/sh
# Produce matched API/migrator binaries and historical migrations in a new directory.
# Usage: build-edition.sh OUTPUT VERSION [core|ee]   (default: core)
# ee builds with -tags ee (generated module imports must be current) and adds the ee license,
# the ee module migrations and an EDITION file. core output never contains ee files.
set -eu
out=${1:?usage: build-edition.sh OUTPUT VERSION [core|ee]}
version=${2:?missing version}
edition=${3:-core}
case "$version" in *[!a-zA-Z0-9._+-]*|'') echo "invalid version" >&2; exit 2;; esac
tags=
case "$edition" in
	core) ;;
	ee) tags='-tags ee' ;;
	*) echo "invalid edition: $edition" >&2; exit 2;;
esac
mkdir "$out"
CGO_ENABLED=0 go build $tags -trimpath -ldflags "-s -w -X main.Version=$version" -o "$out/api" ./cmd/api
CGO_ENABLED=0 go build $tags -trimpath -ldflags "-s -w" -o "$out/migrate" ./cmd/migrate
cp -R migrations "$out/"
cp LICENSE "$out/"
sum_files="api migrate VERSION LICENSE THIRD_PARTY_NOTICES_GO.txt migrations/*.sql"
if [ "$edition" = ee ]; then
	cp ee/LICENSE "$out/LICENSE-EE"
	# The SIL OFL requires its text to travel with the Newsreader fonts embedded in the finance PDFs.
	cp ee/finance/internal/pdf/fonts/OFL.txt "$out/LICENSE-FONT-NEWSREADER"
	# Module SQL is also embedded in the binary; these copies are for audit, not for applying.
	for m in finance assistant calendar; do
		mkdir -p "$out/modules/$m"
		cp ee/$m/migrations/*.sql "$out/modules/$m/"
	done
	# Shared (public) SQL of finance and calendar, prefixed so it cannot collide with per-firm files.
	for m in finance calendar; do
		for f in ee/$m/public/*.sql; do
			cp "$f" "$out/modules/$m/public-$(basename "$f")"
		done
	done
	printf '%s\n' ee > "$out/EDITION"
	sum_files="$sum_files EDITION LICENSE-EE LICENSE-FONT-NEWSREADER modules/*/*.sql"
fi
sh scripts/third-party-notices-go.sh "$out/api" "$out/migrate" > "$out/THIRD_PARTY_NOTICES_GO.txt"
printf '%s\n' "$version" > "$out/VERSION"
(cd "$out" && sha256sum $sum_files > SHA256SUMS)
