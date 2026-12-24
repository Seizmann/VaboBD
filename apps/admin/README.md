<div align="center">

# VaboBD Admin

The moderation and operations panel for VaboBD administrators and moderators.

**Live:** [officia.vabobd.top](https://officia.vabobd.top) · **Monorepo:** [VaboBD root README](../../README.md)

</div>

## Overview

`apps/admin` (`@vabobd/admin`) is a React + Vite + TypeScript single-page application, built to static files and served from Vercel at [officia.vabobd.top](https://officia.vabobd.top) with SPA fallback rewrites (`vercel.json`) and `noindex`.

It holds **no secrets and no database credentials**. It talks to the Go backend ([`apps/main-backend`](../main-backend/README.md)) using the shared `.vabobd.top` session cookie (`credentials: "include"`), and all authorization is enforced in Go — the UI only reflects what the API allows.

Access is restricted to admin and moderator roles. **TOTP two-factor setup is mandatory**: when `/api/v1/auth/me` reports `totp_setup_required`, the UI forces setup before anything else (and the backend enforces it independently). Moderators are read-only across the panel, with one deliberate exception: they can toggle whether a post is featured.

## Tech stack

- **React** + **TypeScript**, built with **Vite**
- Hash routing (`#/moderation`, `#/users`, …) — no router dependency
- **Vitest** for unit tests, **ESLint** for linting
- Deployed as static files on **Vercel**

## Features

- **Dashboard** — platform overview and key counts
- **Moderation** — review pending posts, hide or restore content, toggle featured status, and preview posts rendered from the shared `packages/blocks` schema
- **Users** — inspect accounts, roles, trust levels, and Trainer status (three independent axes, never collapsed into one)
- **Trainer applications** — review and decide applications to become a Trainer
- **Wallet** — inspect Vabna balances and ledger activity
- **Payouts** — review and process payout requests
- **Email outbox** — inspect queued, sent, and failed transactional email
- **Search insight** — see what readers are searching for
- **Settings** — admin-configurable thresholds and limits (publishing trust, earning rules, AI posting limits, and similar)
- **Audit log** — a record of administrative actions, so every change is attributable

## Project structure

```text
src/
├── App.tsx        # hash routing, auth gate, mandatory TOTP setup
├── main.tsx       # entry point
├── components/    # auth components and shared UI primitives
├── lib/           # API client and helpers (with colocated tests)
└── pages/         # Dashboard, Moderation, Users, TrainerApplications,
                   # Wallet, Payouts, EmailOutbox, SearchInsight,
                   # Settings, AuditLog
index.html         # SPA shell
vercel.json        # SPA fallback rewrites and noindex
vite.config.ts     # Vite configuration
```

## Local development

From the repository root (pnpm workspace):

```sh
pnpm install
pnpm --filter @vabobd/admin dev        # local dev server
pnpm --filter @vabobd/admin build      # typecheck + build to dist/
pnpm --filter @vabobd/admin preview    # preview the production build
pnpm --filter @vabobd/admin lint
pnpm --filter @vabobd/admin typecheck
pnpm --filter @vabobd/admin test
```

The API base defaults to `https://api.vabobd.top`; override it with `VITE_API_BASE_URL` to develop against a local backend.

## Environment variables

Names only — see the root [`.env.example`](../../.env.example) for the full list. Values are set in Vercel; never commit real values.

| Variable | Purpose |
| --- | --- |
| `VITE_API_BASE_URL` | Base URL of the Go backend API (defaults to `https://api.vabobd.top`) |
| `VITE_TURNSTILE_SITE_KEY` | Cloudflare Turnstile site key (public) |
| `VITE_ANALYTICS_ID` | Analytics identifier |

All variables are `VITE_*` and therefore browser-visible by design. No database, storage, or email secrets belong in this app.

## Deployment

Deployed on **Vercel** as a static site at [officia.vabobd.top](https://officia.vabobd.top). Merges to `main` deploy automatically; `vercel.json` provides the SPA fallback rewrites and `noindex` headers so the panel stays out of search indexes.

## Testing

```sh
pnpm --filter @vabobd/admin test       # Vitest unit tests
pnpm --filter @vabobd/admin lint
pnpm --filter @vabobd/admin typecheck
```

Tests are colocated with the code they cover (`*.test.ts` under `src/lib/`).

## Related docs

- [Admin panel notes](../../docs/admin.md)
- [Backend API](../../docs/backend.md)
- [Wallet and Vabna earning](../../docs/wallet.md)
- [Payouts](../../docs/payouts.md)
- [Email](../../docs/email.md)
- [Search](../../docs/search.md)
- [Deploy runbook](../../docs/runbooks/deploy.md)

## Licence

AGPL-3.0, as part of the [VaboBD monorepo](../../README.md). The VaboBD name, logo, and design identity are not covered by the code licence.
