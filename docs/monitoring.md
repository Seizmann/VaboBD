# Monitoring and alerts

Covers `REQUIREMENT.md` §15.1 (external health monitoring with an alert to
the owner when the API goes down) and the step-17 hardening item. Production
topology: main web on Vercel (`vabobd.top`), admin SPA on Vercel
(`officia.vabobd.top`), Go backend on the home server behind Cloudflare
Tunnel (`api.vabobd.top`), MCP server on Manufact (`mcp.vabobd.top`),
Supabase PostgreSQL, R2 media, Brevo email.

## Health endpoints to monitor

All four are unauthenticated and return no sensitive data, so any external
uptime monitor can poll them.

| URL | Expect | What it actually proves |
|---|---|---|
| `https://api.vabobd.top/readyz` | `200 {"status":"ok"}` | **The important one.** Home server up, tunnel routing, backend process up, **and database reachable** (it pings PostgreSQL; `503` when the DB ping fails) |
| `https://api.vabobd.top/healthz` | `200 {"status":"ok"}` | Backend process + tunnel only. Deliberately does **not** touch the database (Docker healthcheck uses it). Green here + red `/readyz` = database problem, not server problem |
| `https://mcp.vabobd.top/health` | `200 {"status":"ok","service":"vabobd-mcp"}` | MCP process on Manufact is up. Does not prove the backend/internal API path works — an MCP tool call can still fail if `api.vabobd.top` is down |
| `https://vabobd.top` | `200` + keyword `VaboBD` in the body | Vercel deployment + DNS. The frontend serves cached pages when the API is down (§15.1), so this being green never proves the API is up |
| `https://officia.vabobd.top` | `200` | Admin SPA shell on Vercel. The shell loads even if the API is down; only login/data calls would fail |

## Monitor setup (generic free uptime monitor)

Any free-tier uptime service (e.g. UptimeRobot, Better Stack, cron-job.org —
pick one; no pricing is assumed here) with these settings:

- **Check interval:** 1–5 minutes per URL above. `/readyz` and
  `vabobd.top` are the two that must exist; the other three make diagnosis
  faster.
- **Alert threshold:** alert after **2–3 consecutive failures** (≈5–10
  minutes down), not on the first failure — home internet and tunnel
  reconnects flap for a minute or two and must not page anyone. Also enable
  the **recovery** notification so an alert is never left ambiguous.
- **Check from outside the home network** (the monitor's cloud probes, not
  a script on the home server): a monitor running on the same server/power/
  internet it watches cannot report the failures that matter most.
- **Alert channel:** somewhere the owner actually sees within the hour
  (phone push / Telegram / email), with a second channel if the free tier
  allows. Test the alert path once after setup (pause the backend container
  briefly or point a throwaway monitor at a bad URL) — an untested alert is
  the monitoring version of an untested backup.
- **Keyword check** on `vabobd.top` (body contains `VaboBD`) so a parked/
  wrong-site 200 does not read as healthy. Status-code-only is fine for the
  JSON endpoints; add a body keyword (`"ok"`) if the monitor supports it.
- **TLS expiry alerts** on for all hostnames, even though Cloudflare/Vercel/
  Manufact renew certificates — the alert catches the day automation breaks.
  Also track the `vabobd.top` domain expiry date itself in a calendar;
  uptime monitors notice a lapsed domain only after it happens.

## What a failure means

Read the pattern, not the single red light:

