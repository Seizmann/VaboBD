# Admin panel (roadmap step 10)

`apps/admin` — React + Vite + TypeScript SPA, Bangla UI, cream/dark-green/gold
tokens matching main-web. Served static from Vercel at `officia.vabobd.top`
(spelling intentional), `noindex`, SPA fallback via `apps/admin/vercel.json`
rewrites. Hash routing, no router dependency.

## Access model

- Login uses the same session cookie (`.vabobd.top`) as main-web; API calls
  send `credentials: "include"` and pass the backend CSRF Origin check.
- **Backend `ALLOWED_ORIGINS` must include `https://officia.vabobd.top`**
  (alongside `https://vabobd.top`) or every admin request fails CSRF/CORS.
- Role `user` sees a denied screen. Moderators are read-only (dashboard,
  moderation queue, users/applications/settings lists) with one
  owner-decided exception (2026-12-24): granting/revoking the verified
  badge, which both admins and moderators may do. All other mutations —
  role/status/trust/trainer badge, application approve/reject, settings,
  audit log, email outbox — are admin-only, enforced in Go.
- **Mandatory TOTP** for moderator/admin (REQUIREMENT §13): staff without a
  confirmed TOTP secret get `403 totp_setup_required` from every
  `/api/v1/admin/*` endpoint; the SPA shows a setup screen (secret +
  otpauth URL text, confirm with a code). A pending (unconfirmed) secret
  does not count as enabled.
- Every admin mutation writes `audit_log` in the same transaction (plus
  `moderation_actions` where its enum fits).

## Sections

Dashboard stats · moderation queue (pending posts approve/reject/hide/
feature, reports resolve/dismiss, comment hide — existing `/moderation/*`
endpoints) · users (search; role/status/trust/trainer-badge actions;
verified-badge grant/revoke for admin **and** moderator, idempotent,
audit-logged, account holder notified — `POST`/`DELETE
/api/v1/admin/users/:id/verified-badge`; self-demote and last-admin
demotion are blocked server-side; suspend/ban revokes live sessions) · Trainer applications (approve with optional
Founding flag, reject with reason; notifications sent) · settings (typed
editor, type-checked against the stored JSON type server-side) · audit log ·
email outbox (read-only; payload token/link/secret fields redacted
server-side, raw tokens are never returned).

Trainer applications arrive through the user-facing apply endpoint
(step 17): `POST /api/v1/me/trainer-application` (verified users;
message 20–2000 chars; optional own `sample_post_id`; one pending at a
time; already-approved Trainers get 409). Applying sets
`trainer_status='pending'` and notifies every active admin in-app.
`GET /api/v1/me/trainer-application` returns the applicant's latest
application or `{application: null}`. Founding Trainer badge is
permanent: revoking the badge never clears `is_founding_trainer`.

## Deploy (Vercel)

1. New Vercel project from `Seizmann/VaboBD`, **Root Directory
   `apps/admin`**, framework Vite (build `pnpm build`, output `dist`).
2. Env: `VITE_API_BASE_URL=https://api.vabobd.top` (default already).
   No database/storage secrets in the admin environment, ever.
3. Domain `officia.vabobd.top`.
4. Backend `.env` `ALLOWED_ORIGINS` add `https://officia.vabobd.top`,
   redeploy backend (`./infra/deploy.sh pull` after merge, or restart).
5. First admin: promote via SQL once (see runbooks), then log in and
   complete TOTP setup before anything else works.
