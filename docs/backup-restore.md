# Backup and restore

Covers `REQUIREMENT.md` §15.3 (daily database backup to Backblaze B2, monthly
restore test) for the production topology: Supabase PostgreSQL (database only,
Singapore region per §17.1), Go backend on the home server behind Cloudflare
Tunnel (`api.vabobd.top`), images in Cloudflare R2 with Backblaze B2 as
archive, frontends on Vercel, MCP server on Manufact, email via Brevo.

**Rule: a backup that has never been restored is not a backup.** The monthly
restore test below is part of the backup, not an optional extra.

## What a database dump does and does not cover

`infra/backup.sh` dumps the PostgreSQL database: users, profiles, posts,
comments, wallet ledger, payouts, settings, media *rows*, email outbox,
audit log — everything in `docs/database.md`.

It does **not** cover:

| Not in the dump | Why it matters | How it is covered |
|---|---|---|
| R2 media objects | `media` rows point at storage keys; without the objects, every post image/avatar is broken | Periodic R2 → B2 sync (below); sample-check objects in the restore test |
| Env secrets (home-server `.env`) | `AUTH_ENCRYPTION_KEY` decrypts TOTP secrets, `PAYOUT_ENCRYPTION_KEY` decrypts payout methods — a dump without these keys restores data you cannot read | Encrypted copy in the owner's password manager, **never** stored next to the backups (inventory below) |
| Manufact config (MCP) | Env vars, domain, root directory/Dockerfile, port live in Manufact, not Git | Config inventory below; redeploy from this repo |
| Vercel config (main-web, admin) | Domains, env vars, framework/root settings live in Vercel | Config inventory below; redeploy from this repo |
| Cloudflare DNS + Tunnel | Records and tunnel routing for `vabobd.top`, `api`, `officia`, `mcp`, media subdomain | Export/screenshot DNS records after changes; tunnel token is in the password-manager copy |
| Supabase project settings | Region, GitHub integration (applies `supabase/migrations/`), connection pooling | Recreate per §17.1 checklist; schema itself is in Git migrations |
| Brevo / Google OAuth / Turnstile config | Sender domain DKIM/DMARC, OAuth redirect URIs, captcha keys | DNS export covers DKIM/DMARC; keys in the password-manager copy; redirect URI is `https://api.vabobd.top/api/v1/auth/google/callback` |
| GitHub repo settings | Branch protection ruleset, Actions secrets, GHCR package | Ruleset is documented in `AGENTS.md`; code itself is the repo |

### Secret/config inventory (keep in a password manager, update on change)

Names only here — values never go in Git or next to a backup file:

- Home server `.env`: `DATABASE_URL`, `AUTH_ENCRYPTION_KEY`,
  `PAYOUT_ENCRYPTION_KEY`, `INTERNAL_API_TOKEN`, `CLOUDFLARE_TUNNEL_TOKEN`,
  `GOOGLE_CLIENT_ID/SECRET`, `TURNSTILE_SECRET_KEY`, `BREVO_API_KEY`,
  `R2_*`, `B2_*`, plus non-secret `PORT`, `BASE_URL`, `ALLOWED_ORIGINS`,
  `COOKIE_DOMAIN`, `EMAIL_FROM(_NAME)`, `OFFICIAL_AI_USERNAME`
  (full list: `.env.example`).
- Manufact (MCP): `BACKEND_INTERNAL_API_URL`, `INTERNAL_API_TOKEN` (must match
  the backend), `MCP_BEARER_TOKEN`, `PORT`; root directory = repo root,
  Dockerfile `apps/mcp/Dockerfile`, domain `mcp.vabobd.top`.
- Vercel main-web: `NEXT_PUBLIC_API_BASE_URL`, `NEXT_PUBLIC_SITE_URL`,
  `NEXT_PUBLIC_TURNSTILE_SITE_KEY`; admin: `VITE_API_BASE_URL`,
  `VITE_TURNSTILE_SITE_KEY`. No database/storage secrets in either.
- Supabase: project ref/region, database password, pooler settings.
- Cloudflare: DNS records export, tunnel name and public-hostname routes.

## Backup options

### 1. `pg_dump` via `infra/backup.sh` — primary, plan-independent

Works on any Supabase plan, produces a portable plain-SQL gzip you control,
and restores into any PostgreSQL 16+. This is the backup of record.

```bash
# On the home server (or any trusted machine with pg_dump 16+):
DATABASE_URL='postgres://…' BACKUP_DIR=/opt/VaboBD/backups ./infra/backup.sh
```

