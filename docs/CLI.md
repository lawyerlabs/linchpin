# CLI Guide

The repository includes a Go CLI at `cmd/oa` for scriptable reads and mutations against the API.

The CLI uses a tenant-scoped API token for normal operation:

- `auth init` uses email/password once to bootstrap a token
- the CLI creates a tenant-scoped API token through the API
- later reads and writes use that stored API token, not the login password

## Build or run

```bash
go run ./cmd/oa help
make build-cli
./bin/oa help
./bin/oli help
```

`oli` is a second name for `oa`. Both use the same commands, credentials and configuration. Put the build directory on your PATH to invoke either name directly.

## Coverage checks

The manual backend coverage target reports total backend statement coverage and
checks that the CLI package stays at 100% from the same profile. CI does not
enforce this CLI threshold:

```bash
make test-backend-coverage
```

Before changing `cmd/oa`, run the focused CLI-only gate:

```bash
make test-cli-coverage
```

The focused target writes `coverage-cli.out`, fails if any executable `cmd/oa` statement is uncovered, and is cleaned by `make clean`.


## Finance ledger and bank statements

Build the EE CLI with `make build-ee-cli` and put `bin/ee` on your PATH.

These commands require the Finance module in the configured workspace. Ledger
checks require report access. Backfill requires permission to manage Finance
settings; `--apply` also needs `approve_entries`, so use an owner's or admin's
token. Statement import requires permission to create entries.

<!-- Begin EE CLI examples -->

```bash
oli ledger check --json
oli ledger backfill
oli ledger backfill --apply
oli banking transactions import --account-id <bank-account-id> --file ./statement.qfx --format qfx --dry-run
oli banking transactions import --account-id <bank-account-id> --file ./statement.qfx --format qfx --json
oli assets import --file ./assets.csv --preview
oli expenses import --file ./expenses.csv
oli recurring-invoices import --file ./recurring-invoices.csv
```

<!-- End EE CLI examples -->

`ledger check` reconciles the receivables and payables control accounts with their
sub-ledgers. `ledger backfill` previews posting entries for sent invoices,
credit notes and payments that have no journal entry. Use `--apply` to post.
Both commands support `--json`.

Statement imports accept a file up to 10 MiB or `--file -` for stdin. Use
`--format auto` (default), `generic` (CSV), `camt053`, `ofx`, or `qfx`.
Imports skip duplicates and reject the entire import on a row error by default.
Use `--skip-duplicates=false` or `--all-or-nothing=false` to change those behaviors.

## Operational checks

```bash
go run ./cmd/oa health --base-url http://localhost:8080
go run ./cmd/oa demo status --base-url http://localhost:8080 --secret <demo-secret> --user 1
go run ./cmd/oa demo reset --base-url http://localhost:8080 --secret <demo-secret> --user 1
```

`demo status` requires `--user 1` through `--user 4` and prints the API's raw JSON status payload. `demo reset` accepts `--user 1` through `--user 4` for a single seeded demo user; omit `--user` to reset all demo users. When `--secret` is provided, the CLI sends it as the `X-Demo-Secret` header expected by the demo endpoints.
`health` calls the public `/health` endpoint at `--base-url` and does not require a configured API token.

## Operator backup commands

These local operator commands wrap the backup scripts in `scripts/`. Run them from the repository root, or set `OA_SCRIPT_DIR` to the directory containing the scripts when using a built binary.