| Pattern | Likely cause | First move |
|---|---|---|
| `/readyz` + `/healthz` down, web up | Home server off/asleep, home power/internet down, cloudflared tunnel down, or backend container crashed | Check power/internet at home; then `./infra/deploy.sh status` and `./infra/deploy.sh logs` (`docs/runbooks/deploy.md`); `docker compose -f infra/docker-compose.yml ps` for backend + cloudflared |
| `/healthz` up, `/readyz` `503` | Backend fine, **database unreachable**: Supabase incident/pause, pooler/connection limit, wrong `DATABASE_URL` after a change | Supabase dashboard (project status, database health, connection count); backend logs for `database unreachable`-style errors (they never print the URL) |
| MCP `/health` down only | Manufact deployment crashed/paused, or its domain routing | Manufact dashboard: deployment status + runtime logs; redeploy from `main` if needed. Site and API are unaffected; only AI publishing stops |
| MCP up but tool calls fail | Backend down (see row 1) or `INTERNAL_API_TOKEN` mismatch between Manufact and home-server `.env` after a rotation | Check `/readyz` first; then compare token *presence/rotation date* in both envs (never paste values into chat/tickets) |
| `vabobd.top` down, API up | Vercel deployment/domain problem on the main-web project | Vercel dashboard: latest deployment state, domain assignment; roll back to the previous deployment if a bad deploy just landed |
| `officia.vabobd.top` down only | Admin Vercel project problem | Same as above, admin project. Public site unaffected; moderation/payouts wait |
| Everything down including web | DNS/Cloudflare problem, domain expiry/suspension, or a very bad day at multiple providers | Cloudflare dashboard (DNS records, zone status), registrar/domain expiry, then each provider's status page |
| All green but users report breakage | App-level bug, R2 media outage (images broken, pages fine), Brevo outage (mail queued, site fine), or Turnstile/Google OAuth failure (login broken) | Check a post page image, the email outbox (below), and try login; backend logs |

Remember the degradation contract (§15.1): API down ≠ site down. Vercel
serves cached pages and login/posting degrade with a clear message. An API
alert at 3am is "fix this morning" unless payouts/moderation are blocked;
a `vabobd.top` alert is the urgent one.

## Brevo email outbox check

Email is queued in `email_outbox` and sent by a worker inside the backend
(`docs/email.md`): polls every 15s, retries with backoff, gives up
(`failed`) after 8 attempts (~a day). Provider downtime therefore shows up
as a growing queue, not lost mail — if someone looks.

- **Where:** admin SPA → system/email queue (payload tokens redacted there).
- **Healthy:** `queued` rows drain within a minute; oldest `queued` row is
  minutes old at most; `failed` count is 0 or explained.
- **Investigate when:** oldest `queued` row is **> 30 minutes** old (worker
  down, `BREVO_API_KEY` missing/invalid — note a missing key disables the
  worker and mail simply stays `queued` — or Brevo outage), or any new
  `failed` rows appear (Brevo 4xx, bad template/payload; `last_error` says
  which, and never contains the API key).
- **Quota:** Brevo free plan is 300 emails/day (`docs/email.md`). A signup
  spike or a resend loop can exhaust it; sends then fail/retry until the
  quota resets. Check the Brevo dashboard usage when the queue grows on a
  busy day.
- **After any backend deploy:** backend log shows `email worker started`;
  a test signup's verification mail arriving within ~15s proves the whole
  path (`docs/email.md` "Test it").

## Backup freshness (monitoring's other half)

Uptime checks prove the present; backup checks prove recoverability
(`docs/backup-restore.md`):

- Newest backup object in B2 is **< 36 hours old** (daily job + slack).
  Alert/check weekly at minimum; a dead cron job is silent otherwise.
- Backup file size is in the usual range — a sudden shrink means the dump
  is failing or the database lost data.
- Monthly restore test done and logged (checklist in
  `docs/backup-restore.md`).

## Capacity watch (check weekly, alert where the provider allows)

- **R2 storage:** free tier is 10 GB account-wide, shared with the owner's
  other projects (§8.1). Alert at **70%** and **90%** (§8.2 defaults).
- **Supabase database size / connections** versus the current plan's limits
  (verify the limits in the dashboard; do not trust remembered numbers).
- **Home server disk:** Docker images, logs, and local backups
  (`BACKUP_RETENTION_DAYS` bounds the last one). A full disk takes the API
  down exactly like a crash.
- **Brevo daily usage** against the 300/day free quota.

## Weekly checklist (15 minutes)

- [ ] All five monitors green; any alert this week explained (flap vs real).
- [ ] `/readyz` and `vabobd.top` opened by hand once — monitors can lie,
      eyes on the real pages cannot.
- [ ] Email outbox: no stale `queued` (> 30 min), no unexplained `failed`.
- [ ] Newest B2 backup < 36h old, sane size; weekly quick check from
      `docs/backup-restore.md` done.
- [ ] R2 usage, Supabase DB size/connections, home-server disk — all below
      thresholds with headroom.
- [ ] Dependency audit run (§16.2 weekly) — `pnpm audit` + `govulncheck`;
      see `docs/security-audit-2026-12-24.md` for the latest recorded run.
- [ ] Domain/TLS expiry: nothing expiring within 30 days unhandled.
