# VaboBD — Product Requirements Document (PRD)

**Project:** VaboBD (VaboBD.top)
**Repository:** https://github.com/Seizmann/VaboBD.git
**Status:** Approved planning baseline, 2026-12-23
**Audience:** AI coding agents (Codex, Claude Code, Antigravity, Z Code) and human contributors
**Licence:** AGPL-3.0 (code only; see §19)

> **How to read this document**
>
> - **[DECISION]** — decided by the project owner (Sijan). Do not change without explicit approval.
> - **[DEFAULT]** — proposed default. Implement it as written, make it admin-configurable where stated, and flag any change in the PR description.
> - **[OPEN]** — not yet decided. Do not invent a product decision; implement the stated safe placeholder or ask.
>
> If this document conflicts with a later instruction from the owner, the later instruction wins and this document must be updated in the same PR.

---

## 1. Product summary

VaboBD is a Bangla community blogging platform in the spirit of TrickBD: anyone can read, registered users can write, trusted users publish directly, and **Trainers** earn **Vabna (ভাবনা)**, VaboBD's internal currency, from valid views on their posts. An official AI account also publishes posts through an MCP server.

Brand line: **“তোমার প্রতিটা ভাবনার মূল্য আছে।”** (Every thought of yours has value.)

### 1.1 Goals

- **[DECISION]** Reach and retention first, revenue second. The platform must be something Bangladeshi users actually adopt, share, and return to.
- **[DECISION]** Content is open to all topics, like TrickBD — no narrow niche. Quality rules still apply (no copied posts, no fraud/false claims).
- **[DECISION]** Open source under AGPL-3.0. Earning logic is transparent by design.
- Fast on low-end Android phones and slow mobile data. Bangla-first UI.

### 1.2 Non-goals for v1

- No native mobile app (responsive web; PWA basics only if cheap).
- No Facebook login. No group chat, DMs, or social feed beyond follows/notifications.
- No user-to-user Vabna transfer.
- No raw HTML/CSS/JS for regular users.
- No marketing email/newsletter.

---

## 2. Architecture

### 2.1 Stack [DECISION]

| Layer | Choice | Hosting | Domain |
|---|---|---|---|
| Main web | Next.js (App Router) + TypeScript | Vercel | `vabobd.top` |
| Admin panel | React + Vite + TypeScript (SPA) **[DECISION]** | Vercel (static) | `officia.vabobd.top` (spelling is intentional) |
| Backend API | Go + Fiber, `pgx` + `sqlc` | Owner's home server, Docker + Cloudflare Tunnel | `api.vabobd.top` |
| MCP server | TypeScript (Node.js) | Manufact | `mcp.vabobd.top` |
| Database | Supabase PostgreSQL only | Supabase (Singapore region [DEFAULT]) | — |
| Image storage | Cloudflare R2 (primary) | Cloudflare, CDN custom domain | `img.vabobd.top` [DEFAULT] |
| Backup/archive storage | Backblaze B2 | Backblaze | — |
| Email | Brevo (transactional only) | Brevo | `no-reply@vabobd.top` [DEFAULT] |

Rules:

- **[DECISION]** Monorepo, pnpm workspace, exactly four apps in v1: `apps/main-web`, `apps/admin`, `apps/main-backend`, `apps/mcp`.
- **[DECISION]** Admin panel (`apps/admin`) is a React + Vite + TypeScript client-side SPA (owner decision, 2026-12-23), served as static files from Vercel with SPA fallback rewrites; see §13.
- **[DECISION]** `apps/main-web` remains Next.js (App Router) + TypeScript.
- **[DECISION]** Fully custom auth in Go. **Not** Supabase Auth. Supabase is the database only.
- **[DECISION]** Backend env contains only `DATABASE_URL` for the database. No Supabase anon key, no service-role key anywhere in any app. Frontend/admin/MCP hold **no** database credentials at all.
- **[DECISION]** MCP works through the backend internal API. It never touches the database directly.
- **[DECISION]** Every image upload (user or AI/MCP) passes through the Go backend image pipeline. No bypass, no direct-to-R2 uploads.
- Authorization is enforced in Go. Row Level Security is enabled deny-all as a safety net only.

### 2.2 Repository structure [DECISION]

