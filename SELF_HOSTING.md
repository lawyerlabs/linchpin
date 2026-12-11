# Run Linchpin for Your Firm

This guide sets up Linchpin on a private server that your firm rents. Only
people you invite can reach it. No technical background is needed: you will
copy and paste one command and click through a few web pages.

> **Important:** Linchpin is still in development and has not been reviewed for
> live client records. Use it to evaluate the software, and keep your current
> system until you are confident. See
> [Current Product Limits](docs/CURRENT_PRODUCT_LIMITS.md).

## What you will end up with

- Linchpin running on your own server, in a region you choose (for example
  Toronto).
- A private web address like `https://linchpin.your-firm.ts.net` that works
  only on devices you have approved. It is not on the public internet.
- A nightly encrypted backup of your data and uploaded files on the server,
  optionally a second copy in a storage bucket in Toronto, and a weekly or daily
  snapshot of the whole server kept by the hosting company.

## Before you start

**Time:** about 30 minutes.

**You need:**

- An email account to sign up for two services.
- A credit card for the server: about **$20 USD a month** with server backups
  and the off-site backup bucket (about $15 without the bucket). Prices were
  checked in December 2026; check DigitalOcean's pricing pages for today's.
- The computer you will use Linchpin from.

**Two services you will sign up for:**