```bash
go run ./cmd/oa ops backup create --backup-dir ./backups --retention-days 30 --dry-run
go run ./cmd/oa ops backup create --backup-dir ./backups --no-retention --dry-run
go run ./cmd/oa ops backup health --backup-dir ./backups --max-age-hours 26 --min-size-bytes 1024 --allow-missing-checksum --status-file /var/lib/node_exporter/textfile_collector/linchpin_backup.prom
go run ./cmd/oa ops backup offsite-sync --backup-dir ./backups --s3-uri s3://company-backups/linchpin/prod --preflight
go run ./cmd/oa ops backup offsite-sync --backup-dir ./backups --s3-uri s3://company-backups/linchpin/prod --dry-run
go run ./cmd/oa ops backup restore-drill --backup ./backups/linchpin_20260528T120000Z.dump --restore-url postgres://user:pass@localhost:5432/linchpin_restore_drill?sslmode=disable --source-url postgres://user:pass@prod:5432/linchpin?sslmode=require --preflight
go run ./cmd/oa ops backup restore-drill --backup ./backups/linchpin_20260528T120000Z.dump --restore-url postgres://user:pass@localhost:5432/linchpin_restore_drill?sslmode=disable --status-file /var/lib/node_exporter/textfile_collector/linchpin_restore_drill.prom --allow-non-empty --skip-checksum --dry-run
go run ./cmd/oa ops backup schedule-systemd --output-dir ./deploy/systemd --scripts-dir /opt/linchpin/scripts --backup-dir /backups --status-dir /var/lib/node_exporter/textfile_collector --env-file /etc/linchpin/backup.env --offsite-provider s3 --systemd-unit-dir /etc/systemd/system --backup-calendar "*-*-* 01:00:00" --offsite-calendar "*-*-* 01:20:00" --health-calendar "*-*-* 01:30:00" --restore-calendar "Sun *-*-* 03:00:00" --dry-run
```

`ops backup create` delegates to `db-backup.sh`, which requires `DATABASE_URL` unless `--database-url` is passed. Use `--retention-days N` to prune generated `linchpin_*.dump` backups and checksum files older than `N` days, or `--no-retention` to disable that cleanup for one run. `ops backup health` forwards `--max-age-hours`, `--min-size-bytes`, `--status-file`, and `--allow-missing-checksum` to the health script; `--status-file` writes Prometheus textfile metrics, while `--allow-missing-checksum` permits legacy dumps that do not have a sibling `.sha256` file. `ops backup restore-drill` requires a separate disposable restore database, refuses to restore into the source URL when `DATABASE_URL` or `--source-url` matches, forwards `--status-file` so scheduled drills can publish Prometheus textfile metrics and structured failure codes, and exposes `--allow-non-empty` plus `--skip-checksum` for controlled drills against non-empty scratch databases or legacy backups.
`ops backup offsite-sync` requires exactly one destination: `--s3-uri` or `--rclone-remote`. `ops backup schedule-systemd` writes systemd service/timer templates for backup, offsite sync, health checks, and weekly restore drills while keeping live credentials in an external `EnvironmentFile`; `--offsite-provider s3|rclone` selects the generated credential template, `--status-dir` controls the Prometheus textfile directory used by generated health and restore-drill units, `--systemd-unit-dir` is embedded in the generated install helper, and `--backup-calendar`, `--offsite-calendar`, `--health-calendar`, and `--restore-calendar` override the generated systemd `OnCalendar` values.
The CLI trims and forwards only provided backup flags to the matching local script; `OA_SCRIPT_DIR` can point at a custom scripts directory, otherwise the CLI searches for `scripts/` from the current working tree.

## Backup health

```bash
go run ./cmd/oa admin backup status
go run ./cmd/oa admin backup status --json
```

`admin backup status` asks the API how the self-hosted backups are doing. It uses the saved API token from `auth init` and, like the other admin commands, requires the token user's current tenant membership to be `owner` or `admin`. It prints the state (`ok`, `stale`, `failing` or `not_configured`), the last full backup, the last attempt, whether off-site backup is set up, and each repository's result and error code. `stale` means no full backup has succeeded in the last 26 hours. Installations without a backup status file, such as development and hosted installs, report `not_configured`. Error text, file paths and repository locations are never shown. `admin backups` is an alias for `admin backup`.


## GST/HST workpapers

Build the EE CLI with `make build-ee-cli` and put `bin/ee` on your PATH.

These commands require the Finance module. Preparing requires permission to create entries.
Approving requires permission to manage Finance settings and a review note.

<!-- Begin EE CLI examples -->

```bash
oli hst list
oli hst prepare --input ./workpaper.json
oli hst get --id <workpaper-id>
oli hst get --id <workpaper-id> --csv --output ./workpaper.csv
oli hst approve --id <workpaper-id> --note "Reviewed supporting detail"
```

<!-- End EE CLI examples -->

For a regular-method period, put a request such as the following in `workpaper.json`.