```text
VaboBD/
├── REQUIREMENT.md
├── AGENTS.md                  # rules for all AI agents
├── CLAUDE.md                  # points to AGENTS.md; do not duplicate rules
├── README.md
├── LICENSE                    # AGPL-3.0
├── SECURITY.md
├── CONTRIBUTING.md
├── .env.example               # names only, never values
├── .gitignore
├── .editorconfig
├── package.json
├── pnpm-workspace.yaml
├── turbo.json
├── .github/
│   ├── workflows/             # ci, backend, integration, e2e, security, migration, weekly
│   ├── pull_request_template.md
│   ├── ISSUE_TEMPLATE/
│   └── dependabot.yml
├── apps/
│   ├── main-web/              # Next.js · Vercel · vabobd.top
│   │   └── src/{app,components,lib}
│   ├── admin/                 # React + Vite SPA · Vercel · officia.vabobd.top
│   │   └── src/{app,components,lib}
│   ├── main-backend/          # Go · Fiber · home server · api.vabobd.top
│   │   ├── cmd/server/
│   │   ├── internal/{auth,posts,media,wallet,moderation,search,email,jobs,db}
│   │   ├── Dockerfile
│   │   └── go.mod
│   └── mcp/                   # TypeScript · Manufact · mcp.vabobd.top
│       └── src/
├── packages/
│   ├── ui/                    # shared design components (main-web + admin)
│   ├── blocks/                # editor block schema + rendering (single source of truth)
│   ├── api-client/            # shared API types + client
│   └── config/                # shared TS/lint config
├── supabase/
│   ├── migrations/
│   └── seed.sql
├── infra/
│   ├── docker-compose.yml     # backend + cloudflared
│   ├── deploy.sh              # pull / build / rollback / status / logs
│   └── backup/
├── tests/{e2e,visual,load}
└── docs/{decisions,runbooks}
```

`packages/blocks` is the single source of truth for the post block schema. Editor, post rendering, admin moderation preview, and MCP tool input schemas must all derive from it. Never redefine block shapes in another language or app.

### 2.3 Design

- **[DECISION]** Frontend design source of truth (Figma): https://www.figma.com/design/sfZQlIDjNIRIg1FyP0yCFp
- **[DECISION]** Premium design: cream background, dark green + gold, serif logo, pill navigation, rounded cards.
- **[DECISION]** Homepage order: Featured → Hot → Recent → সব Category. Categories section after Recent Posts. Category has **no** image and **no** icon.
- **[DECISION]** Search is VaboBD's own search. Placeholder: `খুঁজুন...`. No “ENHANCED BY Google” anywhere.
- Inspect the Figma file directly before building or restyling UI. Do not build from a verbal description of the design.
- Bangla font must render correctly everywhere; bundle/subset fonts so first paint is fast. Respect `prefers-reduced-motion`.

---

## 3. Workflow rules for AI coding agents [DECISION]

These rules are mandatory and must also be written into `AGENTS.md` and `CONTRIBUTING.md`.

1. **One branch per feature/step/roadmap item.** Before starting any feature, create a new branch, e.g. `feature/auth-email-login`, `feature/wallet-earning`, `fix/search-banglish`, `chore/ci-e2e`.
2. One branch = one piece of work. Never mix two features in one branch/PR.
3. **Never work or push directly on `main`.**
4. When the work is done, **open a pull request**. The PR description must state:
   - what was built and which roadmap item it completes,
   - which tests were run and their results (name the exact checks; a bot review is not CI),
   - screenshots for any UI/design change,
   - risks, incomplete parts, and any [DEFAULT] changed.
5. All CI checks must pass.
6. **A real human reviews every PR. An agent must never merge its own PR.**
7. If review requests changes, fix them on the same branch and update the same PR.
8. Never commit secrets. `.env` files are never committed; `.env.example` contains names only.
9. Database changes only through migrations in `supabase/migrations/`. Never edit a migration that has been applied.
10. Auth and wallet code require extra scrutiny and tests (see §16). Flag such PRs clearly.
11. Never claim work is done, live, or verified without actually running the tests / checking the live page. State exactly what was verified.
12. Keep PRs small enough for a human to review.

GitHub branch protection for `main` [DEFAULT, owner to enable]: require PR, require CI checks, require at least one human review, block direct pushes.

---

## 4. Users, roles, and trust model

### 4.1 Roles [DECISION]

