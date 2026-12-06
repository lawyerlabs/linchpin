# Showcase capture runbook

Regenerates `frontend/static/showcase/*.webp` and `manifest.json` from real UI running
against an isolated, throwaway API and database. Never point this at the shared demo
stack: the spec creates a tenant and user, and the run must not reset or write to any
shared environment.

Run every command from the repo root unless a step says otherwise. Use absolute paths
for `$WD`. The capture is publish-eligible only after the full spec exits 0.

## Guard

The spec skips unless `SHOWCASE_DISPOSABLE_STACK=true`, and both `PUBLIC_API_URL` and
`BASE_URL` must be loopback. Set the flag only for a stack started for this run.

## 0. Setup

```sh
REPO=$(pwd)
WD=$(mktemp -d /tmp/opencode/showcase-XXXXXX)   # temp files; removed in step 6
RUN=$(basename "$WD" | tr "[:upper:]" "[:lower:]")
```

## 1. Private network and loopback-only database + API

Both containers join a private Docker network. Only the API is published, and only on
127.0.0.1. The database publishes no host port.

```sh
docker network create "$RUN"
DB_CID=$(docker run -d --rm --network "$RUN" --name "$RUN-db" \
  -e POSTGRES_USER=oa -e POSTGRES_PASSWORD=oa -e POSTGRES_DB=oa postgres:15-alpine)
echo "$DB_CID" > "$WD/db.cid"
# Wait until Postgres accepts connections (no host port needed; exec inside the container).
until docker exec "$DB_CID" pg_isready -U oa -d oa >/dev/null 2>&1; do sleep 1; done
```

Build and run the API image from this repo's Dockerfile, with the database reached over the
private network and the API port published on loopback only:

```sh
docker build -t "$RUN-api" "$REPO"
JWT_SECRET=$(head -c 32 /dev/urandom | base64 | tr -d '\n')
API_CID=$(docker run -d --rm --network "$RUN" --name "$RUN-api" \
  -e DATABASE_URL="postgres://oa:oa@$RUN-db:5432/oa?sslmode=disable" \
  -e JWT_SECRET="$JWT_SECRET" -e DEMO_MODE=false -e PORT=8080 \
  -e ALLOWED_ORIGINS=http://127.0.0.1:5184 \
  -p 127.0.0.1:18181:8080 "$RUN-api")
echo "$API_CID" > "$WD/api.cid"
unset JWT_SECRET
```

Migrations: the API image ships `/app/migrate` and `/app/migrations`:

```sh
docker exec "$API_CID" /app/migrate -db "postgres://oa:oa@$RUN-db:5432/oa?sslmode=disable" -path /app/migrations -direction up
```

Check the bind: the published port must show only `127.0.0.1`, and health must answer:

```sh
docker port "$API_CID" 8080            # expect 127.0.0.1:18181
curl -fsS http://127.0.0.1:18181/health && echo
```

`JWT_SECRET` is generated per run and never written to the repo.

## 2. Frontend dev server on loopback 5184

```sh
cd "$REPO/frontend"
PUBLIC_API_URL=http://127.0.0.1:18181 bun run paraglide
PUBLIC_API_URL=http://127.0.0.1:18181 bunx vite dev --host 127.0.0.1 --port 5184 --strictPort > "$WD/fe.log" 2>&1 &
echo $! > "$WD/fe.pid"
until curl -fsS -o /dev/null http://127.0.0.1:5184/login; do sleep 1; done
```

## 3. Clean capture folder, full spec run

```sh
cd "$REPO/frontend"
rm -rf "$WD/png"
SHOWCASE_DISPOSABLE_STACK=true PUBLIC_API_URL=http://127.0.0.1:18181 BASE_URL=http://127.0.0.1:5184 \
SHOWCASE_OUT_DIR="$WD/png" \
npx playwright test --config=playwright.showcase.config.ts > "$WD/capture.log" 2>&1
echo "capture exit=$?"
```

Record the exit status. Publish only when it is `0`. A non-zero exit means no publish.

## 4. Publish (only after step 3 exits 0)

```sh
cd "$REPO/frontend"
node scripts/build-showcase-assets.mjs --src "$WD/png" --out static/showcase
echo "publish exit=$?"
```

The publish script rejects a capture that is not `status: complete`, lacks revision or timestamp,
or has any PNG whose SHA-256 or dimensions differ from `capture-run.json`. A dirty capture
is labelled DIRTY in the manifest rather than represented as a clean revision. It writes
`manifest.json` with explicit `omitted` entries for the four withheld phone assets.

## 5. Verify the output

```sh
cd "$REPO/frontend"
node -e "const m=require('./static/showcase/manifest.json');console.log(m.screenshots.length,'webp');console.log('omitted',m.omitted.map(o=>o.name))"
grep -cE '[0-9a-f]{8}-[0-9a-f]{4}-' static/showcase/manifest.json || true
```

## 6. Stop the stack and clean up

```sh
kill "$(cat "$WD/fe.pid")" 2>/dev/null
docker stop "$(cat "$WD/api.cid")" "$(cat "$WD/db.cid")" >/dev/null 2>&1
docker network rm "$RUN" >/dev/null 2>&1
rm -rf "$WD"
```

## Limits

- Accepted set: five desktop (1440x900) WebP plus two phone (390x844) WebP:
  `matter-workspace-mobile.webp` and `task-review-mobile.webp`. Both were visually reviewed.
- Withheld phone assets (recorded in `manifest.json` `omitted` with reasons, not silently
  missing): `workflow-board-mobile`, `document-review-mobile`, `workspace-search-mobile`.
  Not recaptured. No product UI was changed for them.
- The `accounting-dashboard` Finance asset is removed.
- The phone search dialog renders clipped on the left and below the 390x844 viewport. Withheld.
- On a 390px phone the bottom-bar Search button is covered by `<main>` on `/matters`. Not fixed here.
- The manifest route templates contain no IDs. Synthetic IDs can appear in pixels and are
  disclosed in the manifest `disclosure`.
