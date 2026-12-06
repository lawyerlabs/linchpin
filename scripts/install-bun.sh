#!/usr/bin/env bash
# Install a pinned Bun into the runner's tool cache and put it on PATH (GitHub Actions only).
#
# The local-ci runner VM and the Playwright image have no unzip, which both Bun's install script
# and oven-sh/setup-bun need, so extract the release zip with Python instead.
#
# Usage: scripts/install-bun.sh <version>
set -euo pipefail

version="${1:?usage: install-bun.sh <version>}"
dest="${RUNNER_TOOL_CACHE:-$HOME/.cache}/bun/${version}"

if [ ! -x "$dest/bun" ]; then
  mkdir -p "$(dirname "$dest")"
  # Stage beside the destination so the final rename is atomic for jobs running in parallel.
  stage="$(mktemp -d "$(dirname "$dest")/.stage.XXXXXX")"
  python3 - "$version" "$stage" <<'PY'
import io, os, sys, urllib.request, zipfile
version, stage = sys.argv[1:]
url = f"https://github.com/oven-sh/bun/releases/download/bun-v{version}/bun-linux-x64.zip"
with urllib.request.urlopen(url, timeout=120) as resp:
    data = resp.read()
with zipfile.ZipFile(io.BytesIO(data)) as zf, open(os.path.join(stage, "bun"), "wb") as out:
    out.write(zf.read("bun-linux-x64/bun"))
PY
  chmod +x "$stage/bun"
  ln -s bun "$stage/bunx"
  mv -T "$stage" "$dest" 2>/dev/null || rm -rf "$stage"  # another job won the race
fi

echo "$dest" >> "$GITHUB_PATH"
"$dest/bun" --version