- **Guest** — read, search, browse categories.
- **Registered user** (email verified) — comment, like, bookmark, follow, submit posts.
- **Trusted user** — publishes directly without review.
- **Trainer** — separate badge/status (not a posting permission). Carries featured-post eligibility and earning eligibility.
- **Moderator** — content moderation only. Cannot touch money, Vabna rates, or payouts [DEFAULT].
- **Admin** — everything, including settings, rates, payouts.
- **Official account** — publishes AI/MCP posts. Posts carry a small AI label [DECISION]; exact wording [DEFAULT]: `VaboBD Official · AI সহায়তায় তৈরি`.
- **Verified account** — carries a green verified badge next to the name (profile, post author card, comments, post lists). Granted and revoked by admins **and** moderators [DECISION, owner 2026-12-24]. It is a recognition badge only: it grants no publishing, moderation, or earning privilege. Not to be confused with email verification.

Trainer status, trust level, moderator/admin role, and verified status are four independent axes. Never collapse them into one enum.

### 4.2 Hybrid trust model [DECISION]

- New verified users' posts go to **pending review**.
- Trusted users publish directly.
- [DEFAULT] Trusted after 5 approved posts + 7-day-old account + no violations. Thresholds are admin-configurable settings, never hard-coded.
- [DEFAULT] New-user limits: 1–2 posts/day, limited external links, limited links in comments. Admin-configurable.
- [DEFAULT] A violation can return a trusted user to review.
- Post states: `draft → pending → published / rejected`, plus moderator `hidden`. Rejection includes a reason shown to the author.
- [DEFAULT] Major edits or new external links after publication return the post to review.
- Duplicate title/content checks and copy/plagiarism reporting are required.

### 4.3 Founding Trainers [DECISION: concept; DEFAULT: numbers]

Launch includes Founding Trainer recruitment alongside AI seed content. [DEFAULT] First 50 approved Trainers receive a permanent Founding Trainer badge that cannot be earned later.

### 4.4 Profile editing and verified badge [DECISION, owner 2026-12-24]

- A user edits **only their own** profile: profile picture (upload/change/remove through the backend image pipeline, §8), display name, and bio. The Edit Profile option appears only on the user's own profile; other profiles show Follow. Username changes stay on the existing cooldown flow (§5).
- The verified badge (§4.1) is selected by staff: admins and moderators grant/revoke it from the admin panel. Every grant/revoke is audit-logged and notified to the account holder. Verified status is stored on the profile with who granted it and when.

---

## 5. Authentication [DECISION unless marked]

- Fully custom auth implemented in the Go backend. Supabase Auth is not used.
- V1 login methods: **email/password + Google**. No Facebook in v1.
- **Opaque session cookie**, not JWT + refresh tokens:
  - Random session token in an `HttpOnly`, `Secure` cookie; only its hash is stored in the database.
  - Sessions are revocable immediately (single session and “log out everywhere”).
  - Cookie domain `.vabobd.top` so `vabobd.top`, `api.vabobd.top`, and `officia.vabobd.top` share the session [DEFAULT].
  - CSRF protection: `SameSite` cookie + Origin checks on state-changing requests [DEFAULT].
  - [DEFAULT] ~30-day rolling session lifetime.
- [DEFAULT] Argon2id password hashing; password length 8–128.
- [DEFAULT] Turnstile on signup; login rate limits by IP and email with progressive lockout; generic login errors (no account enumeration).
- [DEFAULT] Email verification required before posting/commenting. Verification and password-reset tokens are single-use, hashed at rest, and expiring. Password reset revokes existing sessions.
- [DEFAULT] Mandatory TOTP 2FA for admin and moderator accounts.
- [DEFAULT] Users can view and revoke their active sessions.
- Username is the public identity: profile URL `vabobd.top/@username` [DEFAULT]. Username unique, lowercase, with a change cooldown [DEFAULT].

### 5.1 Google login [DEFAULT rules]

- Scopes only `openid`, `email`, `profile`. Authorization code flow + PKCE; verify `state` and `nonce`.
- Only a verified Google email may create or link an account.
- Auto-link to an existing password account only if that account's email is already verified. If unverified, require password login first and link from inside the account (prevents takeover).
- First Google login goes through username selection.
- Google-only users may later set a password. Google unlink only if a password is set.
- Redirect URI: `https://api.vabobd.top/auth/google/callback` [DEFAULT].

---

## 6. Content and editor

### 6.1 Categories [DEFAULT list, admin-adjustable]

Content is open to all topics [DECISION]. Starting categories:

AI ও প্রযুক্তি · মোবাইল ও অ্যাপ · ইন্টারনেট ও সোশ্যাল মিডিয়া · টাকা ও মোবাইল ব্যাংকিং · সরকারি সেবা · শিক্ষা · চাকরি ও ক্যারিয়ার · টিপস ও ট্রিকস · বিনোদন · খেলাধুলা · গল্প ও ভাবনা · অন্যান্য

