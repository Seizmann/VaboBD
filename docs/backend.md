# Backend (apps/main-backend)

Go HTTP API for VaboBD, built with **Fiber v3**, **pgx v5**, and **sqlc**.
Deployed on the owner's home server with Docker Compose and Cloudflare Tunnel
(`api.vabobd.top`). Source of truth: `REQUIREMENT.md` §2, §7, §15.

Roadmap step 3 (backend foundation) provides the application skeleton,
configuration, logging, health/readiness, the database pool, and foundation
sqlc queries. Roadmap step 4 adds custom auth (REQUIREMENT.md §5):
email/password + Google, opaque session cookies, TOTP 2FA. Posts, media,
email sending, wallet, and MCP endpoints arrive in later roadmap items.

## Layout

```text
cmd/server/main.go            entrypoint, healthcheck subcommand, graceful shutdown
internal/config/              environment config loading and validation
internal/buildinfo/           version/commit from ldflags or Go build info
internal/db/db.go             pgx pool (DATABASE_URL only)
internal/db/queries/          sqlc source queries
internal/db/sqlc/             generated sqlc code (committed)
internal/server/              Fiber app: middleware, routes, error envelope
internal/auth/                custom auth: sessions, TOTP, Google (hand-written pgx queries)
internal/posts/               posts API + moderation-lite
internal/media/               image pipeline + R2/B2 storage
internal/engagement/          comments, likes, bookmarks, follows, profiles, notifications, reports
internal/notify/              notification insert helper (posts + engagement)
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

### Auth endpoints (`/api/v1/auth`, roadmap step 4)

Session cookie `vabobd_session`: opaque 32-byte token, HttpOnly, SameSite=Lax,
Secure when `BASE_URL` is https, `Domain` from `COOKIE_DOMAIN` when set
(production `.vabobd.top`), ~30-day rolling expiry. Only the SHA-256 hash is
stored; `ip_hash` is an HMAC, raw IPs are never stored. State-changing auth
requests with a non-allowlisted `Origin` header are rejected (`403
csrf_origin_mismatch`). Passwords are Argon2id (PHC-encoded). Login errors are
generic; failed logins lock out progressively per IP and per IP+email
(in-memory limiter, single-instance assumption).

| Method | Path | Notes |
|---|---|---|
| POST | `/signup` | `{email, username, display_name?, password, turnstile_token?}` → `201` + session; queues `email_verification` outbox mail. `409 email_taken` / `username_taken`. Turnstile enforced only when `TURNSTILE_SECRET_KEY` is set. |
| POST | `/login` | `{email, password, totp_code?}`; `401 invalid_credentials` generic, `401 totp_required` / `totp_invalid`, `403 account_not_active`, `429 rate_limited`. |
| POST | `/logout`, `/logout-all` | Revoke current / all sessions. |
| GET | `/me` | User + profile (incl. `bio`, `avatar_media_id` for edit-form prefill) + role/trust/trainer/`is_verified` (staff-granted badge, §4.1 — not email verification) + `email_verified`, `has_password`, `totp_enabled`, `totp_setup_required` (admin/moderator without TOTP). |
| GET | `/sessions` | Own active sessions, current marked. |
| DELETE | `/sessions/:id` | Revoke one own session. |
| POST | `/verify-email` | `{token}` single-use, 24h. |
| POST | `/resend-verification` | Authenticated; rate-limited. |
| POST | `/forgot-password` | Always generic `200`; queues `password_reset` outbox mail when the account exists. |
| POST | `/reset-password` | `{token, password}` single-use, 1h; revokes **all** sessions. |
| POST | `/set-password` | Google-only users set a first password; changing requires `current_password`. |
| PATCH | `/username` | Unique, 30-day cooldown (`409 username_cooldown`); first change free. |
| POST | `/totp/setup` | Returns `secret` + `otpauth_url`; secret stored AES-GCM-encrypted as pending. |
| POST | `/totp/confirm` | `{code}` activates TOTP; login then requires it. |
| POST | `/totp/disable` | `{password, code}`; `403 totp_mandatory` for admin/moderator. |
| GET | `/google/start` | Authorization code + PKCE; `?mode=link` (session required) links to the current account. `503 google_not_configured` when Google env is unset. |
| GET | `/google/callback` | Verifies state/nonce + ID token (JWKS RS256). Verified-email account auto-links; unverified existing account redirects to web `/login?error=google_link_required` (never auto-linked); new user redirects to web `/auth/google/complete` with a signed 15-minute pending cookie. |
| POST | `/google/complete` | `{username, display_name?}` creates verified passwordless account + session. |
| DELETE | `/google` | Unlink; `409 password_required` when no password is set. |

Email links and Google redirects go to the **first `ALLOWED_ORIGINS` origin**
(main-web, e.g. `https://vabobd.top/verify-email?token=…`); there is no
separate `WEB_BASE_URL`. Actual email sending is roadmap step 12 (Brevo
outbox worker); step 4 only queues `email_outbox` rows.

