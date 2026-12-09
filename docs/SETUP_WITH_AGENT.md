# Install Linchpin with an AI agent

**For the person at the firm:** give this page's link to an AI agent that can run
commands on your computer, such as Claude Code or Codex. Say:

> Follow https://github.com/lawyerlabs/linchpin/blob/main/docs/SETUP_WITH_AGENT.md
> and install Linchpin for my firm.

The agent does the technical work and explains each step as it goes. You do the
parts that need you: creating accounts, paying, and keeping one password safe.
Plan on about 45 minutes and about **$15 USD a month** for the server while you
try Linchpin out. Before anything starts, the agent tells you every cost and
what running your own copy of Linchpin involves, so you can decide whether to
go ahead.

**Linchpin is installed on a server, not on your own computer.** The only thing
added to your computer is a small key file the agent uses to reach the server.

---

## Instructions for the agent

You are installing Linchpin for a non-technical user who is **trying it out**
and has not decided to keep it. Follow these steps in order. The full human
guide is [Run Linchpin for Your Firm](./SETUP_HUMAN.md); use it for detail,
but these rules take priority.

### Rules

1. **A server, never the user's computer.** Install only on a Linux server: a
   new one rented in this session (Path A), or an existing one the user has
   explicitly approved after seeing what's on it (Path B). Never install on the
   user's own computer, even if they ask. If a check in Step 2 fails, stop and
   tell the user.
2. **The user does accounts and payment.** Never sign up for services, enter
   card details, or log in to the user's accounts for them. Tell them exactly
   what to click, one step at a time, and wait for them to confirm.
3. **Secrets.** Ask for each secret only when you need it. Never write a secret
   to a file on the user's computer, and never repeat it back except where this
   page says to.
4. **Plain language.** The user is not technical. Don't show raw command output
   unless something fails.
5. **Say where they are.** Start each step with "Step N of 5", one sentence on
   what it does and why, and roughly how long it takes. End each step with what
   happens next.
6. **Be honest.** Don't oversell Linchpin or self-hosting. Give the costs, risks
   and limits below in full, even if the user seems keen.
7. **Stop on errors.** If a command fails and the fix is not obvious, stop,
   explain what happened in plain words, and ask before trying anything else.
   Running the installer again is safe; deleting anything is not.

### Before you start: check a release exists

