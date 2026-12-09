# Maintaining Linchpin

This file says who owns Linchpin, how a change gets in, and the routine that keeps it safe. It is
written for the person who will do that work, whether that is the owner or someone they hire.

## Ownership

| Role | Who | Does |
|------|-----|------|
| Owner and maintainer | Romesh Hettiarachchi | Decides what goes in, reviews and merges every pull request, owns the security routine below. |
| Assistant | Claude Code (AI) | Writes changes, tests and documentation, and opens pull requests. Never merges on its own. |
| Operator | the owner, until someone else is named | Deploys, takes backups, restores from them. |

A contractor can take over the hands-on work later; this file is meant to make that possible
without the assistant's memory.

## Origin

Linchpin started as a fork of an MIT-licensed accounting application whose upstream repository is
no longer reachable. This repository is the practice-management core, published from a single new
root commit. Treat it as a standalone product: there are no upstream fixes to pull.

## How a change gets in

1. Branch from current `origin/dev`. One logical change per branch.
2. Open feature PRs with `gh pr create --base dev`. Keep dependent PRs stacked on their prerequisites until those merge.
3. The owner reviews the change. Use `scripts/merge-checked PR_NUMBER` after the relevant local-CI checks pass. If dev advances, update the feature branch and recheck.
4. Reserve `main` for a release PR from a branch fixed to the demo-tested candidate.

### Batching ready PRs

When two or more PRs into `dev` are ready at once, merge them as one **batch**: an integration PR that merges each of them. Merging them one at a time leaves the rest behind `dev`, and each costs another full CI run.

A PR joins a batch when:

- it is reviewed, not a draft, and targets `dev` or a stack that ends at `dev`;
- its own CI is green, or its failure has a named cause outside the PR's code (a flaky test, a runner fault), stated in the batch PR.

Keep a batch to about six PRs and one migration, unless the migrations belong together. A small batch is easier to bisect when CI fails and cheaper to revert. Release PRs into `main` are never batched.

1. Fix each PR on its own branch first; each PR stays the unit of review.
2. Create `integration/<topic>` from current `origin/dev` in `.worktrees/`. Merge each PR's head with `git merge --no-ff`, prerequisites first. Resolve conflicts on the integration branch and leave the PR branches as they are.
3. Run the full local checks: `go build ./...`, `go vet ./...`, `go test ./...`, and the frontend lint, `check:prepared` and `test:prepared`. Confirm migration numbers are unique and in sequence.
4. Open one PR against `dev` listing the PRs included, the PRs left out with the reason, and any named failures. Merge it with `scripts/merge-checked` once its CI is green.

While the batch is open, its PRs are **frozen**: merge and push them only through the batch, and tell other sessions working in the repository. Cancel the included PRs' own CI runs, since the batch's CI covers them. If the batch's CI fails, drop the PR that caused it and ship the rest.

After the batch merges, PRs based on `dev` show as merged. Close stacked PRs with "Merged via #N", and delete each branch once its content is in `dev`, its head is the one you checked, and no open PR is based on it.

Rules that CI enforces:

- Commits must not carry AI attribution trailers or generated identities
  (`scripts/verify-contributor-attribution.sh`). This repository records raw contributor
  identities only.

Rules that are habit, not enforced:

- A change to behaviour comes with a test that fails without it.
- A migration is never edited after it has been applied anywhere; add a new one.

## Checks

| What | Command | Needs |
|------|---------|-------|
| Backend build and unit tests | `go build ./... && go vet ./... && go test ./...` | Go (version in `go.mod`) |
| Backend integration tests | `DATABASE_URL=postgres://… go test -tags integration ./internal/<package>/` | a Postgres 16 database |
| Frontend | in `frontend/`: `bun install`, `bun run lint`, `bun run paraglide`, `bun run check:prepared`, `bun run test:prepared`, `bun run build:prepared` | Bun 1.3.5 |
| Frontend dates | run the frontend tests with `TZ=America/Toronto` and with `TZ=UTC` | |
| Docs | `go test ./docs/` (checks the API reference, Swagger and CLI documentation against the routes) | |

Adding an API route needs: the route documented in `docs/API.md`, Swagger regenerated with
`make swagger`, and an `oa` CLI command with an entry in `docs/CLI.md` and in the route map in
`cmd/oa/cli_route_coverage_test.go`. `go test ./docs/ ./cmd/oa/` fails until all of them exist.

## What runs on GitHub