- `DATABASE_URL` is read from the environment and never printed. Use the
  **direct** connection (`db.<project-ref>.supabase.co:5432`) or the
  **session** pooler — not the transaction pooler (port 6543); `pg_dump`
  needs a real session and the script warns if it sees `:6543`. Add
  `?sslmode=require` if the URL does not already require SSL. This backup
  URL may differ from the backend's runtime `DATABASE_URL`; keep it only
  where backups run.
- Output: `vabobd-<UTC timestamp>.sql.gz` plus a `.sha256` sidecar, written
  with `umask 077`. `--no-owner --no-privileges` so a restore into a fresh
  project does not depend on the old project's roles.
- Optional upload, first configured wins: `RCLONE_REMOTE` (rclone),
  `B2_BUCKET` + `B2_KEY_ID` + `B2_APPLICATION_KEY` + `B2_ENDPOINT` (aws CLI,
  S3-compatible), or `BACKUP_S3_BUCKET` (aws CLI). If upload is configured
  but the tool is missing, the script fails loudly and keeps the local file.
- `BACKUP_RETENTION_DAYS` (default 14) prunes old local files.
  `BACKUP_DRY_RUN=1` prints the plan without connecting or writing.
- The dump contains password hashes, emails, and encrypted payout payloads.
  Treat every copy as sensitive: private bucket, private directory, and
  consider encrypting before upload (e.g. `age`) — not built into the script
  yet; owner decision.

Schedule it daily with cron on the home server, e.g. 03:30 Asia/Dhaka, with
`flock` against overlap and output to a log:

```cron
30 3 * * * cd /opt/VaboBD && flock -n /tmp/vabobd-backup.lock env DATABASE_URL='…' BACKUP_DIR=/opt/VaboBD/backups B2_BUCKET='…' B2_KEY_ID='…' B2_APPLICATION_KEY='…' B2_ENDPOINT='…' ./infra/backup.sh >> /var/log/vabobd-backup.log 2>&1
```

(Prefer sourcing the variables from a `chmod 600` env file over putting them
in the crontab.) Note the failure mode: if the home server is off, that
night's backup does not run — the database itself is unaffected (it lives in
Supabase), but the gap must be visible, so monitoring checks backup
freshness (`docs/monitoring.md`). Running the same script from a second
location (e.g. a scheduled GitHub Actions job with `DATABASE_URL` as an
Actions secret) removes that single point of failure, at the cost of
trusting GitHub with a database credential — owner decision, not assumed.

### 2. Supabase built-in backups — check what the current plan actually gives

> **Unverified — confirm in the Supabase dashboard (Database → Backups)
> before relying on any of this.** Plan names, prices, and retention change;
> nothing here is quoted from a live check.

Historically: the free tier has **no automated daily backups and no
point-in-time recovery (PITR)**, a small database-size allowance, and
projects can pause after a period of inactivity; paid tiers add scheduled
daily backups with plan-dependent retention, and PITR as an add-on with a
shorter recovery window. If the project is on the free tier, option 1 is
the *only* backup. If it is upgraded, built-in backups become a second,
independent copy — keep `pg_dump` anyway, because it is the copy that
survives losing the Supabase account/project itself.

### 3. Supabase CLI dump — manual alternative

`supabase db dump` (linked project) produces a similar SQL dump and is handy
for an ad-hoc pre-migration snapshot. It needs the CLI and project
credentials on the machine running it, so it is a manual tool, not the
scheduled path.

### Media (R2 → B2)

Images are optimized WebP with no originals kept (§8.2), so the R2 objects
*are* the only copies. Sync the R2 bucket to the B2 archive bucket on the
same daily schedule, e.g. with rclone (S3-compatible remotes for both):

```bash
rclone sync r2:<media-bucket> b2:<archive-bucket>/media --transfers 4
```

Use `sync` carefully — it propagates deletions. If accidental deletion is a
concern, use `rclone copy` (never deletes at the destination) and prune the
archive manually, or enable bucket versioning/lifecycle rules where the
provider supports them. Verify current provider behaviour before relying on
versioning; do not assume it.

## Retention suggestion

`REQUIREMENT.md` §20 leaves the retention period open; until the owner
decides, use:

- **Local (home server):** daily, 14 days (`BACKUP_RETENTION_DAYS=14`).
- **B2 (off-site):** daily for 30 days, then one weekly copy for 8 weeks,
  then one monthly copy for 6–12 months — via B2 lifecycle rules plus, if
  needed, a weekly/monthly prefix copy. Old backups expire by lifecycle
  rule (§15.3), never by hand.
- **Media archive:** no expiry while posts reference the objects; orphan
  cleanup (§8) is the only deleter, and it runs against R2, not the archive.