[DEFAULT] One primary category per post; additional topics via tags. Categories can be split/merged from the admin panel based on real post volume.

### 6.2 Editor [DECISION]

Custom animated block editor built on **Tiptap**:

- WordPress/Gutenberg-like blocks. While writing, **no plain text and no raw code is visible**.
- **Live preview exactly as the published post will look**, animations running inside the editor. Editor rendering and published rendering use the same components from `packages/blocks`.
- TrickBD-style animated posts through preset animated blocks; animation, colour, gradient, radius, and shadow are chosen with pickers/sliders, never code.
- [DEFAULT] Block library: paragraph, heading, image, gallery, quote, code, table, button/download button, callout, warning box, timeline/steps, accordion, tabs, spoiler.
- [DEFAULT] Animation presets: fade-in, slide-up, zoom, typewriter heading, gradient shine, bounce, scroll reveal. Scroll animations run once; respect `prefers-reduced-motion`.
- Blocks can be reordered (drag + touch); `+` opens the block list. Mobile/touch support required. Autosave drafts.
- Images inserted in the editor use the same backend image pipeline (§8).
- Storage format: structured block JSON + extracted plain text (search/SEO) + cached rendered HTML (speed). Text must remain real DOM text for Google/SEO.
- MCP/AI submits the same block format, so AI posts are equally animated/designed.

### 6.3 Raw code policy [DECISION]

- All users: prebuilt animated blocks and presets only.
- Trainer/trusted users: advanced blocks and more theme/animation options [DEFAULT].
- Admin/official AI only: custom HTML/CSS block, sanitized, scoped to the post, **no JavaScript**.
- Rationale: unrestricted raw code enables XSS, fake login boxes/phishing, layout destruction, SEO spam, and AdSense risk.

### 6.4 Engagement [DEFAULT]

Comments (one reply level; visible/hidden/deleted), post likes, bookmarks, follows, notifications, reports. Public view count uses lighter rules than earning views (§9.3).

---

## 7. Database schema

