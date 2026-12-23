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
  `${BACKEND_IMAGE:-ghcr.io/seizmann/vabobd-backend}:${BACKEND_TAG:-latest}`;
  the deploy script pins the tag.
- **cloudflared** — runs the Cloudflare Tunnel with
  `CLOUDFLARE_TUNNEL_TOKEN` and routes `api.vabobd.top` to
  `http://backend:8080` (configure the public hostname in the Cloudflare
  dashboard). No router ports are opened.

Images are published by `.github/workflows/backend-image.yml` on push to
`main` to `ghcr.io/seizmann/vabobd-backend` with `latest` and the commit-SHA
tag. Pull requests never push images.

## Secrets and files on the server

- Repository clone on the home server (e.g. `/opt/VaboBD`).
- `/opt/VaboBD/.env` — server-side only, never committed (gitignored). Copy
  `.env.example` and fill in:
  - required now: `DATABASE_URL`, `PORT`, `BASE_URL`, `ALLOWED_ORIGINS`
  - required for the tunnel container: `CLOUDFLARE_TUNNEL_TOKEN`
  - later roadmap steps add their own keys; the backend does not require them
    yet.
- The deploy script validates that those five names are present and non-empty
  before touching the running container. It prints only the variable names,
  never values.
- `infra/.deploy-state` (gitignored) records `CURRENT_IMAGE`,
  `PREVIOUS_IMAGE`, and `DEPLOYED_AT` for rollback and status.
- `infra/.deploy.lock` (gitignored) prevents concurrent deploys via `flock`.

GHCR is a private package by default. On the home server either log in once
with a GitHub token that has `read:packages`:

```bash
echo '<token>' | docker login ghcr.io -u <github-username> --password-stdin
```

or set the package visibility to public in GitHub so `docker pull` works
without credentials. Never put a registry token in `.env` or Git.

## Home server prerequisites

- Docker Engine with the Compose plugin, `curl`, `flock` (util-linux), `git`.
- Outbound HTTPS access to `ghcr.io` and Cloudflare.
- Cloudflare Tunnel created for `api.vabobd.top` with the token placed in
  `.env` as `CLOUDFLARE_TUNNEL_TOKEN`. Public hostname service URL:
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

`pull` validates `.env`, takes the deploy lock, pulls the image, recreates
`backend` and `cloudflared`, then waits for `http://127.0.0.1:${PORT}/readyz`.
If health does not pass within the retry window, it automatically re-deploys
the previously recorded image and exits non-zero. On success it records the new
current/previous image and timestamp.

## Deploy — fallback path (`build`)

Use when GHCR/GitHub is unavailable or for an emergency fix:

```bash
cd /opt/VaboBD
./infra/deploy.sh build
```

Builds `apps/main-backend` locally on the home server, tags it
`ghcr.io/seizmann/vabobd-backend:local-<UTC timestamp>`, and runs the same
health-checked deploy with automatic rollback.

## Rollback

```bash
./infra/deploy.sh rollback
```

Redeploys `PREVIOUS_IMAGE` from `infra/.deploy-state`, waits for `/readyz`, and
swaps current/previous so a rollback can itself be undone. Fails non-zero if no
previous image exists or health does not pass.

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
  failed startup database ping. The log names the failing variable or database
  error; it never prints `DATABASE_URL` or tokens.
- **Health fails after deploy** — the script already rolled back; check
  `./infra/deploy.sh logs` and `/readyz` (database reachable and migrated).
- **Tunnel not routing** — confirm `CLOUDFLARE_TUNNEL_TOKEN` belongs to the
  tunnel whose public hostname points at `http://backend:8080`, and check
  `docker compose -f infra/docker-compose.yml ps cloudflared` / logs.
- **Concurrent deploy** — the second run exits non-zero immediately on the
  lock; wait for the first to finish.
