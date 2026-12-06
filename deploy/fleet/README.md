# Release fleet: update the owner's own servers on release

When a **stable** release is published (`vX.Y.Z`), the `fleet` job in `.github/workflows/release.yml` updates each server in `LINCHPIN_FLEET`, one at a time and in order. It stops at the first failure, and servers after a failure are left on their current version. Each server is updated by its own `/opt/linchpin/update.sh`, which:

- backs up the database first;
- checks the release files against their checksums;
- pins the release's image digests;
- waits for Linchpin to come back up.

Release candidates never reach this job. A candidate must pass on the demo ([deploy/demo](../demo/README.md)) before a stable tag can exist, so demo is always first.

This covers the owner's own servers only. Firms' self-hosted instances are not in the fleet, because nobody else should hold access to a firm's server.

## How the job reaches a server

The CI runners can't reach the servers directly. For each run, the job:

1. joins the tailnet as an ephemeral node tagged `tag:linchpin-ci`;
2. connects to each server with Tailscale SSH as the `linchpin-deploy` user;
3. runs exactly one command as root, `sudo /usr/local/sbin/linchpin-fleet-update X.Y.Z`, sending the release's `images.env` on standard input;
4. logs out of the tailnet at the end.

No SSH key is stored in GitHub. On each server, sudo lets `linchpin-deploy` run only that command. The command:

- accepts only a stable version number;
- never moves a server backwards. It refuses a version older than the installed one, so a re-run or a mistake can't roll a server back across database migrations;
- skips a server already on that version (exit code 10), without another backup or restart;
- refuses an `images.env` over 4096 bytes instead of cutting it short.

Each server gets 30 minutes. A server that hangs counts as failed, and the rollout stops there.

## One-time setup

### 1. Tailscale (admin console)

1. Tag each fleet server `tag:linchpin-server`.
2. In the tailnet policy file, add the tags, a network rule and an SSH rule:

   ```jsonc
   "tagOwners": {
     "tag:linchpin-ci":     ["autogroup:admin"],
     "tag:linchpin-server": ["autogroup:admin"]
   },
   // in "grants" (or the equivalent "acls" entry):
   { "src": ["tag:linchpin-ci"], "dst": ["tag:linchpin-server"], "ip": ["tcp:22"] },
   // in "ssh":
   { "action": "accept", "src": ["tag:linchpin-ci"], "dst": ["tag:linchpin-server"], "users": ["linchpin-deploy"] }
   ```

3. Create an OAuth client with the `auth_keys` write scope, limited to `tag:linchpin-ci`.

Tailscale SSH must be on for each server (`tailscale set --ssh`).

### 2. GitHub (`lawyerlabs/linchpin` settings)

1. Create an environment named `fleet`. To approve each rollout by hand, add yourself as a required reviewer.
2. Add the OAuth client to that environment as two secrets, `TS_OAUTH_CLIENT_ID` and `TS_OAUTH_SECRET`.
3. Add a **repository** variable `LINCHPIN_FLEET`: the servers' tailnet names, one per line, in update order. Lines starting with `#` are ignored.

   ```
   # least important first
   linchpin-test
   linchpin-hosted
   ```

   It must be a repository variable, not an environment variable, because the job checks it before the environment loads. While it is unset or empty, the job is skipped.

### 3. Each server

The server must already run Linchpin from `/opt/linchpin` (installed with `install.sh`) and have been updated by hand at least once. `linchpin-fleet-update` refuses an install without a backup password, because `update.sh` would print the new password into the workflow log. It also refuses one whose `LINCHPIN_VERSION` is not a release number, because it can't then tell an update from a downgrade. Then, from a checkout of this repository:

```bash
sudo useradd --system --create-home --shell /bin/bash linchpin-deploy
sudo install -o root -g root -m 0755 deploy/fleet/linchpin-fleet-update /usr/local/sbin/
echo 'linchpin-deploy ALL=(root) NOPASSWD: /usr/local/sbin/linchpin-fleet-update' \
  | sudo tee /etc/sudoers.d/linchpin-fleet >/dev/null
sudo chmod 0440 /etc/sudoers.d/linchpin-fleet
sudo visudo -c
```

## When a rollout stops

- The job summary lists each server as updated or failed.
- The failed server's log shows where `update.sh` stopped. Its pre-update database dump is in `/opt/linchpin/backups/`.
- Fix the cause, then **Re-run failed jobs**. The re-run starts again from the first server. Servers already on this version are skipped and listed as "already on X.Y.Z".
- A server that timed out may still have been mid-update when the connection closed. Check `docker compose ps` in `/opt/linchpin` and its log before re-running.

To add or remove a server, edit `LINCHPIN_FLEET`. To pause every rollout, empty it.
