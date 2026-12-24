# VaboBD

**তোমার প্রতিটা ভাবনার মূল্য আছে।** — Every thought of yours has value.

VaboBD ([vabobd.top](https://vabobd.top)) is a Bangla community blogging platform: anyone can read, registered users can write, trusted users publish directly, and Trainers earn **Vabna (ভাবনা)** from valid views on their posts. An official AI account publishes posts through an MCP server.

## Status

**Live, building out.** Roadmap steps 1–16 are done and deployed: foundation, schema, backend, auth, posts API, media pipeline, main web, editor, engagement, moderation + admin SPA (`docs/admin.md`), search (`docs/search.md`), email via Brevo (`docs/email.md`), wallet/Vabna earning (`docs/wallet.md`), payouts (`docs/payouts.md`), the MCP server (`docs/mcp.md`), and legal/info pages. Live surfaces: main web on Vercel at [vabobd.top](https://vabobd.top), Go backend on the home server behind Cloudflare Tunnel at api.vabobd.top, admin SPA at officia.vabobd.top, and the MCP server on Manufact at mcp.vabobd.top with OAuth 2.1 login + consent on vabobd.top (`docs/mcp-oauth.md`). Step 17 (hardening: E2E/visual/accessibility/load tests, backup + restore, monitoring/alerts, staging) is in progress. Step 18 (launch: seed content, Founding Trainer recruitment, Search Console/analytics) is next.

- Product requirements and roadmap: [`REQUIREMENT.md`](REQUIREMENT.md)
- Agent and contributor rules: [`AGENTS.md`](AGENTS.md)
- Contribution workflow and licence rule: [`CONTRIBUTING.md`](CONTRIBUTING.md)
- Backend architecture, config, and endpoints: [`docs/backend.md`](docs/backend.md)
- Deploy runbook: [`docs/runbooks/deploy.md`](docs/runbooks/deploy.md)
- Backup and restore: [`docs/backup-restore.md`](docs/backup-restore.md)
- Monitoring and alerts: [`docs/monitoring.md`](docs/monitoring.md)

## Stack

| Layer | Choice |
|---|---|
| Main web | Next.js (App Router) + TypeScript — Vercel — `vabobd.top` |
| Admin panel | React + Vite + TypeScript (SPA) — Vercel (static) — `officia.vabobd.top` |
| Backend API | Go + Fiber, `pgx` + `sqlc` — home server, Docker + Cloudflare Tunnel — `api.vabobd.top` |
| MCP server | TypeScript (Node.js) — Manufact — `mcp.vabobd.top` |
| Database | Supabase PostgreSQL (database only; auth is custom in Go) |
| Image storage | Cloudflare R2 (primary) + Backblaze B2 (archive) |
| Email | Brevo (transactional only) |

## Repository layout

```text
apps/
  main-web/       Next.js public site
  admin/          React + Vite admin panel (SPA, builds to dist/)
  main-backend/   Go API, Docker, sqlc
  mcp/            TypeScript MCP server
packages/
  ui/             shared design components (main-web + admin)
  blocks/         post block schema + rendering (single source of truth)
  api-client/     shared API types + client
  config/         shared TS/lint config
supabase/         migrations/ + seed.sql
infra/            docker-compose, deploy.sh, backup
tests/            e2e, visual, load
docs/             decisions, runbooks
.github/          workflows, PR/issue templates, dependabot
```

## Prerequisites

- Node.js 22 or newer
- pnpm (the version is pinned in `package.json` → `packageManager`)
- Go 1.27 or newer (for `apps/main-backend`)
- Docker (for local PostgreSQL and container work)

## Development

```bash
pnpm install --frozen-lockfile
pnpm lint
pnpm typecheck
pnpm test
pnpm build
```

Backend:

```bash
cd apps/main-backend
go vet ./...
go test -race ./...
```

The workspace apps are empty skeletons, so the root tasks run nothing until a workspace package defines them.

Copy `.env.example` to `.env` for local use. Never commit `.env` files. Only the Go backend on the home server holds database, storage, and email secrets.

## Workflow

- One branch per feature/step/roadmap item. Never work or push directly on `main`.
- Open a pull request; all CI checks must pass; a human reviews and merges every PR. An agent must never merge its own PR.
- Database changes only via migrations in `supabase/migrations/`; never edit an applied migration.
- See [`CONTRIBUTING.md`](CONTRIBUTING.md) and [`AGENTS.md`](AGENTS.md) for the full rules.

## Security

Report vulnerabilities privately — see [`SECURITY.md`](SECURITY.md). Never open a public issue for a security problem.

## Licence

Code is licensed under **AGPL-3.0** — see [`LICENSE`](LICENSE). The VaboBD name, logo, and design identity are not covered by the code licence; clones must use a different name and brand. Site content belongs to its authors.
