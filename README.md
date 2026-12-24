<div align="center">

<img src="docs/assets/banner.svg" alt="VaboBD.top — Bangla community blogging platform" width="100%"/>

**Every thought of yours has value.**

[![CI](https://github.com/Seizmann/VaboBD/actions/workflows/ci.yml/badge.svg)](https://github.com/Seizmann/VaboBD/actions/workflows/ci.yml)
[![Integration](https://github.com/Seizmann/VaboBD/actions/workflows/integration.yml/badge.svg)](https://github.com/Seizmann/VaboBD/actions/workflows/integration.yml)
[![E2E](https://github.com/Seizmann/VaboBD/actions/workflows/e2e.yml/badge.svg)](https://github.com/Seizmann/VaboBD/actions/workflows/e2e.yml)
[![Security](https://github.com/Seizmann/VaboBD/actions/workflows/security.yml/badge.svg)](https://github.com/Seizmann/VaboBD/actions/workflows/security.yml)
[![License: AGPL-3.0](https://img.shields.io/badge/license-AGPL--3.0-0a3d2c.svg)](LICENSE)

[**Live site**](https://vabobd.top) · [Admin panel](https://officia.vabobd.top) · [API health](https://api.vabobd.top/healthz) · [MCP server](https://mcp.vabobd.top/health) · [Requirements](REQUIREMENT.md) · [Contributing](CONTRIBUTING.md)

</div>

---

## About

**VaboBD** is a Bangla-first community blogging platform. Anyone can read; registered users write with an animated block editor; trusted users publish directly; and **Trainers** earn **Vabna**, the platform's internal currency, from valid views on their posts — redeemable through mobile banking and bank payouts. An official AI account publishes through a Model Context Protocol (MCP) server, with a visible AI label on every AI-assisted post.

The platform is live and in active development. Product decisions, defaults, and the roadmap live in [`REQUIREMENT.md`](REQUIREMENT.md), which is the single source of truth for this repository.

## Highlights

- **Animated block editor** — 16 block types (headings, callouts, timelines, accordions, tables, galleries, and more) with animation presets, themes, and live preview. One shared schema in `packages/blocks` drives the editor, published rendering, admin preview, and MCP tools.
- **Trust-based publishing** — new users' posts go to review; trusted users publish directly; Trainer status, trust level, and staff role are three independent axes.
- **Vabna wallet and payouts** — integer-only accounting, append-only ledger, 30-day earning hold, idempotent payout requests, encrypted payout destinations.
- **Valid-view earning** — a view earns only after 30 seconds of active, visible reading plus scroll; author, staff, and bot views are excluded; raw IP addresses are never stored.
- **Bangla + Banglish search** — PostgreSQL full-text search with trigram typo tolerance and admin-extendable synonyms (searching `bkash` finds the Bangla spelling).
- **Custom authentication** — email/password and Google sign-in implemented in Go, opaque revocable sessions, TOTP two-factor for staff. No third-party auth provider.
- **Image pipeline** — every upload passes through the backend: resized, re-encoded to WebP, metadata stripped, originals never stored.
- **MCP server with OAuth 2.1** — AI clients connect with a login and consent flow on the main site and publish through the backend's internal API. No database access, no wallet access.
- **Moderation and admin** — separate admin SPA with mandatory TOTP, audit-logged mutations, trainer applications, payout management, and search insights.

## Architecture

```mermaid
flowchart LR
    Reader["Reader / Writer"] --> Web["main-web<br/>Next.js · Vercel<br/>vabobd.top"]
    Staff["Admin / Moderator"] --> Admin["admin<br/>React + Vite SPA · Vercel<br/>officia.vabobd.top"]
    AI["AI client"] --> MCP["mcp<br/>TypeScript · Manufact<br/>mcp.vabobd.top"]
    Web --> API["main-backend<br/>Go + Fiber · home server<br/>api.vabobd.top"]
    Admin --> API
    MCP -->|"internal API"| API
    API --> DB[("Supabase<br/>PostgreSQL")]
    API --> R2["Cloudflare R2<br/>media.vabobd.top"]
    API --> Brevo["Brevo<br/>transactional email"]
```

Only the Go backend holds database, storage, and email credentials. The frontends and the MCP server never touch the database directly.

## Tech stack

| Layer | Technology | Hosting |
|---|---|---|
| Main web | Next.js (App Router), TypeScript, Tiptap | Vercel — [vabobd.top](https://vabobd.top) |
| Admin panel | React, Vite, TypeScript (static SPA) | Vercel — [officia.vabobd.top](https://officia.vabobd.top) |
| Backend API | Go, Fiber, pgx, sqlc | Home server, Docker + Cloudflare Tunnel — api.vabobd.top |
| MCP server | TypeScript, Express, MCP SDK | Manufact — mcp.vabobd.top |
| Database | PostgreSQL (Supabase, database only) | Supabase |
| Media storage | Cloudflare R2 (primary), Backblaze B2 (archive) | media.vabobd.top |
| Email | Brevo transactional API with outbox retries | — |
| Monorepo | pnpm workspaces, Turborepo | — |

## Repository layout

```text
apps/
  main-web/        Next.js public site and editor
  admin/           React + Vite admin panel (SPA, static dist/)
  main-backend/    Go API (Fiber, pgx, sqlc), Docker image
  mcp/             TypeScript MCP server for AI publishing
packages/
  blocks/          Post block schema — single source of truth
  api-client/      Shared API types and client
  ui/              Shared design components
  config/          Shared TypeScript / lint configuration
supabase/
  migrations/      Database migrations (the only way schema changes)
  seed.sql         Local/preview seed data
infra/             Docker Compose, deploy and backup scripts
tests/             Playwright E2E, visual, and load tests
docs/              Architecture, runbooks, and operations guides
```

Each app has its own README: [main-web](apps/main-web/README.md) · [main-backend](apps/main-backend/README.md) · [admin](apps/admin/README.md) · [mcp](apps/mcp/README.md).

## Getting started

### Prerequisites

- Node.js 22 or newer
- pnpm (version pinned in `package.json` via `packageManager`)
- Go 1.27 or newer (backend)
- Docker (local PostgreSQL and container work)

### Install and check

```bash
pnpm install --frozen-lockfile
pnpm lint
pnpm typecheck
pnpm test
pnpm build
# or everything at once:
pnpm check
```

### Backend

```bash
cd apps/main-backend
go vet ./...
go test -race ./...
```

### Configuration

Copy `.env.example` to `.env` for local development and fill in values for the apps you run. **Never commit `.env` files or real secret values** — this repository is public. Only the backend environment holds database, storage, and email secrets; frontends receive public configuration only.

## Development workflow

- One branch per feature, fix, or roadmap item. Never push directly to `main`.
- Every change lands through a pull request with a human review. All 10 required CI checks must pass: frontend lint/typecheck/test/build, Go format/vet/lint/test (race), integration tests against real PostgreSQL, migrations on an empty database, Playwright E2E, gitleaks, dependency review, CodeQL (TypeScript and Go), and Docker image scan.
- Database changes only through migrations in `supabase/migrations/`; never edit an applied migration.
- Auth and wallet code require extra scrutiny and tests.

See [`CONTRIBUTING.md`](CONTRIBUTING.md) for the contribution and licence rules and [`AGENTS.md`](AGENTS.md) for contributor and agent conventions.

## Deployment

| Surface | How it ships |
|---|---|
| main-web, admin | Vercel, deployed from `main` |
| main-backend | GHCR image (`ghcr.io/seizmann/vabobd-backend`) pulled on the home server via `infra/deploy.sh`, exposed through Cloudflare Tunnel |
| mcp | Manufact, production deploys from `main` only |
| Database | Supabase migrations applied from `supabase/migrations/` |

Operational guides: [deploy runbook](docs/runbooks/deploy.md) · [backup and restore](docs/backup-restore.md) · [monitoring](docs/monitoring.md) · [backend](docs/backend.md) · [admin](docs/admin.md) · [search](docs/search.md) · [email](docs/email.md) · [wallet](docs/wallet.md) · [payouts](docs/payouts.md) · [MCP](docs/mcp.md) · [MCP OAuth](docs/mcp-oauth.md).

## Security

Please report vulnerabilities privately as described in [`SECURITY.md`](SECURITY.md). Do not open a public issue for a security problem.

## License

Code is licensed under **AGPL-3.0** — see [`LICENSE`](LICENSE). Anyone running a modified version as a network service must offer its source to its users.

The VaboBD name, logo, and design identity are **not** covered by the code licence; forks and clones must use a different name and brand. Site content belongs to its authors, and user data is not licensed to anyone.

<div align="center">

Built in Bangladesh, for Bangla readers and writers everywhere.

</div>