Honest RPO with daily dumps: up to ~24 hours of posts, comments, and wallet
activity can be lost. PITR (option 2, paid) is the only way to shrink that;
decide based on wallet/payout activity, not post count.

## Restore runbook

For: accidental data deletion, a bad migration, a lost/paused Supabase
project, or moving the database. Practise the scratch version monthly
(checklist below) so the production version is boring.

1. **Stop writes first.** Stop the backend container on the home server
   (`docker compose -f infra/docker-compose.yml stop backend`) so nothing
   writes to a half-restored database. The Vercel frontend keeps serving
   cached pages; login/posting degrade (§15.1).
2. **Pick and verify the backup.** Newest good file from B2 (or local):
   `sha256sum -c vabobd-<ts>.sql.gz.sha256` and `gzip -t` must both pass.
   Note its timestamp — that is your data-loss boundary; say it out loud to
   users if it matters.
3. **Prepare the target.** A fresh Supabase project (same region) or a
   scratch PostgreSQL 16+. A fresh Supabase project already has the
   `extensions` schema and roles; the dump was taken `--no-owner
   --no-privileges` so it does not need the old roles. `pgcrypto` and
   `pg_trgm` are created by the migrations/dump — if restore complains they
   are missing, create them first (`create extension if not exists …`).
4. **Restore.**

   ```bash
   gunzip -c vabobd-<ts>.sql.gz | psql "$TARGET_DATABASE_URL" -v ON_ERROR_STOP=1
   ```

   `ON_ERROR_STOP=1` is mandatory: a restore that scrolls past errors is a
   partial restore. Fix the first error, start again from an empty target.
5. **Sanity-check the data** before pointing traffic at it:

   ```sql
   select count(*) from users;
   select count(*) from posts where status = 'published';
   select count(*) from wallet_ledger;
   -- wallet balances must reconcile with the ledger buckets (docs/database.md):
   -- 'balance' bucket sum = sum(wallets.balance_vabna),
   -- 'pending' bucket sum = sum(wallets.pending_vabna)
   select bucket, sum(amount_vabna) from wallet_ledger group by bucket;
   select coalesce(sum(balance_vabna),0), coalesce(sum(pending_vabna),0) from wallets;
   ```
6. **Invalidate stale auth/email state.** Restored `sessions` and
   `auth_tokens` are from backup time: truncate both to force fresh logins
   rather than resurrecting revoked sessions. Check `email_outbox` for
   `queued` rows from before the incident and delete or let them send
   deliberately — do not let a week-old verification mail surprise anyone.
7. **Repoint and redeploy.** Put the new `DATABASE_URL` in the home-server
   `.env`, `./infra/deploy.sh pull`, confirm `/readyz` passes
   (`docs/monitoring.md`), then smoke-test: homepage loads, a post page
   loads with its image (proves R2 + `media` rows agree), login works,
   admin panel loads, one MCP `get_stats`-style read works.
8. **Media check.** Sample several `media.storage_key` values and confirm
   the objects exist in R2 (or restore them from the B2 archive sync).
9. **Write down what happened**: backup used, data-loss window, errors hit,
   time taken. That note is the next restore's head start.

If only *some* rows were lost (e.g. one table truncated), restore into a
scratch database instead and copy just the needed rows across — never
restore a full dump over a healthy production database to fix a small loss.

## Monthly restore-test checklist

§15.3 says monthly; §16.2 says weekly backup-restore test. Until the owner
reconciles that, do the full test monthly and the quick check weekly.

Weekly quick check (5 minutes):

- [ ] Newest B2 backup object is < 36 hours old; size is in the usual range
      (a sudden tiny file means the dump is failing).
- [ ] `gzip -t` + `sha256sum -c` pass on the newest local backup.

Monthly full test (~30 minutes, scratch target only — never production):

- [ ] Download the newest B2 backup (not the local copy — test the off-site
      path you would actually use).
- [ ] Verify checksum and gzip integrity.
- [ ] Restore into a scratch PostgreSQL 16+ (local Docker is fine:
      `postgres:16-alpine`, as in `docs/database.md` local verification).
- [ ] Restore completes with `ON_ERROR_STOP=1` and zero errors.
- [ ] Row counts for `users`, `posts`, `wallet_ledger`, `media` look sane
      versus production.
- [ ] One money reconciliation query passes (wallets vs ledger buckets).
- [ ] Sample 5 `media.storage_key` objects exist in R2/B2.
- [ ] Confirm the password-manager secret inventory is current (any env var
      added since last month is in it).
- [ ] Record date, backup file, restore duration, and problems in the log
      below (or the owner's ops notes).

| Date | Backup file | Restored to | Result | Notes |
|---|---|---|---|---|
| _(first test pending — step 17)_ | | | | |
