<div align="center">

# VaboBD Main Web

The public reader and writer experience for VaboBD, the Bangla community blogging platform.

**Live:** [vabobd.top](https://vabobd.top) · **Monorepo:** [VaboBD root README](../../README.md)

</div>

## Overview

`apps/main-web` (`@vabobd/main-web`) is the public-facing web application: anyone can read, registered users can write, trusted users publish directly, and Trainers earn Vabna from valid views on their posts. It is a Next.js App Router application that talks to the Go backend over its REST API (`/api/v1` on `api.vabobd.top`).

This app holds **no database credentials and no secrets**. All authorization, data access, and money logic live in the Go backend ([`apps/main-backend`](../main-backend/README.md)); the web app only renders UI and calls the API with the user's session cookie.

## Tech stack

- **Next.js** (App Router) + **React** + **TypeScript**
- **Tiptap** for the animated block editor, built on the shared block schema in `packages/blocks` — the single source of truth for post block shapes, shared by the editor, the renderer, admin moderation preview, and the MCP server
- **Vitest** for unit tests, **ESLint** for linting
- Deployed on **Vercel**

## Features

- **Homepage** — Featured → Hot → Recent → all Categories, in that order; categories intentionally have no image and no icon
- **Animated block editor and renderer** — Tiptap-based writing experience with prebuilt animated blocks and presets, plus a matching server-rendered post view
- **Search** — VaboBD's own Bangla and Banglish search with autocomplete (no third-party search branding)
- **Engagement** — comments, likes, bookmarks, follows, and notifications
- **Wallet UI** — Vabna balance, earning history, and payout requests (all accounting enforced by the backend)
- **Trainer application** — apply to become a Trainer and earn from valid views
- **Auth pages** — register, login, password reset, and email verification flows backed by the backend's custom auth
- **OAuth consent page** — the consent screen for MCP clients connecting through OAuth 2.1
- **Legal and info pages** — terms, privacy, content policy, AI policy, earning rules, about, and contact
- **SEO** — dynamic sitemaps (`sitemap.xml`, `sitemaps/`), `robots.ts`, and an RSS feed (`feed.xml`)
- **Reader tools and safety** — in-post reader tools, view tracking for earning validation, and an external-link guard that warns before leaving the site

## Project structure

```text
src/
├── app/          # App Router routes: homepage, post, search, profile,
│                 # auth pages, wallet/bookmarks/notifications, legal
│                 # pages, oauth consent, sitemaps, robots, feed
├── components/   # UI components, block renderer, engagement widgets,
│                 # search box, wallet and trainer UI
│   └── editor/   # Tiptap write editor and block field editors
└── lib/          # API client, editor helpers, sitemap/wallet/trainer
                  # logic (with colocated *.test.ts files)
```

## Local development

From the repository root (pnpm workspace):

```sh
pnpm install
pnpm --filter @vabobd/main-web dev        # local dev server
pnpm --filter @vabobd/main-web build      # production build
pnpm --filter @vabobd/main-web start      # serve the production build
pnpm --filter @vabobd/main-web lint
pnpm --filter @vabobd/main-web typecheck
pnpm --filter @vabobd/main-web test
```

A running backend is needed for real data; point `NEXT_PUBLIC_API_BASE_URL` at it (see below).

## Environment variables

Names only — see the root [`.env.example`](../../.env.example) for the full list. Values are set in Vercel; never commit real values.

| Variable | Purpose |
| --- | --- |
| `NEXT_PUBLIC_API_BASE_URL` | Base URL of the Go backend API |
| `NEXT_PUBLIC_SITE_URL` | Canonical public URL of this site |
| `NEXT_PUBLIC_TURNSTILE_SITE_KEY` | Cloudflare Turnstile site key (public) |
| `NEXT_PUBLIC_ANALYTICS_ID` | Analytics identifier |

All variables are `NEXT_PUBLIC_*` and therefore browser-visible by design. No database, storage, or email secrets belong in this app.

## Deployment

Deployed on **Vercel** as the production site at [vabobd.top](https://vabobd.top). Merges to `main` deploy automatically; environment variables are managed in the Vercel project settings.

## Testing

```sh
pnpm --filter @vabobd/main-web test       # Vitest unit tests
pnpm --filter @vabobd/main-web lint
pnpm --filter @vabobd/main-web typecheck
```

Tests are colocated with the code they cover (`*.test.ts` / `*.test.tsx` under `src/`).

## Related docs

- [Web app notes](../../docs/web.md)
- [Search](../../docs/search.md)
- [Wallet and Vabna earning](../../docs/wallet.md)
- [MCP OAuth and consent flow](../../docs/mcp-oauth.md)
- [Backend API](../../docs/backend.md)
- [Deploy runbook](../../docs/runbooks/deploy.md)

## Licence

AGPL-3.0, as part of the [VaboBD monorepo](../../README.md). The VaboBD name, logo, and design identity are not covered by the code licence.