**Google console setup:** register redirect URI
`https://api.vabobd.top/api/v1/auth/google/callback` (i.e.
`BASE_URL + /api/v1/auth/google/callback`). Note REQUIREMENT.md §5.1 lists
`/auth/google/callback` as a [DEFAULT]; the implemented path follows the
`/api/v1` API prefix — flagged for owner confirmation, REQUIREMENT unchanged.

### Posts endpoints (roadmap step 5)

Hybrid trust model (REQUIREMENT §4.2): new verified users submit to
`pending` review; trusted/admin/official publish directly. Post states:
`draft → pending → published / rejected`, plus moderator `hidden`.
`view_count` is **not** incremented yet — view tracking is roadmap step 13.
Slugs auto-generate from ASCII title words (Bangla-only titles get
`post-<random>`; authors may set an explicit slug). Slug change after
publishing writes a redirect; the API answers old slugs with `301`.
Every `PATCH` writes a `post_revisions` row with the previous version.
A major edit (title or `block_json`) of a published post by a non-trusted
author returns it to `pending`. Block types are allowlisted; the raw
`html` block is admin/official only (§6.3). Daily limit for new users
comes from the `new_user_daily_post_limit` setting (UTC day, approximated
from `updated_at` of non-draft posts — no `submitted_at` column yet).
Auto-trust on approval uses `trusted_min_approved_posts` /
`trusted_min_account_age_days` settings and requires no rejected/hidden
posts. Featuring is admin-only. Non-owner access to a draft is `404`.

| Method | Path | Notes |
|---|---|---|
| GET | `/api/v1/categories` | Active categories in display order with published `post_count`. |
| GET | `/api/v1/tags?limit=` | Popular tags by published post count. |
| GET | `/api/v1/posts?sort=recent\|hot\|featured&category=&tag=&author=&cursor=&limit=` | Published only, cursor pagination, limit 1–50 (default 20), no `block_json` in list items. `sort=hot` ranks by hot score over the last 7 Asia/Dhaka calendar days: `valid_views×1 + likes×5 + comments×10` (visible comments only), tie-break newest first; zero-score posts fall back to recency. |
| GET | `/api/v1/sitemap/:kind?limit=&offset=` | Sitemap inventory: kind = `posts`\|`authors`\|`tags`\|`categories`. Complete paginated `{slug, updated_at}` list (authors: slug = username, only authors with a published post) plus `total`; limit 1–5000 (default 1000). Feeds the web per-kind sitemaps. |
| GET | `/api/v1/posts/:slug` | Published post with `block_json`; old slug → `301` to current slug. |
| POST | `/api/v1/posts` | Auth + verified email. Creates a **draft**. `{title, category_slug, tags?, block_json, excerpt?, featured_media_id?, slug?}`. |
| GET | `/api/v1/me/posts?status=` | Own posts, all statuses. |
| GET | `/api/v1/me/posts/:id` | Own post incl. draft/rejection reason. |
| PATCH | `/api/v1/posts/:id` | Own (or admin). Revision written; slug redirect on rename after publish. |
| POST | `/api/v1/posts/:id/submit` | Draft/rejected → `pending`, or `published` when trusted/admin/official. `409 duplicate_title`, `429 daily_post_limit`. |
| POST | `/api/v1/posts/:id/unpublish` | Published → draft. |
| DELETE | `/api/v1/posts/:id` | Soft delete. |
| GET | `/api/v1/moderation/pending` | Moderator/admin queue, oldest first. |
| POST | `/api/v1/moderation/posts/:id/approve` | → published; increments author `approved_post_count`; may auto-trust. |
| POST | `/api/v1/moderation/posts/:id/reject` | `{reason}` required → rejected. |
| POST | `/api/v1/moderation/posts/:id/hide` / `unhide` | Hidden ⇄ published. |
| POST | `/api/v1/moderation/posts/:id/feature` | Admin only. `{featured: bool}`. |


