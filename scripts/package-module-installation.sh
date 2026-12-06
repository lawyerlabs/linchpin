#!/bin/sh
set -eu
version=${1:?usage: package-module-installation.sh VERSION OUTPUT.tar}
archive=${2:?missing destination}
case "$version" in *[!a-zA-Z0-9._-]*|'') exit 2;; esac
test ! -e "$archive"
api="linchpin/api:$version"
frontend="linchpin/frontend:$version"
docker build --build-arg VERSION="$version" -t "$api" .
docker build -t "$frontend" frontend
tmp=$(mktemp "${archive}.XXXXXX")
trap 'rm -f "$tmp"' EXIT
docker save "$api" "$frontend" -o "$tmp"
mv "$tmp" "$archive"
sha256sum "$archive" > "$archive.sha256"
