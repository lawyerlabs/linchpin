#!/bin/sh
# Produce matched API/migrator binaries and historical migrations in a new directory.
set -eu
out=${1:?usage: build-edition.sh OUTPUT VERSION}
version=${2:?missing version}
case "$version" in *[!a-zA-Z0-9._+-]*|'') echo "invalid version" >&2; exit 2;; esac
mkdir "$out"
CGO_ENABLED=0 go build -trimpath -ldflags "-s -w -X main.Version=$version" -o "$out/api" ./cmd/api
CGO_ENABLED=0 go build -trimpath -ldflags "-s -w" -o "$out/migrate" ./cmd/migrate
cp -R migrations "$out/"
cp LICENSE "$out/"
sh scripts/third-party-notices-go.sh "$out/api" "$out/migrate" > "$out/THIRD_PARTY_NOTICES_GO.txt"
printf '%s\n' "$version" > "$out/VERSION"
(cd "$out" && sha256sum api migrate VERSION migrations/*.sql > SHA256SUMS)
