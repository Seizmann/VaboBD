# Deploy runbook — backend on the home server

Covers the home-server Docker setup, both deployment paths (`pull` and
`build`), rollback, Cloudflare Tunnel, and where secrets live
(`REQUIREMENT.md` §15).

## How it runs

`infra/docker-compose.yml` defines two containers:

- **backend** — the Go API, bound to `127.0.0.1:${PORT}` only (no public port).
  `restart: unless-stopped`, healthcheck via `/app/server healthcheck`
  (`/healthz`), CPU/memory limits so it cannot starve the portfolio backend or
  Pi-hole. Its image is
  `${BACKEND_IMAGE_REF:-ghcr.io/seizmann/vabobd-backend:latest}`; the deploy
  script passes an immutable image digest (for `pull`) or image ID (for
  `build`). Only `DATABASE_URL`, `PORT`, `BASE_URL`, and `ALLOWED_ORIGINS` are
  passed into the `backend` container environment (interpolated from `.env` via
  `--env-file`).
- **cloudflared** — pinned to `cloudflare/cloudflared:2026.12.2` (overridable
  via `CLOUDFLARED_IMAGE`), runs the Cloudflare Tunnel receiving
  `CLOUDFLARE_TUNNEL_TOKEN` from `.env` as `TUNNEL_TOKEN` (the only variable in
  its environment), and routes `api.vabobd.top` to `http://backend:8080`
  (configure the public hostname in the Cloudflare dashboard). No router ports
  are opened.

Images are published by `.github/workflows/backend-image.yml` on push to
`main` to `ghcr.io/seizmann/vabobd-backend` with `latest` and the commit-SHA
tag. Pull requests never push images.

## Secrets and files on the server

- Repository clone on the home server (e.g. `/opt/VaboBD`).
- `/opt/VaboBD/.env` — server-side only, never committed (gitignored). Copy
  `.env.example` and fill in:
  - required now: `DATABASE_URL`, `PORT`, `BASE_URL`, `ALLOWED_ORIGINS`,
    `AUTH_ENCRYPTION_KEY` (base64-encoded 32 bytes; generate once with
    `openssl rand -base64 32` and keep it stable — rotating it invalidates
    TOTP secrets and signed auth cookies)
  - required for the tunnel container: `CLOUDFLARE_TUNNEL_TOKEN`
  - optional for auth: `COOKIE_DOMAIN` (production `.vabobd.top`),
    `GOOGLE_CLIENT_ID` + `GOOGLE_CLIENT_SECRET` (pair; Google login returns
    `503 google_not_configured` until set; register redirect URI
    `https://api.vabobd.top/api/v1/auth/google/callback` in Google console),
    `TURNSTILE_SECRET_KEY` (enforces signup captcha when set)
  - later roadmap steps add their own keys; the backend does not require them
    yet.
- **Media storage (optional, uploads 503 until configured):** create an R2
  bucket (e.g. `vabobd-media`), attach a custom domain (e.g.
  `media.vabobd.top`) for public serving, create an R2 API token with
  Object Read & Write on that bucket only, then set `R2_ACCOUNT_ID`,
  `R2_ACCESS_KEY_ID`, `R2_SECRET_ACCESS_KEY`, `R2_BUCKET`,
  `R2_PUBLIC_BASE_URL=https://media.vabobd.top` in the server `.env` and
  redeploy. B2 alternative: `B2_KEY_ID`, `B2_APPLICATION_KEY`, `B2_BUCKET`,
  `B2_ENDPOINT` (e.g. `s3.us-west-004.backblazeb2.com`), `B2_REGION`,
  optional `B2_PUBLIC_BASE_URL`.
- **Upgrading an existing server `.env`:** add `AUTH_ENCRYPTION_KEY` before
  deploying the auth release, or the backend will refuse to start and
  `deploy.sh` validation will fail.
- The deploy script validates that the six required names are present and non-empty
  before touching the running container. It prints only the variable names,
  never values.
- `infra/.deploy-state` (gitignored) records `CURRENT_IMAGE`,
  `PREVIOUS_IMAGE`, and `DEPLOYED_AT` for rollback and status. Image values are
  immutable references: registry digests (`<repo>@sha256:...`) for `pull`, or
  image IDs (`sha256:...`) for `build` (or when no matching repo digest
  exists).
- `infra/.deploy.lock` (gitignored) prevents concurrent deploys via `flock`.

