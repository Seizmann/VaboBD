# Backend (apps/main-backend)

Go HTTP API for VaboBD, built with **Fiber v3**, **pgx v5**, and **sqlc**.
Deployed on the owner's home server with Docker Compose and Cloudflare Tunnel
(`api.vabobd.top`). Source of truth: `REQUIREMENT.md` §2, §7, §15.

Roadmap step 3 (backend foundation) provides only the application skeleton,
configuration, logging, health/readiness, the database pool, and foundation
sqlc queries. Auth, posts, media, email, wallet, and MCP endpoints arrive in
later roadmap items.

## Layout

```text
cmd/server/main.go            entrypoint, healthcheck subcommand, graceful shutdown
internal/config/              environment config loading and validation
internal/buildinfo/           version/commit from ldflags or Go build info
internal/db/db.go             pgx pool (DATABASE_URL only)
internal/db/queries/          sqlc source queries
internal/db/sqlc/             generated sqlc code (committed)
internal/server/              Fiber app: middleware, routes, error envelope
sqlc.yaml                     sqlc config (schema read from ../../supabase/migrations)
Dockerfile                    multi-stage build, distroless nonroot image
```

## Endpoints

All error responses use one JSON envelope:

```json
{
  "error": {
    "code": "not_found",
    "message": "Not Found",
    "request_id": "…"
  }
}
```

| Method | Path | Purpose | Response |
|---|---|---|---|
| GET | `/healthz` | Liveness. No database dependency. | `200 {"status":"ok"}` |
| GET | `/readyz` | Readiness. Pings PostgreSQL with a 2s timeout. | `200 {"status":"ok"}`; `503` error envelope `not_ready` when the database is unreachable |
| GET | `/api/v1/health` | API health plus build info when available. | `200 {"status":"ok","version":"…","commit":"…"}` |

Unknown paths return `404 not_found`; unsupported methods on a known path
return `405 method_not_allowed`; panics return `500 internal_error` after being
logged with a stack trace and no panic value.

Every response includes `X-Request-ID`. Request logs are structured JSON
(`log/slog`) with method, path, status, latency, and request ID. Cookies,
headers, tokens, query strings, and `DATABASE_URL` are never logged.

## Configuration

Loaded from the environment at startup and validated fail-fast. Errors name the
variable (never its value). Future-step secrets (Google, Brevo, R2/B2, payout
key, internal token) are intentionally **not** required yet and are not passed
into the `backend` container by `infra/docker-compose.yml` until code needs
them.

| Variable | Required now | Format | Notes |
|---|---|---|---|
| `DATABASE_URL` | yes | `postgres://…` or `postgresql://…` with host and database name | Only database credential. No Supabase anon/service-role keys anywhere. |
| `PORT` | yes | integer 1–65535 | HTTP listen port (8080 in Docker). |
| `BASE_URL` | yes | absolute `http(s)` URL | Public API base (`https://api.vabobd.top`); trailing slash trimmed. |
| `ALLOWED_ORIGINS` | yes | comma-separated origins | CORS allowlist with credentials. Wildcards are rejected. Production: `https://vabobd.top,https://officia.vabobd.top`. Localhost origins only when explicitly listed for development. |
| `CLOUDFLARE_TUNNEL_TOKEN` | used by compose (`cloudflared` only) | token | Cloudflare Tunnel token passed only to the `cloudflared` container as `TUNNEL_TOKEN`, never to `backend`. |

`PORT` 8080 and the database settings in `internal/db/db.go` (max 10
connections, 5s connect timeout, 30m max lifetime, simple query protocol) are
chosen for the Supabase connection pooler. Startup fails with a generic error
(`invalid DATABASE_URL`, `database pool creation failed`, or
`database unreachable`) without wrapping raw driver/connection details; the pool
is closed on SIGTERM/SIGINT graceful shutdown.

## Local run

PostgreSQL is only needed for `/readyz` and integration tests.

```bash
# 1. Environment (repo root .env is gitignored)
cp .env.example .env
# set DATABASE_URL, PORT, BASE_URL, ALLOWED_ORIGINS

# 2. Run the API
cd apps/main-backend
go run ./cmd/server
```

The binary also implements the container health probe:

```bash
./server healthcheck   # GETs http://127.0.0.1:$PORT/healthz
```

With Docker, run the backend and a local PostgreSQL (migrations apply on first
database start from `supabase/migrations/`):

```bash
# .env: DATABASE_URL=postgres://vabobd:vabobd_local@postgres:5432/vabobd_local?sslmode=disable
docker compose --env-file .env -f infra/docker-compose.yml \
  -f infra/docker-compose.local.yml up -d postgres backend
curl -s http://127.0.0.1:8080/healthz
curl -s http://127.0.0.1:8080/readyz
curl -s http://127.0.0.1:8080/api/v1/health
```

Production compose (`infra/docker-compose.yml`) has only `backend` and
`cloudflared`; the local postgres service lives in the local override file.
See `docs/runbooks/deploy.md` for deployment.

## sqlc

Generated code is committed and reproducible with **sqlc v1.31.1**:

```bash
cd apps/main-backend
sqlc version   # v1.31.1
sqlc generate  # reads sqlc.yaml, schema from ../../supabase/migrations
```

Schema is read directly from `supabase/migrations/`; queries live in
`internal/db/queries/foundation.sql` and generated code in `internal/db/sqlc/`.
Only foundation-proof queries are included (`ListCategories`, `GetSettingByKey`)
— feature queries belong to their roadmap steps.

## Testing

```bash
cd apps/main-backend
gofmt -l .
go vet ./...
golangci-lint run ./...
go test -race -count=1 ./...                          # unit tests

# Integration test against real PostgreSQL with migrations applied:
DATABASE_URL='postgres://vabobd:vabobd_test@localhost:55432/vabobd_test?sslmode=disable' \
  go test -race -tags=integration -count=1 ./internal/db/...
```

CI runs `go vet`, `golangci-lint` (v2.16.0), unit tests with `-race`
(`.github/workflows/backend.yml`), and the integration test with migrations
applied to a `postgres:16-alpine` service (`.github/workflows/integration.yml`).