```json
{"period_start":"2026-10-01","period_end":"2026-12-31","method":"regular"}
```

The earlier `tax hst` spelling remains available. List, prepare, get and approve return JSON by default. Use `get --csv` to export the
workpaper and its supporting detail, and omit `--output` to write the CSV to stdout.

## Bootstrap a token

```bash
go run ./cmd/oa auth register \
  --base-url http://localhost:8080 \
  --email you@example.com \
  --password 'your-password' \
  --name "Your Name"

go run ./cmd/oa auth login \
  --base-url http://localhost:8080 \
  --email you@example.com \
  --password 'your-password'

go run ./cmd/oa auth init \
  --base-url http://localhost:8080 \
  --email you@example.com \
  --password 'your-password'
```

Useful options:

```bash
# Select a tenant explicitly when the user belongs to multiple tenants
go run ./cmd/oa auth init \
  --base-url http://localhost:8080 \
  --email you@example.com \
  --password 'your-password' \
  --tenant demo1

# Avoid putting the password in shell history
printf '%s\n' 'your-password' | go run ./cmd/oa auth init \
  --base-url http://localhost:8080 \
  --email you@example.com \
  --password-stdin

# Customize token name and lifetime
go run ./cmd/oa auth init \
  --base-url http://localhost:8080 \
  --email you@example.com \
  --password 'your-password' \
  --token-name "Laptop automation" \
  --expires-in-days 30
```

If your user belongs to multiple tenants, pass `--tenant` with the tenant id, slug, or name. The raw API token is shown once when it is created.

## Local config and overrides

The token is stored under your OS user config directory. Typical paths are:

```text
Linux: ~/.config/linchpin/config.json
macOS: ~/Library/Application Support/linchpin/config.json
```

If `XDG_CONFIG_HOME` is set, the CLI stores the config under that directory instead.

Environment overrides:

```text
OA_BASE_URL
OA_API_TOKEN
OA_TENANT_ID
OA_SCRIPT_DIR
```

`OA_API_TOKEN` is useful for CI or automation where you do not want to persist local config.

## Inspect auth state

```bash
go run ./cmd/oa auth status
go run ./cmd/oa auth tenants
go run ./cmd/oa auth login --email you@example.com --password 'your-password' --tenant-id <tenant-id>
go run ./cmd/oa auth refresh --refresh-token <refresh-token> --tenant-id <tenant-id>
go run ./cmd/oa auth registration-status
go run ./cmd/oa auth request-password-reset --email you@example.com
go run ./cmd/oa auth reset-password --token <reset-token> --new-password <new>
printf '%s\n' '<new-password>' | go run ./cmd/oa auth reset-password --token <reset-token> --password-stdin
go run ./cmd/oa auth sessions
go run ./cmd/oa auth sessions --include-inactive
go run ./cmd/oa auth security-events
go run ./cmd/oa auth security-events --limit 100 --json
go run ./cmd/oa auth revoke-session --id <session-id>
go run ./cmd/oa auth revoke-all-sessions
go run ./cmd/oa auth change-password --current-password <old> --new-password <new>
printf '%s\n%s\n' '<old-password>' '<new-password>' | go run ./cmd/oa auth change-password --passwords-stdin
go run ./cmd/oa auth logout --refresh-token <refresh-token>
go run ./cmd/oa auth logout
go run ./cmd/oa auth update-profile --phone '+1 416 555 0100' --jurisdiction ON --license-type lawyer --license-number 12345A
```