GHCR is a private package by default. On the home server either log in once
with a GitHub token that has `read:packages` (enter the token at the password
prompt, or feed it via `--password-stdin` so it stays out of shell history):

```bash
docker login ghcr.io -u <github-username>
# or non-interactively (reading from stdin / a secret store, never inline):
docker login ghcr.io -u <github-username> --password-stdin
```

or set the package visibility to public in GitHub so `docker pull` works
without credentials. Never put a registry token in `.env` or Git.

## Home server prerequisites

- Docker Engine with the Compose plugin, `curl`, `flock` (util-linux), `git`.
- Outbound HTTPS access to `ghcr.io` and Cloudflare.
- Cloudflare Tunnel created for `api.vabobd.top` with the token placed in
  `.env` as `CLOUDFLARE_TUNNEL_TOKEN` (passed into the `cloudflared` container
  as `TUNNEL_TOKEN`). Public hostname service URL:
  `http://backend:8080` (or `http://backend:${PORT}` if `PORT` is changed).
- The Supabase database has all migrations applied (Supabase GitHub
  integration applies `supabase/migrations/` on deploy).

## Deploy — normal path (`pull`)

```bash
cd /opt/VaboBD
git pull --ff-only
./infra/deploy.sh pull              # latest GHCR image
./infra/deploy.sh pull <commit-sha> # specific version
```

`pull` validates `.env`, takes the deploy lock, pulls the image, resolves its
immutable registry digest (falling back to image ID if no matching repo digest
exists), recreates `backend` and `cloudflared` (`--no-build --pull missing`),
then waits for `http://127.0.0.1:${PORT}/readyz`. If health does not pass within
the retry window:

- On a first deploy (no `CURRENT_IMAGE` recorded), the script stops and removes
  `backend` and `cloudflared`, leaves no success state written, and exits
  non-zero.
- On a subsequent deploy where `CURRENT_IMAGE` differs from the target, it
  automatically re-deploys `CURRENT_IMAGE` and exits non-zero. If rollback
  health also fails, it reports the failure plainly and does not update
  `infra/.deploy-state`.
- If the failed target matches the recorded `CURRENT_IMAGE`, it reports that
  without updating `infra/.deploy-state` and exits non-zero.

On success it records the new current/previous immutable image reference and
timestamp.

## Deploy — fallback path (`build`)

Use when GHCR/GitHub is unavailable or for an emergency fix:

```bash
cd /opt/VaboBD
./infra/deploy.sh build
```

Builds `apps/main-backend` locally on the home server, tags it
`ghcr.io/seizmann/vabobd-backend:local-<UTC timestamp>`, resolves its immutable
image ID (or matching repo digest if present), and runs the same health-checked
deploy with automatic rollback. Keep local images until they are no longer
needed for rollback, since pruning removes `sha256:...` IDs that cannot be
re-pulled from GHCR.

## Rollback

```bash
./infra/deploy.sh rollback
```

Redeploys `PREVIOUS_IMAGE` from `infra/.deploy-state`, waits for `/readyz`, and
swaps current/previous so a rollback can itself be undone. Fails non-zero
without updating `infra/.deploy-state` if no previous image exists or health
does not pass.

## Status and logs

```bash
./infra/deploy.sh status   # current/previous image, timestamp, compose ps, health
./infra/deploy.sh logs     # follow backend logs (JSON structured logs)
```

`status` exits non-zero when the health check is failing.

## Troubleshooting

- **Missing variable error** — lists variable names missing from `.env`; add
  them without sharing values.
- **Startup failure in logs** — the process fails fast on invalid config or a
  failed database startup. Errors are generic (`invalid DATABASE_URL`,
  `database pool creation failed`, `database unreachable`) and never print
  `DATABASE_URL`, host/user/password details, or tokens.
- **Health fails after deploy** — on a first deploy, `backend` and `cloudflared`
  are stopped and removed and no deploy state is written; on a subsequent
  deploy, the script rolls back automatically (if rollback also fails, it says
  so plainly and leaves `infra/.deploy-state` unchanged). Check
  `./infra/deploy.sh logs` and `/readyz` (database reachable and migrated).
- **Tunnel not routing** — confirm `CLOUDFLARE_TUNNEL_TOKEN` belongs to the
  tunnel whose public hostname points at `http://backend:8080`, and check
  `docker compose -f infra/docker-compose.yml ps cloudflared` / logs.
- **Concurrent deploy** — the second run exits non-zero immediately on the
  lock; wait for the first to finish.