| Service | What it does | Cost |
|---------|--------------|------|
| [Tailscale](https://tailscale.com) | Private network. Lets your staff's devices reach the server, and nobody else's. | Free for small teams |
| [DigitalOcean](https://www.digitalocean.com) | Rents you the server, and stores the off-site backup copy. Any provider that offers Ubuntu servers works; this guide uses DigitalOcean as the example. | 2 GB server about $12 a month, server backups 20% (weekly) or 30% (daily) of that, backup bucket $5 a month |

Keep a notes file open as you go. You will copy a few things into it.

---

## Step 1: Set up your private network (Tailscale)

1. Go to [tailscale.com](https://tailscale.com) and click **Get started**. Sign
   up with your firm's Google or Microsoft account.
2. When asked, install Tailscale on **this computer** and sign in. Your
   computer is now on your firm's private network (your "tailnet").
3. Turn on secure web addresses:
   1. In the Tailscale admin page, open **DNS**.
   2. Make sure **MagicDNS** is on.
   3. Under **HTTPS Certificates**, click **Enable HTTPS**.
4. Create a key so the server can join your network:
   1. Open **Settings → Keys**.
   2. Click **Generate auth key**.
   3. Leave **Reusable** and **Ephemeral** off. Turn **Pre-approved** on if you
      see it.
   4. Click **Generate key** and copy the key (it starts with `tskey-auth-`)
      into your notes file.

> Treat this key like a password. Anyone with it can add a machine to your
> network. It is used once, during installation.

## Step 2: Rent a server (DigitalOcean)

1. Go to [digitalocean.com](https://www.digitalocean.com) and create an account.
2. Click **Create → Droplets**.
3. Choose these settings:

   | Setting | Choose |
   |---------|--------|
   | Region | **Toronto** (or the region closest to your firm) |
   | Image | **Ubuntu 24.04 (LTS)** |
   | Size | **Basic → Regular**, **2 GB RAM** or more |
   | Backups | **Enable automated backups** (weekly or daily) |
   | Authentication | **Password** — choose a strong one and save it in your password manager |
   | Hostname | `linchpin` |

4. Click **Create Droplet** and wait about a minute until it shows a green dot.

## Step 3: Install Linchpin

1. Click your new droplet, then click **Console** (top right). A black window
   opens in your browser. This is where you paste the command.
2. Copy this command, paste it into the console, and press **Enter**:

   ```bash
   curl -fsSL https://github.com/lawyerlabs/linchpin/releases/latest/download/install.sh | bash
   ```

   > To paste in the console, use **Ctrl+Shift+V** (Windows) or **Cmd+V**
   > (Mac), or right-click and choose **Paste**.

3. The installer first shows your **backup password** under
   **STORE THIS NOW**. Save it in your firm's password manager before you press
   **Enter**. Every backup is encrypted with it. If the server is ever lost, you
   need it to restore your data, and nobody else (including Linchpin) can
   recover it. It is not shown again.

4. The installer then asks a few questions:

   | Question | Answer |
   |----------|--------|
   | Tailscale auth key | Paste the `tskey-auth-…` key from your notes |
   | Server name | Press **Enter** to accept `linchpin`, or type another short name |
   | Off-site backup | **1** if you have set up a DigitalOcean Spaces bucket (see [Off-site backup](#off-site-backup-to-digitalocean-spaces)), then its name and access key. **3** to skip it for now. |
   | Email | **1** for Cloudflare or **2** for another provider if you have followed [Email](#email), then its details. **3** to skip it for now. |

5. Wait 3–5 minutes. The installer takes a first backup to check that backups
   work. When it finishes, it prints your firm's address, for
   example:

   ```text
   Linchpin is ready: https://linchpin.your-firm.ts.net
   ```

   Copy that address into your notes. You can close the console.

The installer creates its own passwords for the database and sign-in system and
keeps them on the server. You never need to see them. The backup password is
the only one you keep.

If you skipped off-site backup, the installer ends with a warning that every
backup is on the server. You can add off-site backup later by following
[Off-site backup](#off-site-backup-to-digitalocean-spaces) and running the
install command again only if existing secrets are intact. If a secret was
lost from an existing installation, follow [Updating](#updating) to restore
its original value first.

## Step 4: Create the owner account

1. On the computer where you installed Tailscale, open the address from Step 3.
2. You will see **Create Owner Account**. Enter your name, your firm's name,
   your email, and a strong password.
3. **Set up your firm** opens. It has three short steps: you and your firm
   (name, licence, firm type, province, size), your practice (practice areas
   and an optional starter board), and an optional sample matter.
   If your install is set up to unlock the AI assistant, an optional
   **Unlock AI** step appears too.
   Each step is saved when you click **Continue**. To stop, click **I'll
   finish this later**. Today then shows **Resume setup** until you finish.

The first account created becomes the **owner**. After that, sign-up switches
off. Everyone else joins by invitation (Step 5).

> Create the owner account right away. Until it exists, anyone on your Tailscale
> network who opens the address could create it instead.

## Step 5: Add your staff

Each person needs two things: access to your private network, and a Linchpin
account.

1. **Network access:** In the Tailscale admin page, open **Users → Invite
   users** and enter their email. They install Tailscale on their computer and
   accept the invite.
2. **Linchpin account:** In Linchpin, open **Settings → Users**, invite them by
   email, and pick their role:

   | Role | Can |
   |------|-----|
   | Owner | Everything, including firm settings and users |
   | Admin | Manage users and day-to-day setup |
   | Accountant | Work on matters, tasks, contacts and files, without managing users or firm settings |
   | Viewer | Look only |

3. Send them your firm's address. It only opens on devices signed in to
   Tailscale.

An outside accountant needs the same two steps. There is no public link.

## Email

Linchpin sends staff invitations by email. It uses your firm's own email
provider, from an address on your firm's domain (for example
`office@yourfirm.ca`). Until you set it up, nothing is sent: Linchpin shows each
invitation as a link you send yourself, and the installer ends with a note
saying so.

Any provider that offers SMTP works: Microsoft 365, Google Workspace, Brevo and
others. This guide uses Cloudflare as the example. Your firm creates and keeps
its own Cloudflare account and key; nobody else needs them.

> Cloudflare Email Sending was in beta when this guide was written (December
> 2026). Sending to any address needs the Workers Paid plan, about $5 USD a
> month including 3,000 emails. On the free plan it sends only to addresses you
> have verified. Check Cloudflare's pricing page for today's terms.

### Set up Cloudflare Email Sending

1. Your firm's domain must use Cloudflare for its DNS. If it does not yet, sign
   up at [cloudflare.com](https://www.cloudflare.com) and follow **Add a
   domain**.
2. In the Cloudflare dashboard, open **Email Service → Email Sending** and
   onboard your domain. Let Cloudflare add the DNS records it suggests. They
   prove to other mail servers that your mail is genuine.
3. Create a key for Linchpin:
   1. Open **My Profile → API Tokens → Create Token → Create Custom Token**.
   2. Give it one permission: **Email Sending: Edit**, limited to your firm's
      account.
   3. Click **Create Token** and copy it into your notes file.
4. Run the install command from [Step 3](#step-3-install-linchpin) again. When
   it asks about email, choose **1**, then paste the token and enter the
   address to send from and the sender name (for example your firm's name).

Treat the token like a password. The installer keeps it on the server and never
prints it.

### Another provider

Choose **2** when the installer asks about email, then enter the SMTP server,
port, username and password your provider gives you. Port **465** connects
encrypted from the start; port **587** switches to encryption after
connecting. Both are encrypted.

### Change email settings later

The installer keeps existing email settings. To change them, edit the lines
starting with `SMTP_` in `/opt/linchpin/.env` on the server, then run the
install command again only if existing secrets are intact. Restore any lost
original secrets first as described in [Updating](#updating).

---

## Backups

Linchpin backs up every night at 3:00 a.m. (Toronto time). Each night it saves
a copy of the database, then puts the database copies, the uploaded files (such
as matter documents) and the server's settings file into an **encrypted
backup**. Only someone with your backup password can read it.

| Backup | What it holds | Where | When | Kept for |
|--------|---------------|-------|------|----------|
| Database copy | The database | On the server, `/opt/linchpin/backups` | Every night, and before each update | 30 days |
| Encrypted backup, on the server | Database copies, uploaded files, settings | On the server, `/opt/linchpin/backups/restic` | Every night, and before each update | Last 14 days, then one a week for 8 weeks, then one a month for 12 months |
| Encrypted backup, off-site (optional) | The same | Your Spaces or S3 bucket | Every night, and before each update | The same |
| DigitalOcean server snapshot | The whole server | DigitalOcean | Weekly or daily | Set by DigitalOcean |

The backups on the server protect against mistakes inside Linchpin. The server
snapshot protects against the server failing. Only the **off-site** backup
survives losing the server or the DigitalOcean account, because it is a separate
copy that is not part of the server. **Without it, no copy of your data exists
off the server.**

The settings file `/opt/linchpin/.env` holds the server's private keys,
including the one that unlocks provider keys saved in Linchpin and your backup
password. The encrypted backups include it.

If the last backup failed or is overdue, Linchpin shows a warning banner to
owners and admins, with a link back to this section.

## Off-site backup to DigitalOcean Spaces

Spaces is DigitalOcean's storage service. Using it keeps the off-site copy with
the same company and the same bill as your server, and in Canada. It takes
about 10 minutes.

**Cost:** $5 a month, which includes 250 GiB of storage and 1,024 GiB of
downloads. A small firm's backups usually fit well inside that. Beyond it,
storage is $0.02 per GiB a month. (Checked December 2026; see
[Spaces pricing](https://docs.digitalocean.com/products/spaces/details/pricing/).)

1. **Create the bucket.** In DigitalOcean, click **Create → Spaces Object
   Storage**.

   | Setting | Choose |
   |---------|--------|
   | Region | **Toronto (TOR1)** |
   | Storage type | **Standard** |
   | CDN | **Off** |
   | Name | something like `yourfirm-linchpin-backups` (lowercase letters, numbers and dashes) |

   Click **Create a Spaces Bucket**. Don't make any files public; the backup
   doesn't need it.

2. **Create a key that can only reach this bucket.** Open **Spaces Object
   Storage → Access Keys → Create Access Key**. Choose **Limited Access**, pick
   your new bucket, and give it **Read/Write/Delete**. Copy the **Access Key ID**
   and the **Secret Key** into your notes. The secret is shown only once.

   The backup needs delete permission to tidy up old backups. Don't use a
   **Full Access** key: it can reach every bucket in your account.

3. **Tell Linchpin.** Run the install command from Step 3 again (or, on a new
   server, during Step 3). For an existing installation, first confirm its
   original secrets are intact; see [Updating](#updating) if one is missing.
   Choose **1**, then paste the bucket name, the Access Key ID and the Secret Key. The installer makes a test backup. If the bucket
   or key is wrong, it says so, keeps backing up on the server only, and you can
   run it again.

4. Delete the key from your notes once it works. It stays on the server in
   `/opt/linchpin/.env`.

**What this does not protect against.** Spaces cannot lock files against
deletion (it has no "Object Lock"; DigitalOcean's
[S3 compatibility list](https://docs.digitalocean.com/products/spaces/reference/s3-compatibility/)
doesn't include it). The server holds a key that can delete from the bucket, so
someone who breaks into the server could delete the off-site backups too. The
server snapshots at DigitalOcean are a separate layer. If your firm needs
backups that nobody can delete for a set time, use Amazon S3 instead (next
section).

> **Optional, for technical helpers:** Spaces can keep old versions of files
> (bucket versioning), which helps undo accidents. It can only be switched on
> through the Spaces API, for example
> `aws s3api put-bucket-versioning --bucket <bucket> --versioning-configuration Status=Enabled --endpoint-url https://tor1.digitaloceanspaces.com`.
> It does not stop a hacked server from deleting backups, and old versions count
> toward your storage. The installer does not turn it on.

## Alternative: Amazon S3 (backups that can't be deleted)

Amazon S3 can lock each backup file for a set time (**Object Lock**), so not
even a key stored on the server can delete it early. This setup is for whoever
supports your installation; it takes about 20 minutes in the AWS console.

1. **Create the bucket** in **S3 → Create bucket**:
   - Region **Canada (Central) `ca-central-1`**, so the data stays in Canada.
   - **Block all public access:** on (the default).
   - **Bucket Versioning:** enable.
   - **Object Lock:** enable (under Advanced settings). Then, in the bucket's
     **Properties → Object Lock**, set a default retention of **Governance**
     mode, **30 days**.
   - Storage class: keep **S3 Standard**. Don't use Glacier classes: the backup
     reads its index files often.
   - Recommended: a lifecycle rule that deletes **noncurrent versions** after
     about 35 days, so files the backup has tidied away stop costing money once
     their lock ends.

2. **Create an IAM user** (IAM → Users → Create user, no console access) with
   this inline policy, replacing `BUCKET` with your bucket name. Then create an
   access key for it (**Security credentials → Create access key → Application
   running outside AWS**).

   ```json
   {
     "Version": "2012-10-17",
     "Statement": [
       {
         "Effect": "Allow",
         "Action": ["s3:ListBucket"],
         "Resource": "arn:aws:s3:::BUCKET"
       },
       {
         "Effect": "Allow",
         "Action": ["s3:GetObject", "s3:PutObject", "s3:DeleteObject"],
         "Resource": "arn:aws:s3:::BUCKET/*"
       }
     ]
   }
   ```

   The backup deletes files when it tidies up old backups. With versioning and
   Object Lock, a delete only hides the file: the locked version stays until
   the 30 days are up. The policy doesn't include
   `s3:BypassGovernanceRetention`, so this key can't remove locked versions.

3. **Tell Linchpin:** confirm existing secrets are intact before rerunning the
   installer; see [Updating](#updating) if one is missing. Run the install command
   again, choose **2**, and enter `s3:s3.ca-central-1.amazonaws.com/BUCKET`, then
   the access key ID and secret.

**Cost (estimate; check [AWS pricing](https://aws.amazon.com/s3/pricing/)):** in
`ca-central-1`, S3 Standard storage is about $0.025 per GB a month, and uploads
cost about $0.0055 per 1,000 requests (December 2026). For a firm with 20 GB of
backups, that is roughly $0.50–$2 a month, plus the extra storage held by locked
versions. Downloading data for a restore is charged separately.

Backblaze B2 also offers Object Lock and works the same way through its S3
address. This guide doesn't cover its setup.

### Restoring

- **The server is broken or a change went badly:** In DigitalOcean, open your
  droplet → **Backups** → pick a date → **Restore Droplet**. Everything returns
  to how it was on that date, and any work entered since is lost.
- **You need data back from a specific night:** Contact whoever supports your
  installation. The nightly copies are on the server in `/opt/linchpin/backups`,
  and the encrypted backups in `/opt/linchpin/backups/restic` and your off-site
  bucket. Restoring them needs your backup password.

## Updating

When a new version is announced:

1. Open your droplet's **Console** in DigitalOcean.
2. Paste and press **Enter**:

   ```bash
   curl -fsSL https://github.com/lawyerlabs/linchpin/releases/latest/download/update.sh -o /opt/linchpin/update.sh && bash /opt/linchpin/update.sh
   ```

This fetches the newest updater first, so the update always runs with the
latest fixes. The update takes a fresh backup (a database copy, then an
encrypted backup of everything), then installs the newest
release. To install a particular version instead, put it at the end of the
command, for example `bash /opt/linchpin/update.sh 0.2.0`.
Linchpin is unavailable for a minute or two. Updates never install themselves,
so pick a quiet time.

The updater locks this installation until it exits. It checks Docker/Compose,
required secrets, database readiness and at least 1 GiB free disk before downloading
and pulling a staged release. Allow additional space for your database dump and
images. After the updater starts, a preflight failure leaves release settings
and services unchanged; it may create a lock file and a receipt in `receipts/`.
The download command above replaces `update.sh` before preflight begins. A pull
failure also leaves the installed release and settings alone.

**If the update stops with "Required secret ... is missing or empty":**

1. **Stop.** Do not run `install.sh` to fix this. Each run fills any secret that is
   missing or empty, not only on first setup. Running it on a `.env` that lost a
   key would create a new key, and old provider keys and backups would then be
   unreadable. Do not retry the update with a new `.env` either.
2. **Find the original `.env`.** Look for your secure copy: the one kept with
   your backups, your operator's records, or a copy from before the problem.
   Use a copy from before the secret went missing.
3. **Restore only the missing original values.** Keep the current `.env` and
   release settings; do not replace them wholesale with an older backup. Before
   editing `/opt/linchpin/.env`, run `chmod 600 /opt/linchpin/.env` and
   `chown root:root /opt/linchpin/.env`. In a secure editor, restore the missing
   values from the original copy without changing other settings.
4. **Check without printing values.** Run
   `grep -E '^(DB_PASSWORD|JWT_SECRET|CREDENTIALS_MASTER_KEY|RESTIC_PASSWORD)=.' /opt/linchpin/.env | cut -d= -f1`.
   All four names should appear. Confirm restored values match the original
   copy; this command checks presence, not identity or validity. Don't paste
   the file or its values into chat, tickets, or screenshots.
5. **Retry with the intended version pinned.** Run
   `bash /opt/linchpin/update.sh VERSION` with the version you originally
   intended to install (for example `0.2.0`). Without a version argument, the
   updater selects the newest release again, which may have changed. If the
   secret check still fails, stop and escalate.

**If no original copy exists,** stop and escalate to your operator or support
contact now. Give them only the message above, not the `.env` contents. Do not
replace the secret yourself. A replacement cannot decrypt the old data. If
`RESTIC_PASSWORD` is the missing key, the encrypted backups can't be opened
without the original password. Your firm's password manager may hold it.

The old API stops before a separate migration runs. Only a successful migration
permits API/frontend startup; exactly one running API container is required.
Receipts live in `/opt/linchpin/receipts/` (owner-only), with migration output in
separate `.migration.log` files. Logs can contain sensitive details; do not share
those files as sanitized receipts.

- **Preflight/pull failure:** fix the reported cause, then retry the same release.
- **Migration failure:** the API stays stopped and installed release settings stay
  unchanged. Keep the receipt, migration log and pre-update dump. Review migration
  state with your operator before retrying the same release; a failed migration
  may have applied some changes. Do not start old code or downgrade automatically.
- **Startup failure:** migration may already have succeeded. Keep the new settings
  and inspect health/logs before retrying. Restore or downgrade only after an
  operator establishes schema compatibility and approves any potential data loss.
- **Encrypted backup failure:** the existing warning-and-continue policy remains;
  the receipt records the failure and the database dump remains available. Firm
  approval of a blocking policy is still needed. Backup freshness enforcement is
  explicitly pending a firm-approved threshold, recorded as TODO in each receipt.

## If something goes wrong

| Problem | Try this |
|---------|----------|
| The address won't open | Make sure Tailscale is on (its icon shows **Connected**) on the device you are using. |
| It worked before but now won't open | In DigitalOcean, check the droplet has a green dot. If not, click **Power on**. |
| Still not opening | Open the droplet **Console** and paste `cd /opt/linchpin && docker compose ps`. [Ask for help](#getting-help) and include a screenshot. |
| A staff member can't open it | Check they accepted the Tailscale invite and their device shows in the Tailscale **Machines** list. |
| Forgot your Linchpin password | Ask another owner or admin to reset it. If you are the only owner, [ask for help](#getting-help). |
| Installer stopped with an error | Retry only if existing secrets are intact. If a secret was lost or is missing from an existing installation, follow [Updating](#updating) to restore its original value; do not rerun the installer. Otherwise retry, and [ask for help](#getting-help) if it fails again. Redact secrets from screenshots. |

### Getting help

If someone set up Linchpin for you, ask them first. Otherwise, open an issue at
[github.com/lawyerlabs/linchpin/issues](https://github.com/lawyerlabs/linchpin/issues).
When the installer or updater says to send a screenshot to your support contact,
this is where it goes. Issues are public, so never include passwords, keys
(`tskey-auth-…`, access keys, tokens), your backup password or client
information. Cover them in screenshots before you post.

## Removing Linchpin

To stop paying and delete everything, destroy the droplet in DigitalOcean
(**Droplet → Destroy**). This permanently deletes your Linchpin data and the
backups on the server. An off-site bucket is not deleted with the droplet;
delete it separately in **Spaces Object Storage** if you no longer need it.
Export any reports you need first.

## For technical readers

The install command sets up Docker and runs the compose stack in
`/opt/linchpin`. That stack runs a Tailscale container that serves HTTPS on the
tailnet, with no host ports exposed. Uploaded files live in the
`linchpin_documents` Docker volume, mounted at `DOCUMENTS_DIR`
(`/app/data/documents`) in the API container.

- **Releases, not `main`:** `install.sh` and `update.sh` download
  `docker-compose.yml`, `serve.json` and `update.sh` from a GitHub release and
  check them against that release's `SHA256SUMS` before changing anything.
  `.env` pins `LINCHPIN_VERSION` to the release, so the images match the
  compose file. To check the installer itself before running it, download
  `install.sh` and `SHA256SUMS` from the release page and run
  `sha256sum -c --ignore-missing SHA256SUMS`.
- **Secrets:** the installer generates `DB_PASSWORD`, `JWT_SECRET`,
  `CREDENTIALS_MASTER_KEY` and `RESTIC_PASSWORD` in `.env` when missing and never
  replaces an existing value. The updater never generates secrets; it refuses to
  run unless all four exist. `RESTIC_PASSWORD` is printed once, in the run that
  creates it. `CREDENTIALS_MASTER_KEY` encrypts saved provider keys; the backups
  include `.env` for that reason.
- **Backups:** the `backup` service runs the
  `ghcr.io/lawyerlabs/linchpin/backup` image (`pg_dump` 16 and restic).
  It backs up `/backups` (database dumps), `/documents` (the documents volume,
  mounted read-only) and `/settings/.env` into the restic repository
  `./backups/restic`, and into `RESTIC_S3_REPOSITORY` when set
  (`AWS_ACCESS_KEY_ID` and `AWS_SECRET_ACCESS_KEY` hold its key). It writes
  `status.json` to the `backup_status` volume, which the API reads through
  `BACKUP_STATUS_FILE`. `BACKUP_TIME` and `BACKUP_TZ` in `.env` change the
  schedule. The installer also accepts `LINCHPIN_OFFSITE=spaces|s3|none` with
  `SPACES_BUCKET` or `RESTIC_S3_REPOSITORY` and the two key variables, for
  installs without prompts. Repository layout and snapshot paths:
  [`deploy/selfhost/backup/README.md`](deploy/selfhost/backup/README.md).
- **Passkeys:** `WEBAUTHN_RP_ID` and `WEBAUTHN_RP_ORIGINS` come from `APP_HOST`.
  Passkeys belong to that address, so if it changes, staff enroll them again.
- **Licensing:** release images always use the official licensing authority,
  which signs module receipts such as the AI assistant unlock. They include the
  assistant, locked until an admin unlocks it by email, and Finance (Beta),
  locked until the workspace has a paid entitlement. Setting `LINCHPIN_LICENSING_URL` or `LINCHPIN_LICENSING_PUBLIC_KEY`
  stops a release image starting; only test and developer builds accept them.
  The installation ID and installation token are generated and stored in the
  database on first start. To turn on Finance, a workspace owner or admin pastes
  the activation code under Settings → Modules. Set `LINCHPIN_INSTALLATION_TOKEN`
  (at least 32 characters) only to keep a token an install already uses; when
  set, it wins over the stored one. How installs use the authority:
  [Licensing authority](docs/licensing-authority.md).

For environment variables and other deployment options, see
[Deployment](docs/DEPLOYMENT.md).