### Engagement endpoints (roadmap step 9)

Comments (one reply level), likes, bookmarks, follows, public profiles,
notifications, reports (REQUIREMENT §6.4). Writes require a verified
session (§4.1); suspended/banned sessions are rejected by auth. Post
list/detail responses now include `like_count` and `comment_count`
(visible comments only). Deleted comments are tombstones (body blanked,
replies remain); hidden comments disappear from public lists. New users
may include at most 2 links per comment; comment rate limit 10/min/user
(in-memory, single instance). Notifications are created on comment
(post author), reply (parent commenter **and** post author when they
differ), like (deduped while unread; a fresh one after read + re-like),
follow (and re-follow), post approve/reject, trainer
approve/reject/revoke and application submission (to admins), payout
approve/complete/reject, and verified-badge grant/revoke
(`account_verified` / `verification_removed`); never for self-actions.
Notification inserts are best-effort — a failure is logged server-side
(`notification insert failed`, structured `slog`) and never fails the
triggering comment/like/follow write. Report reasons
are the schema enum; one open report per reporter+target (`409
duplicate_report`).

| Method | Path | Notes |
|---|---|---|
| GET | `/api/v1/posts/:slug/comments?cursor=&limit=` | Published post; top-level oldest-first with `replies[]`; `comment_count`. |
| POST | `/api/v1/posts/:slug/comments` | Verified. `{body, parent_id?}` 1–2000 chars; `400 reply_to_reply`, `400 too_many_links`, `429 rate_limited`. |
| PATCH | `/api/v1/comments/:id` | Own visible comment; non-owner `404`. |
| DELETE | `/api/v1/comments/:id` | Own or moderator/admin; soft delete tombstone. |
| GET | `/api/v1/posts/:slug/engagement` | Public counts; `liked`/`bookmarked` flags when logged in, false for guests. |
| POST/DELETE | `/api/v1/posts/:slug/like` | Idempotent; returns `{liked, like_count}`. |
| POST/DELETE | `/api/v1/posts/:slug/bookmark` | Idempotent; returns `{bookmarked}`. |
| GET | `/api/v1/me/bookmarks` | Own bookmarked published posts, newest first. |
| PATCH | `/api/v1/me/profile` | Own profile only (no id parameter; the row is always the session user's). Verified email required, like other writes. `{display_name?, bio?, avatar_media_id?}` — absent fields are left alone, `avatar_media_id: null` removes the picture. Display name 1–80 chars, bio ≤280 chars, plain text. A new avatar must be media the same user uploaded with `purpose=avatar`; anything else is `400 invalid_avatar`. Returns `{profile}`. The replaced picture is left for orphan cleanup. |
| GET | `/api/v1/users/:username` | Public profile: bio, avatar id, trainer/trust/`is_verified`, joined, post/follower/following counts, `is_following`, `is_self`. Post/comment/search/bookmark author refs also carry `avatar_media_id` + `is_verified` for the green badge. |
| POST/DELETE | `/api/v1/users/:username/follow` | No self-follow; returns `{following, follower_count}`. |
| GET | `/api/v1/me/notifications?cursor=` | Newest first with actor + post slug/title. |
| GET | `/api/v1/me/notifications/unread-count` | `{unread_count}` for the header bell. |
| POST | `/api/v1/me/notifications/read` | `{ids:[...]}` or `{all:true}`. |
| POST | `/api/v1/reports` | Verified. `{target_type: post\|comment\|user, target_id, reason, details?}`. |
| GET | `/api/v1/moderation/reports?status=open` | Moderator/admin queue with target summary. |
| POST | `/api/v1/moderation/reports/:id/resolve` | `{status: resolved\|dismissed, note?}`; closed report `409`. |
| POST | `/api/v1/moderation/comments/:id/hide` / `unhide` | Moderator/admin. |

Verified badge (owner decision 2026-12-24, REQUIREMENT §4.1/§4.4):
`POST` / `DELETE /api/v1/admin/users/:id/verified-badge` grant and revoke
`profiles.is_verified` (with `verified_at`/`verified_by`). Both admins and
moderators may call them — the one exception to moderator read-only in the
admin API; the staff gate (role + mandatory TOTP) still applies, regular
users get `403 forbidden`. Grant/revoke are idempotent (repeating the
current state is a no-op), write `user.verified_badge_granted` /
`user.verified_badge_revoked` audit rows, and notify the account holder.
The badge grants no privilege. See `docs/admin.md`.

Unknown paths return `404 not_found`; unsupported methods on a known path
return `405 method_not_allowed`; panics return `500 internal_error` after being
logged with a stack trace and no panic value.

Every response includes `X-Request-ID`. Request logs are structured JSON
(`log/slog`) with method, path, status, latency, and request ID. Cookies,
headers, tokens, query strings, and `DATABASE_URL` are never logged.

## Configuration

Loaded from the environment at startup and validated fail-fast. Errors name the
variable (never its value). Future-step secrets (Brevo, R2/B2, payout key,
internal token) are intentionally **not** required yet and are not passed
into the `backend` container by `infra/docker-compose.yml` until code needs
them. Auth variables are passed explicitly (scoped-env pattern).

| Variable | Required now | Format | Notes |
|---|---|---|---|
| `DATABASE_URL` | yes | `postgres://…` or `postgresql://…` with host and database name | Only database credential. No Supabase anon/service-role keys anywhere. |
| `PORT` | yes | integer 1–65535 | HTTP listen port (8080 in Docker). |
| `BASE_URL` | yes | absolute `http(s)` URL | Public API base (`https://api.vabobd.top`); trailing slash trimmed. |
| `ALLOWED_ORIGINS` | yes | comma-separated origins | CORS allowlist with credentials. Wildcards are rejected. Production: `https://vabobd.top,https://officia.vabobd.top`. Localhost origins only when explicitly listed for development. |
| `AUTH_ENCRYPTION_KEY` | yes | base64-encoded 32 bytes | Encrypts TOTP secrets; keys IP hashing and auth cookie signing. Generate: `openssl rand -base64 32`. Rotating it invalidates TOTP secrets and signed cookies. |
| `COOKIE_DOMAIN` | no | bare domain | Session cookie domain; production `.vabobd.top`. Empty = host-only. |
| `GOOGLE_CLIENT_ID` / `GOOGLE_CLIENT_SECRET` | pair, optional | — | Both or neither (config error otherwise). Unset → Google endpoints return `503 google_not_configured`. |
| `TURNSTILE_SECRET_KEY` | no | — | When set, signup requires a valid Turnstile token. |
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
# set DATABASE_URL, PORT, BASE_URL, ALLOWED_ORIGINS, AUTH_ENCRYPTION_KEY (openssl rand -base64 32)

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

## Media pipeline (roadmap step 6, REQUIREMENT §8)

Every upload goes through the backend; **no original is stored**. Images are
decoded, resized, and re-encoded to WebP (quality 82), which strips
EXIF/metadata by construction. Pure-Go encoder (`gen2brain/webp`, MIT) keeps
the distroless static image — no libvips/cgo. Known limitation: EXIF
auto-orientation is not applied yet.

| Endpoint | Auth | Notes |
|---|---|---|
| `POST /api/v1/media` | session, verified email | multipart `file`, `purpose` inline\|featured\|avatar (persisted on the media row; profile editing requires `purpose=avatar`), `alt_text`. 10 MB max; JPEG/PNG/WebP/GIF sniffed by content (SVG rejected); 40 MP / 12000px caps. Inline long edge ≤1600; featured exactly 1200×630 (featured = OG); avatar 512×512; thumbnail 400 wide. Duplicate (same uploader + processed hash) returns existing media `200`. Daily quota: `media_daily_upload_limit` setting (50) and 200 MB/day → `429`. |
| `GET /api/v1/media/:id` | public | metadata + public URLs |
| `PATCH /api/v1/media/:id` | owner/admin | `alt_text` |
| `DELETE /api/v1/media/:id` | owner/admin | `409 in_use` when referenced by post featured/avatar/post_id |
| `POST /api/v1/moderation/media/cleanup` | admin | deletes unreferenced media older than 7 days |

Storage: R2 primary, B2 fallback, one S3-compatible abstraction
(`minio-go`); each row records provider + key. Config groups are
all-or-nothing: `R2_ACCOUNT_ID/R2_ACCESS_KEY_ID/R2_SECRET_ACCESS_KEY/R2_BUCKET/R2_PUBLIC_BASE_URL`
or `B2_KEY_ID/B2_APPLICATION_KEY/B2_BUCKET/B2_ENDPOINT/B2_REGION`
(+ optional `B2_PUBLIC_BASE_URL`). With neither configured, uploads return
`503 media_not_configured`. Keys: `media/<yyyy>/<mm>/<random>.webp` +
`-thumb.webp`, served from the public base URL (custom domain + CDN cache).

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