`auth login` and `auth refresh` print short-lived JWT tokens. `auth refresh` returns a replacement refresh token and revokes the presented refresh session. `auth registration-status` reports whether self-service sign-up is open, and whether the next sign-up creates the first (owner) account on installs with `SIGNUP_FIRST_USER_ONLY=true`. `auth request-password-reset` starts the non-enumerating account recovery flow; production reset tokens are emailed through the server's `PASSWORD_RESET_SMTP_*` settings, while local/dev servers may expose the token when `PASSWORD_RESET_EXPOSE_TOKEN=true`. `auth reset-password` consumes a one-time reset token, stores the new password, and revokes active refresh sessions. `auth sessions` lists refresh sessions for the current user, and `auth security-events` lists recent auth audit events where the current user is actor or target. `auth revoke-session` revokes one session by id, and `auth revoke-all-sessions` revokes every active refresh session for the user. `auth change-password` verifies the current password, stores the new password, and revokes active refresh sessions. `auth logout --refresh-token` revokes that refresh session on the server before removing local CLI config. `auth update-profile` changes only the flags you pass; `--license-type none` clears the license number. The normal automation flow still uses `auth init`, which stores a tenant-scoped API token. For automation, use `--json` on token-producing and listing auth commands; `auth init` trims the tenant selector and token name before creating the stored API token, and `--password-stdin`/`--passwords-stdin` read newline-terminated secrets from standard input without persisting them in shell history.

## Tenant administration

```bash
go run ./cmd/oa tenant get
go run ./cmd/oa tenant create \
  --name "Acme Corp" \
  --slug acme-corp \
  --settings-json '{"default_currency":"CAD","country_code":"CA","timezone":"America/Toronto"}'
go run ./cmd/oa tenant update \
  --name "Acme Finance" \
  --settings-json '{"email":"finance@acme.example","timezone":"America/Toronto"}'
go run ./cmd/oa tenant complete-onboarding
go run ./cmd/oa tenant audit-events --limit 50
```

Use `--id <tenant-id>` on `tenant get`, `tenant update`, `tenant complete-onboarding`, and `tenant audit-events` to target a tenant other than the configured one. Use `--settings-file ./tenant-settings.json` instead of `--settings-json` for larger settings payloads. Use `--json` on tenant create/get/update/onboarding/audit commands for automation; tenant IDs and create/update names/slugs are trimmed before API requests.

## Tenant users and invitations

```bash
go run ./cmd/oa users list
go run ./cmd/oa users update-role --id <user-id> --role accountant
go run ./cmd/oa users set-status --id <user-id> --active false
go run ./cmd/oa users sessions --id <user-id>
go run ./cmd/oa users sessions --id <user-id> --include-inactive
go run ./cmd/oa users api-tokens --id <user-id>
go run ./cmd/oa users security-events --id <user-id> --limit 50
go run ./cmd/oa users revoke-api-token --id <user-id> --token-id <token-id>
go run ./cmd/oa users revoke-session --id <user-id> --session-id <session-id>
go run ./cmd/oa users revoke-all-sessions --id <user-id>
go run ./cmd/oa users remove --id <user-id>

go run ./cmd/oa invitations list
go run ./cmd/oa invitations create --email newuser@example.com --role viewer
go run ./cmd/oa invitations revoke --id <invitation-id>
go run ./cmd/oa invitations get --token <invitation-token> --base-url http://localhost:8080
go run ./cmd/oa invitations accept \
  --token <invitation-token> \
  --name "New User" \
  --password 'new-password' \
  --base-url http://localhost:8080
```

`users update-role` accepts `admin`, `accountant`, or `viewer`. The `owner` role is assigned only at tenant creation and cannot be granted through the CLI role-update flow. `users set-status --active false` suspends tenant access without deleting the membership, revokes active refresh sessions, and blocks existing tenant-scoped access/API-token use; `--active true` restores tenant login/refresh/API-token access. `users sessions`, `users api-tokens`, `users security-events`, and the tenant-user revocation commands require a tenant admin or owner and record audit events when sessions or API tokens are revoked. Use `--json` on invitation list, create, get, and accept commands for automation. Public invitation get/accept commands can use `--base-url`, `OA_BASE_URL`, or saved config for the API URL. Use `--password-stdin` on `invitations accept` to avoid placing a new-user password in shell history.

## Plugins

