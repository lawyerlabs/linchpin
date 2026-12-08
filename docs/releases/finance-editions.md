# Finance edition artifacts

Finance (`ee/finance`, ADR-013) ships only in the **ee edition**. This page records which artifacts carry it and the smoke evidence for #80. Publishing an ee artifact is a separate release action, gated on the Enterprise Edition licence review (#81).

## Which artifacts carry Finance

| Artifact | Built by | Build tags | Finance |
| --- | --- | --- | --- |
| Release API image (`ghcr.io/…/api`) | `release.yml`, root `Dockerfile` | `official assistant` | No |
| Release binaries (linux/darwin, amd64/arm64) | `release.yml` | `official assistant` | No |
| Frontend image | `frontend/Dockerfile` (`bun run build`) | core | No |
| Core edition archive | `scripts/build-edition.sh OUT VERSION core` | none | No |
| **ee edition archive** | `scripts/build-edition.sh OUT VERSION ee` | `ee` | **Yes**: `api`, `migrate`, `LICENSE-EE`, `LICENSE-FONT-NEWSREADER`, `EDITION`, audit copies of module SQL in `modules/` |
| **ee frontend build** | `bun run build:ee` | ee | **Yes**: Finance pages under `/finance` |
| **ee CLI** | `make build-ee-cli` (`bin/ee/oli`) | `ee` | **Yes**: `ledger`, `banking`, `hst`, `taxcodes` |

`module-editions.yml` builds both archives on every relevant pull request and uploads them as workflow artifacts, but nothing publishes the ee edition yet. There is no ee Docker image.

Finance is a paid module. An ee install lists Finance, but it cannot be enabled without an installation credential (operator entitlement or a signed licence file), and its routes return 404 until it is enabled.

## Smoke test

`scripts/smoke-edition` (CI runs it with `--no-frontend` in `module-editions.yml`):

1. Builds the core and ee archives with `build-edition.sh`.
2. Starts PostgreSQL 16, applies each archive's own `migrations/`, and starts each archive's `api`.
3. Registers an owner and a firm, then checks that core lists no Finance module and serves no Finance route. It also checks that ee lists Finance with its screens, and that ee refuses to enable it without a credential, keeping its routes hidden.
4. Checks that the `ledger`, `banking`, `hst` and `taxcodes` commands are in the ee `oli` only.
5. Without `--no-frontend`, it also builds the core and ee frontends and checks that only ee contains Finance pages.

The enabled path (module tenant migrations, ledger routes, reports) is covered by the Finance PostgreSQL integration tests, which use a test licence.

## Evidence

Run on 2026-12-08 at commit `1439c4a` (dev), with the frontend included:

```
ok   core: migrations from the artifact applied
ok   core: API 0.0.0-smoke+1439c4a started
ok   core: modules [], no Finance module or routes
ok   ee: migrations from the artifact applied
ok   ee: API 0.0.0-smoke+1439c4a started
ok   ee: modules [assistant,finance], Finance installed with 14 screens; needs a credential to enable
ok   oli: ledger, banking, hst and taxcodes only in ee
ok   frontend core: no Finance pages
ok   frontend ee: Finance pages built
core api sha256 a9944e973e7ab41b48a6174dd5a54f167608143d9c296f12df3b215df981463f
ee   api sha256 989cb208116b6be50eee89f05f11a0dd4617f81aefb99dc63327809502354317
ok-all
```

`scripts/test-build-edition` also passes at this commit (archive contents, checksums, no Finance strings in the core binary).

## Before publishing an ee artifact

- Complete the Enterprise Edition licence review (#81).
- Decide the distribution channel (a release-attached archive, an ee image, or both) and add it to `release.yml`. The image path needs an ee variant of the root `Dockerfile` with `-tags "official ee"` and the `bun run build:ee` frontend.
