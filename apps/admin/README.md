# @vabobd/admin

VaboBD admin panel (roadmap step 10): React + Vite + TypeScript SPA, served as
static files from Vercel at `officia.vabobd.top` with SPA fallback rewrites
(`vercel.json`) and `noindex`. It holds no secrets and no database credentials;
it talks to the Go backend with the shared `.vabobd.top` session cookie
(`credentials: "include"`), and authorization is enforced in Go.

- API base: `VITE_API_BASE_URL`, default `https://api.vabobd.top`.
- Hash routing (`#/moderation`, `#/users`, …) — no router dependency.
- Admin/moderator only; mandatory TOTP setup is enforced in the UI when
  `/api/v1/auth/me` reports `totp_setup_required` (and in Go).

```sh
pnpm --filter @vabobd/admin dev        # local dev server
pnpm --filter @vabobd/admin lint
pnpm --filter @vabobd/admin typecheck
pnpm --filter @vabobd/admin test
pnpm --filter @vabobd/admin build      # dist/
```