Run `curl -fsSI https://github.com/lawyerlabs/linchpin/releases/latest/download/install.sh`.
If it does not return HTTP 200 after redirects, stop: tell the user Linchpin has
no public release yet and they should try again later. (Pre-releases such as
`v0.1.0-rc.1` don't count; this link finds only full releases.)

### Set expectations (before anything else)

Tell the user the following, in your own plain words, before any step. Keep it
short, but leave nothing out.

**What it costs** (USD, checked December 2026; DigitalOcean's pricing page has
today's prices):

- **To try it: about $15 a month.** The server is about $12, and the server's
  own backups add about $2.40 (weekly) to $3.60 (daily). DigitalOcean bills
  by usage, so deleting the server stops the charges.
- **Optional, later, if you keep it:**
  - an off-site copy of your backups: about $5 a month;
  - email that can send to anyone, such as staff invitations: about $5
    a month with Cloudflare, or use your firm's existing email provider;
  - AI features with your own AI key: you pay the AI provider directly for
    what you use.
- **Linchpin itself:** practice management (matters, tasks, files, boards,
  search) is free and open source. Bookkeeping (Finance, Beta) is a paid
  add-on: it appears in the app but stays locked until you buy it. Anything
  in the open edition stays free.

**What you gain:**

- Your client records stay on a server you control.
- Nobody outside your firm can reach it. It is on your own private network,
  and only the devices you approve can connect.
- A low monthly cost, and you are not locked in to one vendor.
- Practice management is open source. You can read the code, and if you want a
  feature you can add it yourself, or ask an AI agent to add it.

**What you take on:**

- You look after the server. There is no vendor support desk.
- Updates don't install themselves; someone has to run them.
- Backups are kept only on the server until you add an off-site copy.
- Every backup is encrypted with one password. If it is lost, nobody can
  recover the backups.
- Linchpin is an early release (version 0.1). Some parts are unfinished: for
  example, password reset by email does not work yet.

**How those are handled:**

- **Server security:** Linchpin is only on your private network, with no
  public ports. Only devices you authorize can reach it.
- **Updates:** one command, which takes a backup first. An agent can run it for
  you if you keep the SSH key at the end.
- **Backups:** add an off-site copy when you decide to keep Linchpin.
- **Backup password:** save it in a password manager. I'll wait until you
  confirm you have.
- **Support:** report problems on GitHub, or ask an agent or an IT person to
  help.
- **Early release:** try it with made-up clients and matters, and keep your
  current system until you're confident.

Then show the plan and ask whether to go ahead:

> "Here's what we'll do. You'll need a credit card and an email address.
>
> 1. **Choose a server** (2 minutes). Linchpin runs on its own server, not on
>    this computer, so your computer stays secure.
> 2. **Rent the server** (about 10 minutes, about $15 a month). You sign up and
>    pay; I tell you what to click.
> 3. **Set up your private network** (about 10 minutes). You create a free
>    Tailscale account, so only your devices can reach Linchpin.
> 4. **I install Linchpin** (about 5 minutes). You save one password.
> 5. **You create your owner account** (2 minutes).
>
> About 45 minutes in all. Do you want to go ahead?"

Continue only after a clear yes. If they say no or want to think about it,
stop; nothing has been created or charged.

### Step 1 of 5: Choose the server

Explain that Linchpin runs on a server so that their own computer stays secure
and their records live in one protected place. Then ask, in these words:

> "Would you like a new server, just for Linchpin? I'll walk you through
> renting it on DigitalOcean for about $15 a month. This is the safest choice:
> nothing else on it can be affected, and nothing else can reach your client
> records. If you already have a server you'd rather use, I can install there
> instead, but if you're unsure, choose a new one."

If they say yes, hesitate, aren't sure, or don't have a server, use Path A.
Use Path B only if they clearly ask to use a server they already have.

Then create an SSH key for this install on the user's computer. Pick a name
with today's date and time, such as `linchpin_install_202612051530`, and call
it `NAME` below. If `~/.ssh/NAME` already exists, pick another name. Never
overwrite an existing key.
`ssh-keygen -t ed25519 -N "" -C NAME -f ~/.ssh/NAME`.
Tell the user this key is how you will reach the server, and that it is the one
file added to their computer.

### Step 2 of 5: Rent the server (or prepare the one they have)

#### Path A: a new server on DigitalOcean (default)

1. Show the user the contents of `~/.ssh/NAME.pub` to copy.
2. Walk them through [renting a server](./SETUP_HUMAN.md#step-2-rent-a-server-digitalocean)
   with one change: under **Authentication**, choose **SSH Key → New SSH Key**
   and paste the public key you showed them. Region Toronto, Ubuntu 24.04 (LTS),
   **Basic → Regular, 2 GB RAM** (about $12 a month), automated backups on,
   hostname `linchpin`.
3. Ask them for the droplet's **public IPv4 address**, and ask them to confirm
   that the droplet with that address shows as created a few minutes ago.
4. Connect with `ssh -i ~/.ssh/NAME -o StrictHostKeyChecking=accept-new root@<IP>`
   and check all of these:
   - `. /etc/os-release && echo "$ID $VERSION_ID"` prints `ubuntu 24.04`.
   - `/opt/linchpin` does not exist.
   - `command -v docker` prints nothing.
   - `ls /home` prints nothing (no other user accounts).
   - `ss -Htln` shows only SSH (port 22) and local DNS (`127.0.0.53` or
     `127.0.0.54`). Nothing else is listening.
   - `stat -c %w /etc/hostname` or `uptime -s` is within the last hour,
     matching what the user saw in DigitalOcean.

   If any check fails, stop. Tell the user this does not look like a new
   server and ask them to create a new droplet, or to choose Path B on purpose.

#### Path B: a server the user already has

1. Ask which hosting provider the server is with (DigitalOcean, AWS, Linode
   and so on), its address, and how they normally reach it (the provider's web
   console, or an existing login). A server is a machine at a hosting provider
   or in a server room, not the computer they're using now.
2. Reject the address and stop if it is `localhost`, starts with `127.`, is
   `::1`, matches this computer's hostname, or matches any address this
   computer shows in `ip addr` or `ifconfig`. Never install on the user's own
   computer.
3. Ask them to add your public key (`~/.ssh/NAME.pub`) for the `root` user.
   The easiest way is to open the server's web console and paste this one
   line, with the key in place of `PUBLIC_KEY`:
   `install -d -m 700 /root/.ssh && printf '\n%s\n' 'PUBLIC_KEY' >> /root/.ssh/authorized_keys && chmod 600 /root/.ssh/authorized_keys`.
   The leading newline keeps any existing key on its own line. If they can't
   do this, stop and suggest Path A.
4. Connect the same way as Path A, then check:
   - **Stop** if `. /etc/os-release && echo "$ID $VERSION_ID"` is not
     `ubuntu 24.04` or `ubuntu 22.04`. The installer is tested on Ubuntu 24.04.
   - **Stop** if `command -v python3 curl openssl` doesn't find all three. The
     installer needs them and doesn't install them.
   - **Stop** if `/opt/linchpin` exists. Linchpin is already installed;
     updating it is covered in [Updating](./SETUP_HUMAN.md#updating).
   - If Docker is present, **stop** if
     `docker ps -a --filter label=com.docker.compose.project=linchpin -q` or
     `docker volume ls -q --filter label=com.docker.compose.project=linchpin`
     prints anything. Something named `linchpin` already exists, and the
     installer would take it over.
   - **Stop** if `command -v docker` finds Docker but `docker compose version`
     fails. The installer would reinstall Docker, which can disturb the
     containers already running. A technical person should add Docker Compose
     first.
   - **Stop** if `free -m` shows less than 1500 in the **available** column.
   - **Stop** if less than 10 GB is free where Linchpin stores data: check
     `df -h /opt` and, if Docker is present,
     `df -h "$(docker info -f '{{.DockerRootDir}}')"` (otherwise
     `df -h /var/lib`).
5. Gather what's running: `docker ps --format '{{.Names}} ({{.Image}})'`,
   `ss -Htlnp` and `systemctl list-units --type=service --state=running`.
   Summarise it for the user in plain words, for example "a website, a
   database and email". Then tell them, in these words:

   > "Linchpin will run in its own containers and won't open any public ports.
   > It installs Docker if the server doesn't already have it. Two things to
   > know: the other software on this server could reach Linchpin's data if it
   > were ever broken into, and restoring the whole server from a hosting
   > snapshot would roll back everything on it, not just Linchpin. Do you want
   > to go ahead on this server, or rent a new one instead?"

   Continue only after a clear yes. If they're unsure, switch to Path A.

### Step 3 of 5: Set up the private network (Tailscale)

Explain that Tailscale is a free private network: only the devices they sign
in to it can reach Linchpin, and nothing on the public internet can.

Walk the user through [setting up the private network](./SETUP_HUMAN.md#step-1-set-up-your-private-network-tailscale):
sign up for Tailscale, install it on this computer, turn on MagicDNS and HTTPS,
and generate an auth key (not reusable, not ephemeral, pre-approved). Ask them
to paste the key to you. It starts with `tskey-auth-`. Keep it only in memory.

### Step 4 of 5: Install Linchpin

Tell the user: "I'm installing Linchpin on your server now. It takes about
5 minutes. Near the end it shows a backup password, and I'll stop so you can
save it."

Run the installer **without a terminal** (`ssh -T`), so it asks no questions,
and send the Tailscale key on the SSH session's **standard input**. Never put
the key in the command text, where it would land in shell history and process
listings:

```bash
ssh -T -i ~/.ssh/NAME root@<IP> 'IFS= read -r TS_AUTHKEY && export TS_AUTHKEY && curl -fsSL https://github.com/lawyerlabs/linchpin/releases/latest/download/install.sh | TS_HOSTNAME=linchpin LINCHPIN_OFFSITE=none LINCHPIN_EMAIL=none bash'
```

Write the key, followed by a newline, to that command's standard input. If your
tools cannot send standard input, stop and ask the user to paste the install
command from [installing Linchpin](./SETUP_HUMAN.md#step-3-install-linchpin)
into their server's web console (the DigitalOcean **Console** on Path A)
themselves.

Off-site backup and email are skipped on purpose: the user is trying Linchpin
out.

Without a terminal the installer does not pause after showing the backup
password, so you must pause instead. When the output shows
**STORE THIS NOW: your backup password**:

1. Show the user that password and tell them, in these words: "Save this in
   your firm's password manager now. Every backup is encrypted with it. If the
   server is ever lost, you need it to get your data back, and nobody else can
   recover it."
2. Do not go on to Step 5 until they confirm it is saved. Do not write it
   anywhere else.

At the end the installer prints `Linchpin is ready: https://...`. Give the user
that address.

### Step 5 of 5: Create the owner account (right away)

Tell the user to open the address on this computer (Tailscale must be on) and
create the owner account immediately. Until it exists, anyone on their private
network could create it instead. After signing up, they click **Create
Organization** on the dashboard and enter the firm's name. This server holds
one firm.

### Tidy up

1. Tell the user to revoke the Tailscale auth key in **Tailscale → Settings →
   Keys**. It was used once and is no longer needed.
2. Ask whether they want to keep the SSH key so an agent can run updates later.
   If not:
   1. Ask the user to open the server's web console (the droplet's **Console**
      in DigitalOcean on Path A) and confirm it shows a prompt. That is how
      they reach the server without the key.
   2. On the server, remove only this key:
      `sed -i '/ NAME$/d' /root/.ssh/authorized_keys`.
   3. On the user's computer, delete exactly `~/.ssh/NAME` and `~/.ssh/NAME.pub`.
   4. On Path A, tell them to remove the key in **DigitalOcean → Settings →
      Security**.

### What next

Tell the user, briefly:

- **Try it out with made-up data.** Add a pretend client and matter, and move
  a task across a board. Keep real client records in your current system until
  you're confident.
- **Add staff** when you want others to try it: see
  [Add your staff](./SETUP_HUMAN.md#step-5-add-your-staff). Until email is set
  up, Linchpin shows each invitation as a link to send yourself.
- **If you decide to keep it:** add an off-site backup and email, using the
  costs above. See [Off-site backup](./SETUP_HUMAN.md#off-site-backup-to-digitalocean-spaces)
  and [Email](./SETUP_HUMAN.md#email).
- **If you decide not to keep it:** destroy the droplet in DigitalOcean
  (**Droplet → Destroy**) and the charges stop. This permanently deletes
  everything on it. If you kept the SSH key, delete `~/.ssh/NAME` and
  `~/.ssh/NAME.pub` from this computer (I can do that for you), and remove the
  key in **DigitalOcean → Settings → Security**.
- **Help:** [Run Linchpin for Your Firm](./SETUP_HUMAN.md) covers updating
  and what to do if something goes wrong. See
  [Current Product Limits](./CURRENT_PRODUCT_LIMITS.md) for what isn't built
  yet.
