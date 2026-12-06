# Development branches

Start each code change on a short-lived branch from the latest `origin/dev`. Open its PR against `dev`. For stacked work, target the prerequisite branch until it merges into `dev`.

Create worktrees only at `.worktrees/<branch-name-with-slashes-as-dashes>` in this repo (gitignored), e.g. `git worktree add .worktrees/feat-123-thing -b feat/123-thing origin/dev`. Do not create them in sibling folders, `/tmp`, or tool data directories. Each worktree with installed dependencies uses about 800 MB, so remove it with `git worktree remove .worktrees/<name>` as soon as the branch is pushed with nothing uncommitted or unpushed. Recreate it from the pushed branch if review needs changes. Delete the local branch once its PR merges.

# CLI name

Call the CLI `oli` in docs, examples, PRs and messages. Its source stays in `cmd/oa`, and `make` builds it as `bin/oa` with `bin/oli` as a link, so `oa` still works.

Reserve PRs into `main` for promoting a demo-tested release candidate. See the [maintainer workflow](MAINTAINING.md#how-a-change-gets-in) before opening or merging a PR.

Batch PRs into `dev` when two or more are ready at once: see [Batching ready PRs](MAINTAINING.md#batching-ready-prs).
