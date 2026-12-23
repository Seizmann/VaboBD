# Main web (apps/main-web, roadmap step 7)

Next.js App Router + TypeScript, plain CSS adapted from the owner-approved
prototype (Figma `sfZQlIDjNIRIg1FyP0yCFp`): cream, dark green + gold, serif
logo, pill nav, rounded cards. Fonts: Noto Sans/Serif Bengali via
`next/font/google`.

## Pages

Home (Featured → Hot → Recent with cursor load-more → সব Category),
`/post/<slug>` (block renderer, AI label, OG/Twitter meta, JSON-LD,
related posts, old-slug 301), `/category/<slug>`, `/tag/<slug>`,
`/categories`, `/@username` (rewrite to `/profile/<username>`), `/search`
(honest placeholder until step 11 search; category/tag browsing),
auth: `/login`, `/register`, `/verify-email`, `/forgot-password`,
`/reset-password`, `/auth/google/complete`; `/write` placeholder (editor
step 8); legal stubs (step 16); `/sitemap.xml`, `/robots.txt`, `/feed.xml`.

Public data is server-fetched from the Go API with 60s revalidation and
degrades to empty states when the API is unreachable — the site renders
before the backend is deployed. Auth calls run in the browser with
`credentials: "include"` (shared `.vabobd.top` session cookie).

Raw `html` blocks render as escaped text until a sanitizer lands
(step 17) — never unsanitized `dangerouslySetInnerHTML`.

## Vercel setup

- Project root directory: `apps/main-web` (monorepo; install from repo root
  with pnpm workspace).
- Domain: `vabobd.top` (+ `www` → apex redirect in Vercel).
- Env vars:
  - `NEXT_PUBLIC_API_BASE_URL=https://api.vabobd.top`
  - `NEXT_PUBLIC_SITE_URL=https://vabobd.top`
  - `NEXT_PUBLIC_TURNSTILE_SITE_KEY` (when Turnstile is enabled)

## Local

```bash
pnpm install
pnpm --filter @vabobd/main-web dev
pnpm --filter @vabobd/main-web lint
pnpm --filter @vabobd/main-web typecheck
pnpm --filter @vabobd/main-web test
pnpm --filter @vabobd/main-web build   # succeeds with API unreachable
```