Supabase PostgreSQL. Migrations in `supabase/migrations/`, applied through the Supabase GitHub integration [DEFAULT, following the owner's portfolio pattern]. Wallet/earning tables are included from the first schema [DECISION].

[DEFAULT] Technical rules: UUID primary keys; case-insensitive unique email/username; soft deletes where history matters; search indexes on title/plain text; RLS enabled deny-all (only the Go backend connects, via `DATABASE_URL` pooler connection).

### 7.1 Tables [DEFAULT structure]

**User/auth:** `users` (email, Argon2id hash, email verified, role, status), `profiles` (username, display name, avatar, bio, trainer badge, trust level, verified badge + granted-by/at, approved post count), `sessions` (hashed token, device info, expiry, revoke state), `oauth_accounts`, `auth_tokens` (hashed single-use verification/reset), `trainer_applications`.

**Content:** `posts` (author, title, slug, category, status, block JSON, cached HTML, plain text, excerpt, featured image, view count, hot score, featured flag, published time), `post_revisions`, `categories` (name, slug, description, order; no image/icon), `tags`, `post_tags`.

**Media:** `media` (uploader, post usage, provider `r2`/`b2`, storage key, thumbnail key, size, dimensions, file hash, alt text). This table drives orphan cleanup.

**Engagement:** `comments`, `post_likes`, `bookmarks`, `follows`, `post_views_daily` (daily aggregates for hot ranking; never write to `posts` on every view).

**Moderation/system:** `reports`, `moderation_actions` (audit trail with reason), `notifications`, `settings` (admin-configurable thresholds/limits/rates), `audit_log`.

**Wallet:** see §9.2.

### 7.2 API [DEFAULT]

- REST under `/api/v1` on `api.vabobd.top`. Internal MCP endpoints under a separate internal prefix, authenticated separately, never exposed to browsers.
- Shared request/response types live in `packages/api-client`.
- Every state-changing endpoint: auth check, authorization check, input validation, rate limit where abusable, audit log where sensitive.
- Health endpoint returning service + database status; used by Docker healthcheck, deploy script, and external monitoring.

---

## 8. Media and storage

### 8.1 Providers [DECISION]

- **Cloudflare R2 primary** for public images. **Backblaze B2** for backup/archive and possible overflow.
- [DEFAULT] One S3-compatible storage abstraction in Go; each media record stores provider + key so providers can change by configuration, not rewrite.
- Note: the R2 free tier (10 GB) is account-wide and shared across the owner's projects. Optimized images are therefore mandatory, not optional.

### 8.2 Image policy [DECISION]

- **No original images stored in R2.**
- Every upload (user and AI/MCP) goes through the Go backend; no bypass.
- Server-side compression to WebP and metadata (EXIF) stripping before storage.
- **Featured image and OG image are the same file.**
- Maximum upload size **10 MB per image**.
- Orphan cleanup required (media not referenced by any post/profile is deleted on a schedule).
- Serve through CDN cache on a custom domain.

[DEFAULT] Implementation: libvips for resize/WebP/strip; long edge ≤ ~1600px; featured/OG 1200×630; generated thumbnail; per-user daily upload quota; hash-based duplicate detection; alt-text field; storage usage alerts at 70% and 90%; backup lifecycle rules delete old backups.

---

## 9. Wallet, Vabna, and earning

### 9.1 Currency [DECISION]

- Earning accumulates in **Vabna (ভাবনা)**, VaboBD's internal currency — not directly in taka.
- The BDT conversion rate is controlled from the admin panel.
- Starting package (conservative) [DECISION]:
  - **50 Vabna per 1,000 valid views**
  - Starting rate **100 Vabna = ৳10** (1 Vabna = ৳0.10; 1,000 valid views = ৳5 at start)
  - **30-day hold** before earnings become withdrawable
  - Minimum payout **5,000 Vabna** (bKash/Nagad/Rocket), **10,000 Vabna** (bank)
  - All numbers admin-configurable.
- [DEFAULT] Rate changes apply only going forward, with full audited rate history; the rate locks at payout-request time; advance notice before rate cuts; wallet shows Vabna balance plus approximate BDT value at the current rate.
- [DEFAULT] No user-to-user Vabna transfer in v1.

### 9.2 Wallet tables and money rules [DEFAULT structure; DECISION: tables in v1]

- `wallets` (balance, pending/held, lifetime earned, lifetime withdrawn)
- `wallet_ledger` — append-only; entries are never edited or deleted; corrections are reversing entries; unique idempotency key per entry
- `earning_daily` (daily valid views per post, rate applied, amount, pending/approved/reversed)
- `payout_methods` (encrypted bKash/Nagad/Rocket/bank details; admin sees masked values only)
- `payout_requests` (Vabna amount, locked rate, final BDT amount, method, pending/approved/paid/rejected, approver, transaction ID)
- `exchange_rates` (rate, effective time, who changed it, reason)

Money rules: integer smallest-unit accounting only, never floats; earning only from Trainers' published posts; hold period with reversal for removed/copied/fraudulent posts; concurrent payout requests must never double-pay (database transaction + idempotency, covered by integration tests).

### 9.3 Valid view [DECISION: 30 seconds]

- **Earning valid view requires at least 30 seconds on the post** — active visible time plus scroll; background-tab time does not count. Threshold admin-configurable.
- Public view count is separate and uses lighter rules.
- [DEFAULT] One earning view per reader per post per day. Reader identity from account, or anonymous ID plus hashed device/IP signals. Raw IP is not stored long-term, only a hash.
- [DEFAULT] Excluded: author views, admin/moderator preview/review views, bots/crawlers/link-preview services. Datacenter/VPN/headless suspicious traffic is excluded or held; suspicious patterns are held for admin review.
- Bangladesh mobile-operator shared IP/NAT must not be the sole blocking signal — many real users share IPs.
- Note the trade-off: short posts that answer in under 30 seconds may earn nothing; the rule intentionally rewards retaining content.

---

## 10. Search [DECISION]

- PostgreSQL full-text + trigram search initially. No separate search service in v1.
- Search title, tags, category, author, and post plain text. Title matches rank highest.
- **Bangla and Banglish both work**: “বিকাশ” and “bkash” find the same relevant posts. Common Banglish/Bangla synonym mapping, admin-extendable.
- Typo tolerance via trigram/fuzzy matching. Suggestions while typing.
- Ranking combines relevance, popularity, and recency.
- Zero-result searches are visible in the admin panel for content planning.
- Meilisearch/Typesense may be added later if volume/latency requires it; the schema must not need to change for that.

## 11. Email [DECISION]

- **Brevo, transactional only** in v1. No marketing/newsletter.
- Email types: verification, password reset, post approved/rejected, Trainer badge granted, payout completed, security alerts (new-device login, password change).
- [DEFAULT] Send from `no-reply@vabobd.top`; SPF, DKIM, and DMARC configured before launch.
- [DEFAULT] Backend email outbox/queue with retries — provider downtime must not lose mail.
- All links are built from one configured base URL and verified at deploy time. (Lesson from a previous project: verification links pointing at `localhost` silently broke signup.)
- Use a **new** Brevo API key for VaboBD; do not reuse old keys.

## 12. MCP server and AI publishing

- **[DECISION]** `apps/mcp`, TypeScript, deployed on Manufact at `mcp.vabobd.top`. TypeScript is chosen so MCP shares `packages/blocks` and `packages/api-client` schemas directly with the web apps.
- **[DECISION]** MCP calls the backend internal API only. No database access, no database credential on Manufact.
- **[DECISION] AI/MCP posts publish directly** from the official account — no draft approval, no normal review queue. Posts carry a small AI label (§4.1).
- [DEFAULT] OAuth-protected with separate `mcp:read` and `mcp:write` permissions; tool titles and truthful read-only/destructive hints on every tool (Manufact publishing checks require this).
- AI may [DEFAULT]: search/read/list posts (duplicate avoidance), create posts in the animated block format, upload images through the same pipeline, view categories/tags, view post statistics, read Skills over MCP describing posting/writing rules.
- MCP must **never** access: wallet, payouts, Vabna rate changes, user bans, deleting other users' posts.
- [DEFAULT] Safeguards despite direct publishing: pre-publish validation (duplicate title, featured image present, valid category), admin-configurable daily AI post limit, one-click hide of any AI post, emergency switch to disable MCP publishing entirely, audit log entry for every AI post.

## 13. Admin panel

`apps/admin`, Vercel, `officia.vabobd.top`. Separate app so public users never download admin code.

**Stack [DECISION]:** `apps/admin` is a React + Vite + TypeScript client-side SPA (owner decision, 2026-12-23). The admin panel needs no SSR/SEO. It is built to static files (`dist/`), served from Vercel with SPA fallback rewrites (every route serves `index.html`), and marked `noindex`. It uses the shared session cookie on `.vabobd.top`; API calls are sent with credentials plus the same CSRF Origin checks as the rest of the app, and authorization stays enforced in Go. Shared `packages/ui`, `packages/blocks`, and `packages/api-client` apply to admin as well. No database or storage secrets in the admin environment.

[DEFAULT] Sections: dashboard (today's posts/users/views, pending review, payout requests, storage usage); moderation (approve/reject with reason, reports, comment hide, featured selection); users (trust level, Trainer applications, suspend/ban, verified badge grant/revoke — the one user mutation moderators may also perform [DECISION, owner 2026-12-24]); Vabna/payout (rate changes with history, payout approval + transaction ID, ledger inspection); settings (trust thresholds, daily limits, earning rate, hold, minimum payout, valid-view seconds, AI daily limit, MCP emergency switch); search insight (zero-result searches); system (backend health, backup status, email queue, audit log).

[DEFAULT] Security: mandatory 2FA for admin/moderator; moderators cannot touch money/rates; every important action audit-logged.

## 14. URLs, SEO, and legal pages

### 14.1 URLs [DECISION]

- Post: `vabobd.top/post/<slug>` with English-transliteration slug.
- [DEFAULT] Category `vabobd.top/category/<slug>`, tag `vabobd.top/tag/<slug>`, profile `vabobd.top/@username`, search `vabobd.top/search?q=...`.
- [DEFAULT] Slug auto-generated from title, editable before publishing; slug change after publishing creates a redirect from the old URL. `www` redirects to the apex domain; one canonical URL per page.

### 14.2 SEO [DEFAULT]

Per-post title/description/OG image (the featured image), author and dates, Article structured data; auto-generated sitemap with new-post notification; robots excludes admin/api/search; RSS feed; server-rendered pages; CDN-served responsive images. Google Search Console and lightweight analytics at launch; never slow the page for tracking.

### 14.3 Legal pages [DEFAULT set; owner approval required before going live]

Terms of Service, Privacy Policy (including valid-view hashed signals and cookies), Content Policy (copy posts, false claims, fraud, others' images, moderation and appeal path), Vabna Earning Policy (rate may change, hold, minimums, invalid-view reversal, **strictly no encouraging ad clicks**), Copyright complaint path, Contact page. Drafts are prepared for the owner; nothing in the owner's name goes live without the owner's approval.

---

## 15. Deployment and operations

### 15.1 Backend on the home server [DECISION: home server; DEFAULT: mechanics]

- Docker Compose with two containers: `backend` (internal port 8080, not directly reachable from outside) and `cloudflared` (Cloudflare Tunnel to `api.vabobd.top`; no router ports opened, home IP hidden).
- `restart: unless-stopped` on both; backend healthcheck; a hung backend is restarted by Docker. Power/internet returning must bring the API back with no manual step.
- Secrets only in a server-side `.env`, never in Git. This repo is public — treat every committed file as world-readable.
- CPU/RAM limits on containers so blog traffic cannot starve the owner's other home services (portfolio backend, Pi-hole).
- When the API is down, the Vercel frontend serves cached pages gracefully; login/posting degrade with a clear message, never a broken page.
- External health monitoring with an alert to the owner when the API goes down.

### 15.2 Deploy script [DECISION: both paths in one script]

`infra/deploy.sh` supports both deployment paths:

```bash
./infra/deploy.sh pull            # pull latest GHCR image and deploy
./infra/deploy.sh pull <version>  # deploy a specific version (commit tag)
./infra/deploy.sh build           # build locally on the home server and deploy
./infra/deploy.sh rollback        # return to the previous version
./infra/deploy.sh status          # running version + health
./infra/deploy.sh logs            # backend logs
```

[DEFAULT] Script requirements: validate `.env` before deploying (fail before touching the running container); after starting the new container, require the health check to pass or automatically roll back to the previous version; record which version deployed when; lock against concurrent deploys; never print secrets. CI publishes the backend image to GHCR tagged by commit. Normal path is `pull`; `build` is the fallback when GHCR/GitHub is unavailable or an emergency fix is needed.

### 15.3 Backups and staging [DEFAULT]

- Daily database backup to Backblaze B2; old backups expire by lifecycle rule.
- Monthly restore test: a backup that has never been restored is not a backup.
- Staging environment separate from production (Vercel previews for frontends; separate backend/database configuration for testing). Never test against production data.
- Account data export and account deletion for users; earning consequences of post/account deletion defined in the Earning Policy.

### 15.4 Environment variables [DEFAULT names]

Backend (home server `.env` only): `DATABASE_URL`, `PORT`, `BASE_URL`, `COOKIE_DOMAIN`, `GOOGLE_CLIENT_ID`, `GOOGLE_CLIENT_SECRET`, `TURNSTILE_SECRET_KEY`, `BREVO_API_KEY`, `EMAIL_FROM`, `R2_ACCOUNT_ID`, `R2_ACCESS_KEY_ID`, `R2_SECRET_ACCESS_KEY`, `R2_BUCKET`, `R2_PUBLIC_BASE_URL`, `B2_KEY_ID`, `B2_APPLICATION_KEY`, `B2_BUCKET`, `PAYOUT_ENCRYPTION_KEY`, `INTERNAL_API_TOKEN` (MCP → backend), `MCP_OAUTH_*` as needed.

Main web (Vercel, Next.js): `NEXT_PUBLIC_API_BASE_URL`, `NEXT_PUBLIC_TURNSTILE_SITE_KEY`, `NEXT_PUBLIC_ANALYTICS_ID`. **No database or storage secrets.**
Admin (Vercel, React + Vite SPA): `VITE_API_BASE_URL`, `VITE_TURNSTILE_SITE_KEY`, `VITE_ANALYTICS_ID`. **No database or storage secrets.**

MCP (Manufact): `BACKEND_INTERNAL_API_URL`, `INTERNAL_API_TOKEN`, OAuth configuration. **No database credential.**

Exact names may be adjusted in the first implementation PR; the separation rules above may not.

---

## 16. CI and testing [DECISION: plan approved]

### 16.1 CI on every PR

- Frontend (`main-web`, `admin`, `mcp`, packages): lint, typecheck, unit tests, build.
- Backend (Go): `go vet`, lint, unit tests with race detector.
- Migrations: apply all migrations in order to an empty database.
- Integration tests against real PostgreSQL: signup, login, session revocation, post lifecycle, wallet accounting, concurrent payout requests.
- Playwright E2E for core journeys: register → verify → login → write → publish → comment; admin approve/reject.
- Security: gitleaks secret scan, dependency review, CodeQL, Docker image scan.
- Docker image build (and GHCR publish on merge to `main`).

### 16.2 Scheduled / pre-launch

- Weekly: full test suite, dependency audit, backup-restore test.
- Before launch: visual comparison against the Figma design, accessibility checks (keyboard, contrast), load test of the home server under realistic reader traffic.
- Fast checks run on every PR; heavy checks (full E2E, visual, load) run before merge to `main` and weekly, so CI stays fast enough that nobody bypasses it.
- Strict coverage gate on auth and wallet code: insufficient tests block merge.

### 16.3 Test layers

Unit (earning math, valid view, slug, block validation — the bulk), integration (database-backed behaviour), E2E (real user journeys), visual (design fidelity), accessibility, load. Money and auth behaviour must be proven by tests, not asserted.

---

## 17. Launch plan

- **[DECISION]** Launch with **both** AI seed content **and** Founding Trainer recruitment.
- [DEFAULT] 30–50 quality seed posts across categories, AI-generated via MCP and reviewed by the owner before launch; then a steady daily AI posting cadence within the admin-set limit.
- [DEFAULT] Founding Trainer badge for the first 50 approved Trainers (§4.3); earning terms published before recruitment.
- [DEFAULT] No ads at launch. Ad slots are reserved in the layout so nothing shifts later; AdSense is applied for after readers and quality exist. Trainers must never be encouraged to click ads (Earning Policy, §14.3).
- [DEFAULT] Search Console + lightweight analytics from day one.

### 17.1 Owner setup checklist (during implementation)

Supabase project (Singapore region); Vercel projects for `main-web` and `admin` (admin deployed as a static Vite build with SPA fallback rewrites); Manufact project for `mcp`; DNS for `vabobd.top`, `api`, `officia`, `mcp`, and the image subdomain; Google OAuth credentials; new Brevo API key + domain verification (SPF/DKIM/DMARC); R2 bucket + CDN domain; B2 bucket; GitHub branch protection on `main`; home-server `.env` and Cloudflare Tunnel.

---

## 18. Roadmap (each item = one branch + one PR)

Order may be adjusted by the owner; the branch/PR/human-review rule (§3) applies to every item.

1. Repo foundation: root files (AGENTS/CLAUDE/README/LICENSE/SECURITY/CONTRIBUTING/.env.example), pnpm workspace, packages skeleton, CI skeleton.
2. Database schema + migrations + seed categories.
3. Backend foundation: Fiber app, config, health, logging, sqlc, Docker, deploy script.
4. Auth: email/password, verification, sessions, Google login, 2FA for admin/moderator.
5. Posts API: CRUD, states, categories/tags, revisions, slug + redirects.
6. Media pipeline: upload, libvips WebP/strip, R2/B2 abstraction, orphan cleanup.
7. Main web: design system from Figma, home (Featured/Hot/Recent/Categories), post page, category/tag/profile/search pages, SEO/sitemap/RSS.
8. Editor: Tiptap animated block editor on `packages/blocks`, autosave, live preview.
9. Engagement: comments, likes, bookmarks, follows, notifications, reports.
10. Moderation + admin panel: review queue, users, Trainer applications, settings, audit log.
11. Search: PostgreSQL FTS/trigram, Bangla+Banglish synonyms, suggestions, zero-result insight.
12. Email: Brevo outbox + all transactional templates.
13. Wallet: Vabna ledger, valid-view tracking, earning_daily, hold/reversal, exchange rates.
14. Payouts: payout methods (encrypted), requests, admin approval, transaction records.
15. MCP server: TypeScript on Manufact, OAuth scopes, tools, Skills, internal API integration, safeguards.
16. Legal pages + contact (owner-approved text).
17. Hardening: E2E/visual/accessibility/load tests, backup + restore test, monitoring/alerts, staging.
18. Launch: seed content, Founding Trainer recruitment, Search Console/analytics, go-live checklist.

---

## 19. Licence and ownership [DECISION]

- Code is open source under **AGPL-3.0** (`LICENSE` at repo root). Anyone running a modified version as a network service must offer its source to its users.
- The **VaboBD name, logo, and design identity are not covered by the code licence**; clones must use a different name/brand.
- **Site content belongs to its authors; user data is not licensed to anyone.** The licence covers code only.
- Contributions: keep a simple contribution rule from day one (stated in `CONTRIBUTING.md`) so future licence decisions do not require hunting down every contributor.

## 20. Open questions [OPEN]

Resolve with the owner when reached; do not silently decide:

- Exact AI label wording; exact category list; trusted/Trainer thresholds; AI daily post limit; seed post count/topics; Founding Trainer count.
- Hot-post ranking formula details; notification channels beyond in-site/email.
- Analytics tool choice; staging domain names; backup retention period.
- Dark mode, RSS details, post scheduling, series/collections — post-v1 candidates.

---

*End of PRD. Implementation starts from §18 item 1, on its own branch, ending in a PR for human review.*