```bash
go run ./cmd/oa plugins list --json
go run ./cmd/oa plugins enable --id <plugin-id> --settings-json '{"enabled":true}'
go run ./cmd/oa plugins enable --id <plugin-id> --settings-file ./plugin-settings.json
go run ./cmd/oa plugins settings get --id <plugin-id>
go run ./cmd/oa plugins settings update --id <plugin-id> --settings-file ./plugin-settings.json
go run ./cmd/oa plugins runtime invoke --id <plugin-id> --method POST --path /status --body-json '{"ok":true}'
go run ./cmd/oa plugins runtime invoke --id <plugin-id> --method GET --path /status --query "dry_run=true"
go run ./cmd/oa plugins runtime invoke --id <plugin-id> --method PUT --path /settings/update --body-file ./plugin-runtime-request.json
go run ./cmd/oa plugins disable --id <plugin-id>

go run ./cmd/oa admin registries list
go run ./cmd/oa admin registries create --name Official --url https://plugins.example.com
go run ./cmd/oa admin registries sync --id <registry-id>
go run ./cmd/oa admin registries delete --id <registry-id>

go run ./cmd/oa admin plugins list
go run ./cmd/oa admin plugins search --q vat
go run ./cmd/oa admin plugins permissions
go run ./cmd/oa admin plugins install --repository-url https://github.com/example/plugin
go run ./cmd/oa admin plugins get --id <plugin-id>
go run ./cmd/oa admin plugins enable --id <plugin-id> --permission invoices:read
go run ./cmd/oa admin plugins disable --id <plugin-id>
go run ./cmd/oa admin plugins runtime status --id <plugin-id>
go run ./cmd/oa admin plugins runtime restart --id <plugin-id>
go run ./cmd/oa admin plugins uninstall --id <plugin-id>
```

Tenant plugin `enable` and `settings update` accept exactly one settings source: `--settings-json` for inline JSON or `--settings-file` for a JSON object on disk.
`plugins list --json` returns plugin manifests, including declarative frontend slot metadata for safe `card`, `link`, and `action` entries. Backend hook and route manifest entries are executable when they declare a supported `backend.runtime`: `http` proxies to an operator-managed loopback process with `backend.base_url`, while `package` starts a plugin-local executable and waits for its loopback health endpoint before proxying hooks and tenant runtime routes. `plugins runtime invoke` supports GET, POST, PUT, PATCH, and DELETE; pass a raw query string with `--query` with or without the leading `?`, and pass a JSON request body with either `--body-json` or `--body-file`. The CLI writes the raw route response body returned by the API, so JSON, text, and other plugin-provided response payloads are not rewrapped.
Admin plugin commands use the saved API token from `auth init`; `admin registries` and `admin plugin-registries` are equivalent aliases. Admin plugin and registry CLI commands require the token user's ID in `INSTANCE_OPERATOR_USER_IDS`, regardless of firm role. `admin plugins permissions` also accepts a current tenant owner or admin, using the token's tenant context or `X-Tenant-ID`. Use `--permission` repeatedly when enabling an instance-level plugin with multiple permissions. `admin plugins runtime status` shows lifecycle, health, crash/backoff, and restart counters; `admin plugins runtime restart` is limited to supervised package runtimes.

## Manage API tokens

```bash
go run ./cmd/oa tokens list
go run ./cmd/oa tokens create --name "CI automation" --expires-in-days 90
go run ./cmd/oa tokens revoke --id <token-id>
```

`tokens create` returns the raw token once. Store it immediately if you need to use it outside the CLI config flow. Creating or revoking a token records an auth security event for the user.

## Contacts

```bash
go run ./cmd/oa contacts list
go run ./cmd/oa contacts list --type CUSTOMER --search Nordic
go run ./cmd/oa contacts create --name "New Client" --type CUSTOMER --email client@example.com
go run ./cmd/oa contacts get --id <contact-id>
go run ./cmd/oa contacts update --id <contact-id> --email office@example.com --phone "+1 416 555 0100"
go run ./cmd/oa contacts delete --id <contact-id>
go run ./cmd/oa contacts import --file ./contacts.csv
```

To work with matters, use the contact ID of an active client.

```sh
go run ./cmd/oa matters workspace
oli matters set-metadata --matter-id <uuid> --body '{"reference":"MAT-00042","next_key_date":null,"responsible_lawyer_id":null,"practice_area":null,"tags":["urgent"]}'
go run ./cmd/oa matters create --contact-id <contact-id> --name "Commercial lease"
oli matters create-sample --template-id <template-id>
go run ./cmd/oa matters list --contact-id <contact-id>
go run ./cmd/oa matters get --id <matter-id>
go run ./cmd/oa matters access --id <matter-id>
go run ./cmd/oa matters set-access --id <matter-id> --mode restricted --user-ids <user-id>,<user-id>
```