| Workflow | When | What |
|----------|------|------|
| `ci.yml` | pushes and PRs to `dev` and `main` | attribution check, Go build, vet and race-enabled unit tests, sharded integration tests against Postgres, `golangci-lint`, frontend lint, type check, tests (in Toronto time and UTC) and build, Docker builds of the API and frontend images. |
| `security.yml` | weekly, and when `go.mod`, `go.sum`, `frontend/package.json` or `frontend/bun.lock` changes | `govulncheck` and `bun audit --prod`. Informational: it reports and does not fail a change. |
| `e2e.yml` | by hand | Playwright suites against the seeded demo. The suites run separately from blocking CI. |
| `coverage.yml` | by hand | backend and frontend coverage report. It reports coverage; it does not gate changes. |
| `release.yml` | a `v*` tag is pushed | waits for a maintainer to approve the run in the `release` environment, then builds release archives and publishes Linux AMD64 and ARM64 images on the dedicated `local-release` runner, which is registered to this repository only and kept out of the shared `local-ci` pool. Release tags such as `v0.1.0-rc.3` publish prereleases and leave the `latest` image tag alone. A stable tag then runs the `fleet` job, which updates the owner's servers in `LINCHPIN_FLEET` one at a time and stops at the first failure ([deploy/fleet](deploy/fleet/README.md)). |

The checked merge command verifies the executed CI jobs against the three organization runners in `~/sites/shared/gh-runner/pool.conf` (`local-ci-1` through `local-ci-3`). It also requires the promotion check for a production PR. The candidate and stable tag gates apply the same runner verification to push CI. The checked merge command is an operator gate. GitHub-side enforcement requires branch protection or rulesets on dev and main. A direct merge through GitHub can bypass the command while those features are unavailable.

### Promote a tested commit

1. Pick a full SHA with successful **push CI on dev**. Create an RC with `scripts/tag-tested-release vX.Y.Z-rc.N FULL_DEV_SHA`. The tag workflow waits for approval in the `release` environment (approve it under the run's **Review deployments**), then builds and publishes both candidate images for AMD64 and ARM64. It creates the GitHub release as a draft and publishes it once every file is attached. Wait for the Release workflow to succeed.
2. Select that RC on the demo host using the [demo deployment command](deploy/demo/README.md). Demo stays pinned across later dev merges. A successful public smoke records the digest pair on the candidate commit.
3. Freeze the production PR at that exact tag. For example, set `rc=v0.2.0-rc.1` to the tested tag and run:

   ```sh
   git fetch origin --tags
   git push origin "$(git rev-parse "$rc^{commit}")":refs/heads/release/"$rc"
   gh pr create --base main --head "release/$rc" --title "Promote $rc to production"
   ```

4. Review the PR and merge via `scripts/merge-checked PR_NUMBER`. CI requires the release branch head to equal its RC and the proposed merge tree to match the tested tree. A change during review needs a new RC.
5. After green main push CI, run `scripts/tag-tested-release vX.Y.Z FULL_MAIN_MERGE_SHA`. Use a merge commit. The workflow resolves its merged release PR, checks the demo proof and publishes stable tags pointing at the same two manifest digests. Both release types include `images.env` with the digest pins. The `fleet` job then updates every server in `LINCHPIN_FLEET` to it, in order, and stops at the first failure ([setup](deploy/fleet/README.md)). To update a server outside the fleet by hand, download the stable release’s `images.env` and run `sudo /opt/linchpin/update.sh X.Y.Z /path/to/images.env`. It verifies each digest against the published version and persists both pins.

A stable release reuses its RC's image digests, so the binary still reports the RC build version (for example `0.2.0-rc.1`). The stack sets `LINCHPIN_VERSION` to the stable release, and the API uses it for plugin `min_app_version` checks only when it is the same core as the RC build. Any other value falls back to the build version, which fails closed for `min_app_version`.

## Dependencies and security

Monthly, and after any security advisory about Go, Postgres, Node or a dependency:

1. Read the latest `Security` workflow run (or run `govulncheck ./...` and, in `frontend/`,
   `bun audit --prod`).
2. Bump what is flagged, one dependency (or one tightly related group) per pull request. Read the
   changelog; run the backend and frontend tests before merging.
3. Keep Go on a current patch release. `Dockerfile` builds with the `golang:1.26-alpine` image;
   rebuild periodically so the toolchain stays current (`go.mod` pins toolchain `go1.26.11`).

## Deploying

Self-hosting is covered in [SELF_HOSTING.md](SELF_HOSTING.md). For any deployment:

1. Back up the database before anything else.
2. Note the image digests that are running, so they can be put back.
3. Update to the new release's `images.env` and start. Migrations run first.
4. Verify: the API health endpoint, a login, and the screen that changed.

The module licensing authority runs from the private `lawyerlabs/shared` repository (`layer-licence/`), which has
its deploy and operator guide. What installs expect from it: [docs/licensing-authority.md](docs/licensing-authority.md).

A migration is not undone by rolling back images. If a change included a migration and has to be
reverted, restore the pre-deploy backup.

## Backups

`scripts/db-backup.sh`, `scripts/db-backup-offsite-sync.sh`, `scripts/db-backup-health.sh`,
`scripts/db-restore-drill.sh` and `scripts/db-backup-systemd-schedule.sh` take, copy, check and
restore backups. Before real records go in:

- take scheduled backups, encrypt them, and copy them off the machine;
- run a restore into a separate database and check it, and repeat the drill regularly.

## Known limits

The core has no ledger, invoicing, payments, banking, tax or trust accounting. Those are a
separate Finance module and are not in this repository.
