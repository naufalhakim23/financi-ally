# Deploying FinanciAlly

One VPS running three containers: Postgres, the Go API, and Caddy serving the
SPA while proxying `/api` to the API. The same-origin shape is load-bearing, not
cosmetic: the browser's refresh token lives in a `SameSite=Lax` httpOnly cookie,
which only works because the SPA and the API share an origin. Split them and
CORS preflights and CSRF tokens both come back.

```
                 :443
  browser ──► Caddy ──┬── /api/*  ──strip prefix──► api:8080 ──► postgres:5432
                      └── /*      ──► SPA (static)
  phone ────────────► same :443 /api
```

## Prerequisites

Get these before the first deploy:

- [ ] **A VPS** with Docker Engine and the compose plugin (or Kiri, which
      speaks the same commands). 1 vCPU and 1–2 GB RAM is enough.
- [ ] **A domain**, with a DNS A record pointing your hostname at the VPS,
      **before first boot**: Caddy provisions TLS over the ACME HTTP challenge,
      which arrives on port 80.
- [ ] **Ports 80 and 443 open.** Nothing else needs to be: Postgres and the API
      publish no ports and are reachable only over the compose network.
- [ ] **A Resend account** with your domain verified (the DNS records Resend
      gives you), and an API key for `RESEND_API_KEY`. `MAIL_FROM` must use that
      domain. Without it new users never get their sign-up code, so don't set
      `REGISTRATION_OPEN=true` until this is done.
- [ ] **A backup bucket** on Cloudflare R2 or Backblaze B2 (both have free
      tiers), plus `rclone` on the VPS configured with it. The remote name goes
      in `BACKUP_REMOTE`; see [Backups](#backups).
- [ ] *Optional:* social sign-in apps. Each is free; fill in its id and secret
      and its button appears. The callback URL to register is
      `https://<your domain>/api/auth/oauth/<provider>/callback`.
  - **Google:** Google Cloud console → APIs & Services → Credentials → OAuth
    client ID, type "Web application".
  - **GitHub:** Settings → Developer settings → OAuth Apps → New OAuth App.
  - **Microsoft** (personal accounts: Outlook, Hotmail, Live): Azure portal →
    App registrations → New registration, account type "Personal Microsoft
    accounts only", then Certificates & secrets → New client secret.

## First deploy

```sh
git clone <repo> && cd financi-ally
cp .env.prod.example .env.prod
$EDITOR .env.prod          # SITE_ADDRESS, POSTGRES_PASSWORD, JWT_SECRET at minimum
docker compose -f docker/compose.prod.yml --env-file .env.prod up -d --build
```

Generate the secrets rather than inventing them:

```sh
openssl rand -hex 24   # POSTGRES_PASSWORD
openssl rand -hex 32   # JWT_SECRET
```

The API applies migrations on boot and refuses to start if it cannot
(`cmd/server/main.go`), so a container that comes up is a container at schema
parity. Three other production guards fail the boot deliberately: a `JWT_SECRET`
still on the dev default, no `RESEND_API_KEY` without `MAIL_MOCK=true`, and no
`ANTHROPIC_API_KEY` without `SCAN_MOCK=true`.

Check it:

```sh
curl https://<your-host>/api/healthz    # {"status":"ok","db":"up"}
```

## Creating accounts

Registration ships closed (`REGISTRATION_OPEN=false`). With it closed, flip it
on just long enough to register yourself:

```sh
sed -i 's/REGISTRATION_OPEN=false/REGISTRATION_OPEN=true/' .env.prod
docker compose -f docker/compose.prod.yml --env-file .env.prod up -d api
# register from the web client, then close it again
sed -i 's/REGISTRATION_OPEN=true/REGISTRATION_OPEN=false/' .env.prod
docker compose -f docker/compose.prod.yml --env-file .env.prod up -d api
```

Login and refresh are never gated, so closing it locks nobody out.

Leaving it open is safe enough for strangers: a new account must confirm its
email with a 6-digit code before it can reach anything outside `/auth`, the
auth endpoints allow 10 POSTs a minute per IP, and manual FX/price refreshes
share a 5-minute cooldown (an hourly job refreshes them anyway). That needs a
real `RESEND_API_KEY` and a verified sending domain; with `MAIL_MOCK=true`
codes only reach the server log.

## Updating

```sh
git pull
docker compose -f docker/compose.prod.yml --env-file .env.prod up -d --build
```

Migrations run on boot. Rolling back code across a migration is not supported:
the down migrations exist but were written for development, not for a database
holding real entries.

## Backups

`docker/backup.sh` dumps Postgres to `./backups` (custom format, 14 days kept)
and, when `BACKUP_REMOTE` is set in `.env.prod`, copies each dump off the box
with rclone. Install rclone, `rclone config` a remote (Cloudflare R2 and
Backblaze B2 both have free tiers), then:

```sh
crontab -e
15 3 * * * cd /srv/financi-ally && docker/backup.sh >> backups/backup.log 2>&1
```

Restore into a running stack (this replaces what is there):

```sh
docker compose -f docker/compose.prod.yml --env-file .env.prod \
  exec -T postgres pg_restore -U financially -d financially --clean --if-exists < backups/fa-YYYY-MM-DD-HHMM.dump
```

Do one restore before you rely on it; an untested backup is a guess.

## The Android build

`mobile/eas.json` carries `https://financially.invalid/api` as a placeholder in
both the preview and production profiles. **Replace `financially.invalid` with
your real hostname before building** — an APK built against the placeholder can
never reach a backend, and the URL is baked in at build time.

The `/api` suffix is required and easy to get wrong. Caddy strips the prefix
before proxying (`docker/Caddyfile`), so the Go server still sees `/auth/login`;
drop the suffix and every request lands on the SPA's index.html instead.

```sh
cd mobile
yarn build:preview        # eas build --profile preview → sideloadable APK
```

The development profile keeps `http://localhost:8080` with no `/api`: that build
talks to `make run` on the host, with no Caddy in front of it.

## Reading usage back

Once the app has been lived in for a few weeks, `make analyze` runs
`backend/scripts/entry_patterns.sql` and answers the questions the capture screen
was designed on intuition:

Locally, against the dev Postgres:

```sh
make analyze
```

On the production box, Postgres publishes no host port, so go through the
container rather than opening one:

```sh
docker compose -f docker/compose.prod.yml --env-file .env.prod \
  exec -T postgres psql -U financially financially < backend/scripts/entry_patterns.sql
```