Search the matters, contacts and tasks you can see. Output is the JSON search response with `matters`, `contacts` and `tasks` groups.

```sh
go run ./cmd/oa search --query "lease"
```

Use `--json` on contacts list/create/get/update/delete/import commands for automation. Contact CSV import accepts optional `id` or `contact_id` UUID columns and preserves those IDs for cutover references from `contact_id` or `supplier_id` fields. Importer-compatible aliases include `company` or `company_name` for `name`, `type` or `role` for `contact_type`, `telephone` for `phone`, `address`, `street`, or `street_address` for `address_line1`, `postcode`, `zip`, or `zip_code` for `postal_code`, `country` for `country_code` Contact list filters and create/update fields are trimmed before API requests; contact type and country code inputs are normalized to uppercase.

## Email

```bash
go run ./cmd/oa email smtp get
go run ./cmd/oa email smtp update \
  --host smtp.example.com \
  --port 587 \
  --username robot \
  --password 'smtp-password' \
  --from-email office@example.com \
  --from-name Office \
  --use-tls=true
go run ./cmd/oa email smtp test --recipient-email you@example.com

go run ./cmd/oa email log --limit 25
```

`email log` requires a positive `--limit` and supports `--json` for delivery-log automation. Use `--json` on email reads and mutations for automation.

## Example CSV shapes

The CSV importers accept comma, semicolon, or tab delimiters.

### Contacts

```csv
contact_id,name,type,email,country_code
11111111-1111-1111-1111-111111111111,Northwind Ltd,CUSTOMER,office@northwind.example,CA
,Supply Partner,SUPPLIER,info@supply.example,CA
```

## Automation without stored config

```bash
export OA_BASE_URL=http://localhost:8080
export OA_TENANT_ID=b0000000-0000-0000-0001-000000000001
export OA_API_TOKEN=oa_your_token_here

go run ./cmd/oa contacts list --json
go run ./cmd/oa contacts create --name "Scripted Contact" --type CUSTOMER
go run ./cmd/oa matters workspace
```

## Notes

- Normal data commands use the stored API token, not the login password.
- API tokens are tenant-scoped. A token created for one tenant cannot be used on another tenant path.
- API tokens belong to the authenticated user that created them, stop working while that user's tenant membership is suspended, and can be revoked later.
- `auth status` verifies the stored token by calling `/api/v1/me`.
- Use `--json` on list/create/import commands if you want machine-readable output.

### Practice tasks

```sh
go run ./cmd/oa tasks boards
```

Use `oa tasks list --query 'board_id=<uuid>&limit=50'` for a board or `oa tasks deadlines --query 'period=overdue'` for personal deadlines. Responses use the API's JSON shape. Supply identifiers via `--task-id`, `--matter-id`, `--board-id`, `--column-id` or `--template-id` as appropriate.

- Task operations: `list`, `matter-list`, `get`, `create`, `update`, `history`, `deadlines`.
- Board administration: `boards`, `create-board`, `update-board`, `columns`, `create-column`, `update-column`, `delete-column`. Include a `handoff` in the column JSON body to assign a member or queue an agent when a task enters the column. An agent requires `handler_id`, `review_column_id`, `next_column_id` and `back_column_id`. Use `instructions` for the drafting prompt. Send `"handoff":{}` to remove a handoff.
- Templates: `templates`, `create-template`, `update-template`, `apply-template`.
- Starter templates: `starters` lists the shipped boards; `install-starter --key <key>` copies one into the firm as a board, stages and task template.

Write commands accept the documented API object with `--body`. For example, `oa tasks update --task-id <uuid> --body '{"due_date":null}'` clears a due date.

Use `oa matters workspace` to list accessible matter summaries and `oa matters set-metadata --matter-id <uuid> --body '<JSON>'` to set workspace fields. `oli matters create-sample` creates the firm's sample client and matter; `--template-id` also applies a task template. Use `oa tasks list --query 'needs_my_review=true'` to find reviews for the signed-in user. Use the access token from `oa auth login` in `OA_API_TOKEN` for personal review queues and decisions. List stage tasks with `oa tasks matter-list --matter-id <uuid> --query whole_matter=true`. The review commands take the task ID and use the same version checks as the board.

