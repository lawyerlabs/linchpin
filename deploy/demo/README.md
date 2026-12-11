# Public demo

Separate compose project (`linchpin-demo`) served at `https://linchpin.lawyerxlabs.com` through a Cloudflare Tunnel. It has its own database volume and never touches the local books stack.

## One-time setup

1. In Cloudflare Zero Trust, go to **Networks > Tunnels > Create a tunnel** and choose **Cloudflared**. Copy the token.
2. Add two public hostname rules to the tunnel, in this order:

   | Hostname | Path | Service |
   |----------|------|---------|
   | `linchpin.lawyerxlabs.com` | `^/api/` | `http://api:8080` |
   | `linchpin.lawyerxlabs.com` | *(empty)* | `http://frontend:3000` |

3. Create the env file and fill in the secrets:

   ```bash
   cp deploy/demo/.env.example deploy/demo/.env
   ```

## Run

```bash
docker compose -f deploy/demo/docker-compose.yml --env-file deploy/demo/.env up -d --build
docker compose -p linchpin-demo logs -f reset   # first reset seeds the demo data
```

Log in with `demo1@example.com` through `demo4@example.com`, password `demo12345`. Data resets every hour.

## What `DEMO_PUBLIC=true` changes

- Rate limiting stays on. Plain `DEMO_MODE` turns it off for E2E.
- `POST /api/v1/auth/register` returns 403.
- `/api/demo/reset` accepts the secret only in the `X-Demo-Secret` header, not in `?secret=`.
- Demo users are not instance operators, so they cannot install plugins, manage registries or see backup status. Without `DEMO_PUBLIC`, the reset makes them operators so E2E can cover those pages.

## Select a pinned release candidate

Run `deploy/demo/install-candidate-tools /absolute/path/to/app-linchpin` on the existing demo host as the deployment user. The host uses Docker Compose and Buildx, registry credentials with GHCR pull access, gh with repository read and commit-status write access, jq, Node, npm and Chromium system libraries. Reinstall the tools after controller or probe changes.

After the candidate Release workflow succeeds, select the published tag explicitly:

```sh
LINCHPIN_CHECKOUT=~/sites/app-linchpin ~/.local/share/linchpin-promotion/deploy-candidate vX.Y.Z-rc.N
```

The command verifies the tag is a green dev commit, resolves the two registry manifests, checks their revision labels, backs up the demo database, migrates and deploys by digest. The public authenticated probe must succeed before the host records `linchpin/demo/vX.Y.Z-rc.N` with the fingerprint of the exact pair. Later dev merges and other RC tags leave the demo on the selected pair.

Inspect `~/.local/state/linchpin-demo/releases/vX.Y.Z-rc.N/` for the pinned images and pre-migration dump. Retry a failed smoke with the same command. The host-level `migration-in-progress` marker holds further deployments after an interrupted migration or rollout. Clear it after reconciling the database and containers.
