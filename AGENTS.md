# AGENTS.md — rules for AI coding agents and contributors

`REQUIREMENT.md` is the source of truth for VaboBD. **Read it completely before doing anything in this repository.**

This file summarises the mandatory workflow and the project rules agents must not violate. If this file and `REQUIREMENT.md` disagree, `REQUIREMENT.md` wins. If a later instruction from the owner conflicts with `REQUIREMENT.md`, the later instruction wins and `REQUIREMENT.md` must be updated in the same PR.

How to read markers in `REQUIREMENT.md`:

- **[DECISION]** — decided by the project owner. Do not change without explicit approval.
- **[DEFAULT]** — proposed default. Implement it as written, make it admin-configurable where stated, and flag any change in the PR description.
- **[OPEN]** — not yet decided. Do not invent a product decision; implement the stated safe placeholder or ask the owner.

## Mandatory workflow (REQUIREMENT.md §3)

1. **One branch per feature/step/roadmap item.** Before starting any work, create a new branch, e.g. `feature/auth-email-login`, `feature/wallet-earning`, `fix/search-banglish`, `chore/ci-e2e`. Every roadmap item (§18) gets its own branch and PR.
2. **One branch = one piece of work.** Never mix two features in one branch/PR.
3. **Never work or push directly on `main`.**
4. **When the work is done, open a pull request.** The PR description must state:
   - what was built and which roadmap item it completes,
   - which tests were run and their results (name the exact checks; a bot review is not CI),
   - screenshots for any UI/design change,
   - risks, incomplete parts, and any `[DEFAULT]` changed.
5. **All CI checks must pass.**
6. **A real human reviews every PR. An agent must never merge its own PR.**
7. If review requests changes, fix them on the same branch and update the same PR.
8. **Never commit secrets.** `.env` files are never committed; `.env.example` contains names only. This repository is public — treat every committed file as world-readable.
9. **Database changes only through migrations in `supabase/migrations/`.** Never edit a migration that has been applied.
10. **Auth and wallet code require extra scrutiny and tests** (REQUIREMENT.md §16). Flag such PRs clearly.
11. **Never claim work is done, live, or verified without actually running the tests / checking the live page.** State exactly what was verified.
12. **Keep PRs small enough for a human to review.**

GitHub branch protection for `main` **is enabled** (ruleset "Protect main", verified 2026-12-23): 1 approving review required, squash merges only, conversation resolution required, 10 required status checks, and no bypass for anyone. Direct pushes to `main` are blocked by GitHub, not just by convention — still never attempt them, and never work around the ruleset (e.g. by asking for it to be disabled to land a change).

## Project rules (REQUIREMENT.md)

### Architecture and boundaries

- Monorepo with pnpm workspace and exactly four apps in v1: `apps/main-web`, `apps/admin`, `apps/main-backend`, `apps/mcp`.
- Stack: Next.js (App Router) + TypeScript for `main-web`; Go + Fiber with `pgx` + `sqlc` for `main-backend`; TypeScript (Node.js) for `mcp`; Supabase PostgreSQL only; Cloudflare R2 primary and Backblaze B2 archive storage; Brevo transactional email.
- Stack (`apps/admin`) **[DECISION, owner 2026-12-23]**: React + Vite + TypeScript client-side SPA, built to static files (`dist/`) and served from Vercel with SPA fallback rewrites and `noindex`.
- **Database access belongs to the Go backend only.** The backend env contains only `DATABASE_URL` for the database. No Supabase anon key or service-role key anywhere. Frontend, admin, and MCP hold **no** database credentials.
- **Auth is fully custom in Go.** Supabase Auth is not used; Supabase is the database only.
- **MCP works through the backend internal API only.** It never touches the database directly and must never access wallet, payouts, Vabna rate changes, user bans, or deleting other users' posts.
- **Every image upload (user and AI/MCP) goes through the Go backend image pipeline.** No bypass, no direct-to-R2 uploads.
- Authorization is enforced in Go. Row Level Security is enabled deny-all as a safety net only.
- REST API lives under `/api/v1` on `api.vabobd.top`. Internal MCP endpoints live under a separate internal prefix, authenticated separately, never exposed to browsers. Shared request/response types live in `packages/api-client`.
- `packages/blocks` is the **single source of truth** for the post block schema. Editor, post rendering, admin moderation preview, and MCP tool input schemas must derive from it. Never redefine block shapes in another language or app.
- Secrets live only in a server-side `.env`, never in Git. `.env.example` holds variable names only.

### Users, content, and money

- Trainer status, trust level, moderator/admin role, and verified status (green badge, granted/revoked by admin **or** moderator, no extra privilege — owner decision 2026-12-24) are four independent axes. Never collapse them into one enum.
- Post states: `draft → pending → published / rejected`, plus moderator `hidden`. Trusted users publish directly; new verified users' posts go to pending review. Thresholds and limits are admin-configurable settings, never hard-coded.
- Raw code policy: prebuilt animated blocks and presets for all users; advanced blocks/theme options for Trainer/trusted users; sanitized, post-scoped custom HTML/CSS with **no JavaScript** for admin/official AI only. No raw HTML/CSS/JS for regular users.
- Money rules: integer smallest-unit accounting only, never floats; `wallet_ledger` is append-only (entries are never edited or deleted; corrections are reversing entries; one unique idempotency key per entry); no user-to-user Vabna transfer in v1; concurrent payout requests must never double-pay (database transaction + idempotency, covered by integration tests).
- A valid earning view requires at least 30 seconds of active visible time plus scroll (admin-configurable); background-tab time does not count. Public view count uses lighter rules. Raw IP is not stored long-term, only a hash. Bangladesh mobile-operator shared IP/NAT must not be the sole blocking signal.
- Search must work in both Bangla and Banglish with typo tolerance.

### Design and content

- Frontend design source of truth (Figma): https://www.figma.com/design/sfZQlIDjNIRIg1FyP0yCFp. Inspect the Figma file directly before building or restyling UI; do not build from a verbal description.
- Premium design: cream background, dark green + gold, serif logo, pill navigation, rounded cards. Bangla-first UI; bundle/subset fonts so first paint is fast; respect `prefers-reduced-motion`.
- Homepage order: Featured → Hot → Recent → সব Category. Categories have **no** image and **no** icon.
- Search is VaboBD's own search. Placeholder: `খুঁজুন...`. No "ENHANCED BY Google" anywhere.
- Site content belongs to its authors; user data is not licensed to anyone. The VaboBD name, logo, and design identity are not covered by the code licence; clones must use a different name/brand.

### Licence and contributions

- Code is open source under **AGPL-3.0** (`LICENSE` at repo root). Anyone running a modified version as a network service must offer its source to its users.
- Follow the contribution/licence rule in `CONTRIBUTING.md`.

### Scope and testing

- Implement only the roadmap item for the current branch (REQUIREMENT.md §18). Do not add unrequested features.
- Test layers (REQUIREMENT.md §16): unit, integration against real PostgreSQL, Playwright E2E, visual, accessibility, and load. Money and auth behaviour must be proven by tests, not asserted.
- Fast checks run on every PR; heavy checks (full E2E, visual, load) run before merge to `main` and weekly.
- All email links are built from one configured base URL and verified at deploy time.
- `[OPEN]` items in `REQUIREMENT.md` §20 must not be silently decided. Use the stated safe placeholder or ask the owner.