```sh
oa tasks review --task-id <uuid>
oa tasks submit-draft --task-id <uuid> --body '{"expected_version":0,"body":"Synthetic draft","source_refs":["Client instructions"],"review_column_id":"<uuid>","approved_column_id":"<uuid>","changes_column_id":"<uuid>"}'
oa tasks decide --task-id <uuid> --body '{"version":1,"decision":"approve"}'
```

### Workspace files

List files across your accessible destinations or filter the list to one matter, task or invoice. Downloads write the original bytes to standard output. Sharing grants the destination's audience access to an existing file and requires explicit confirmation.

```sh
go run ./cmd/oa files list
go run ./cmd/oa files list --scope matter --scope-id "$MATTER_ID"
go run ./cmd/oa files upload --scope matter --scope-id "$MATTER_ID" --file lease.pdf
go run ./cmd/oa files download --file-id "$FILE_ID" > lease-copy.pdf
go run ./cmd/oa files share --file-id "$FILE_ID" --scope task --scope-id "$TASK_ID" --confirm
go run ./cmd/oa files unshare --file-id "$FILE_ID" --scope task --scope-id "$TASK_ID"
```

## Agent members

Owners and admins can manage non-login workspace members. Revocation preserves attribution for earlier work. Only the owner can change the workspace pause switch.

```sh
go run ./cmd/oa agent list
go run ./cmd/oa agent create --body '{"name":"Drafting agent"}'
go run ./cmd/oa agent rename --agent-id "$AGENT_ID" --body '{"name":"Intake agent"}'
go run ./cmd/oa agent pause --body '{"paused":true}'
go run ./cmd/oa agent pause --body '{"paused":false}'
go run ./cmd/oa agent credentials --agent-id "$AGENT_ID"
go run ./cmd/oa agent issue-credential --agent-id "$AGENT_ID"
go run ./cmd/oa agent revoke-credential --agent-id "$AGENT_ID" --credential-id "$CREDENTIAL_ID"
go run ./cmd/oa agent runs --agent-id "$AGENT_ID"
go run ./cmd/oa agent revoke --agent-id "$AGENT_ID"
```

The issue command prints the runner secret once. Credential listings expose its ID and expiry.

### Run a drafting agent

Configure the workspace AI provider and connect an agent to a board column. Issue a runner credential for that agent in **Team → Agents**. Supply the copy-once secret through the process environment. In an interactive Bash session, enter the credential at the prompt.

```sh
read -rs -p 'Runner credential: ' OA_AGENT_RUNNER_TOKEN; echo
export OA_AGENT_RUNNER_TOKEN
oli agent run --base-url https://linchpin.example.com
```

The command accepts `OA_BASE_URL` as its API address and polls every 30 seconds. Use HTTPS for a remote API or HTTP on loopback during local development. Linchpin loads the assigned task and accessible documents and calls the workspace provider. The runner submits the returned draft for human review using the task's current draft version. Logs contain run and task IDs and status.

Stop with Ctrl+C or SIGTERM. The runner cancels its in-flight HTTP request and attempts a terminal update before exiting. A transient task read is retried once. Generation and submission are sent once because repeating them after a lost response could incur another provider charge or submit a second draft.

## Finance tax codes

Build the EE CLI with `make build-ee-cli` and put `bin/ee` on your PATH.

These commands require the Finance module in the configured workspace.
Listing requires report access. Creating, updating and setting defaults require permission to manage Finance settings.

<!-- Begin EE CLI examples -->

```bash
oli taxcodes list --include-inactive --json
oli taxcodes defaults
oli taxcodes create --code HST13 --name "HST 13%" --kind TAXABLE --rate 13
oli taxcodes update --id <tax-code-id> --rate 13.5 --rate-effective-from 2027-01-01
oli taxcodes set-account-default --account-id <account-id> --tax-code-id <tax-code-id>
oli taxcodes set-contact-default --contact-id <contact-id> --clear
```

<!-- End EE CLI examples -->
