# Database schema

VaboBD uses Supabase PostgreSQL as a plain database. Supabase Auth is **not** used; only the Go
backend connects, via `DATABASE_URL`. Source of truth: `REQUIREMENT.md` §4–§14.

Migrations live in `supabase/migrations/` and are applied in filename order:

| File | Contents |
|---|---|
| `20261223000001_core_identity.sql` | extensions, shared trigger functions, users and auth |
| `20261223000002_content_engagement.sql` | categories, tags, posts, media, comments, engagement, moderation, view tracking |
| `20261223000003_wallet_system.sql` | wallet/earning, payouts, exchange rates, settings, audit, email, jobs, search support, RLS/privileges |
| `20261223000004_seed_reference_data.sql` | idempotent production reference data (categories, settings, initial exchange rate) |
| `20261223000005_media_settings.sql` | media daily upload limit setting |
| `20261224000006_search_synonyms_seed.sql` | Bangla/Banglish search synonyms |
| `20261224000007_payouts_cancelled.sql` | payout `cancelled` status + one-open-request index |
| `20261224000008_mcp_oauth.sql` | MCP OAuth 2.1 authorization server tables |
| `20261224000009_trainer_application_sample_post.sql` | optional `trainer_applications.sample_post_id` |
| `20261224000010_totp_replay_protection.sql` | `users.totp_last_used_step` for TOTP replay protection |

All migrations are additive (no destructive statements against existing data).

**Reference data on production:** Supabase's GitHub integration applies only
`supabase/migrations/` on production deploy and ignores `supabase/seed.sql`. The required starter
rows (categories, settings, initial exchange rate) are therefore inserted idempotently by
migration `20261223000004_seed_reference_data.sql`. `supabase/seed.sql` carries the same
idempotent inserts for local development and preview branches.

## Conventions

- **Primary keys**: `uuid` with `gen_random_uuid()`.
- **Timestamps**: `timestamptz` (daily buckets use `date`). Mutable tables carry
  `created_at` / `updated_at`; `updated_at` is maintained by the `set_updated_at()` trigger.
- **Soft deletes**: `users.deleted_at`, `posts.deleted_at`, `comments.deleted_at` (with
  `status = 'deleted'`, enforced by a check), `payout_methods.deleted_at`, and
  `categories.is_active`. `payout_methods` is soft-deleted so payout history stays linked.
- **Case-insensitive uniqueness**: `users` has a unique index on `lower(email)`; `profiles`
  has a unique index on `lower(username)` and a check `username ~ '^[a-z][a-z0-9_]{2,31}$'`
  (lowercase, URL-safe for `/@username`, 3–32 chars). Slugs are stored lowercase (regex check)
  and have plain `unique` constraints, which makes them case-insensitively unique.
  `categories`, `tags`, `posts.slug`, `post_slug_redirects.old_slug`, and `search_synonyms.term`
  follow this pattern.
- **Three independent user axes**: `users.role` (`user | moderator | admin`),
  `profiles.trust_level` (`new | trusted`), `profiles.trainer_status`
  (`none | pending | approved | revoked`). They are never collapsed into one enum.
  `profiles.is_founding_trainer` is the permanent Founding Trainer badge.
- **Secrets**: `users.password_hash` holds only the Argon2id hash; `sessions.token_hash` and
  `auth_tokens.token_hash` hold only hashes; `sessions.ip_hash`, `audit_log.ip_hash`, and
  `post_earning_views.reader_hash` hold hashes only. Raw tokens and raw IPs are never stored.
  `users.totp_secret_encrypted` and `payout_methods.encrypted_payload` are encrypted at the
  application layer (`PAYOUT_ENCRYPTION_KEY`). `payout_methods.masked_value` is the only
  plaintext display value.

## Money and rounding

All money is integer-only — no `float`, `double precision`, or `numeric` money columns.

- **Vabna** amounts: `bigint` integer units.
- **BDT** amounts: `bigint` integer poisha (1 BDT = 100 poisha).
- **Exchange rate**: `exchange_rates.bdt_poisha_per_100_vabna bigint` — poisha per 100 Vabna.
  The starting rate `100 Vabna = 10 BDT` is stored as `1000`. An integer rate was chosen instead
  of `numeric` so every money value in the database is integer-only; no floating-point or
  decimal arithmetic is needed anywhere.
- **Payout conversion**: `bdt_amount_poisha = floor(vabna_amount * locked_rate / 100)`
  (PostgreSQL integer division truncates toward zero for positive values). This is enforced by a
  check constraint on `payout_requests`, so a payout row cannot disagree with its locked rate.
- **Earning conversion with remainder carry**: `earning_daily` stores `remainder_in` and
  `remainder_out` (both integers 0–999) so sub-1-Vabna fractions are not lost:
  `amount_vabna = floor((valid_views * rate_vabna_per_1000_views + remainder_in) / 1000)` and
  `remainder_out = (valid_views * rate_vabna_per_1000_views + remainder_in) % 1000`, both
  enforced by check constraints. The backend reads the previous day's `remainder_out` for the
  same post as today's `remainder_in` (starting at 0). Example at 50 Vabna/1000 views:
  day 1 with 19 views earns 0 Vabna, `remainder_out = 950`; day 2 with 1 more view earns 1 Vabna
  (`(50 + 950) / 1000`), `remainder_out = 0`.
- **Ledger sign + buckets**: `wallet_ledger.amount_vabna` is signed (positive credit, negative
  debit) and must be non-zero. `bucket` says which wallet balance the entry moves
  (`pending` or `balance`), so each wallet balance reconciles as the sum of its bucket entries:

  | `entry_type` | `bucket` | Sign | Source |
  |---|---|---|---|
  | `earning` | `pending` | + | `earning_daily_id` required |
  | `earning_reversal` | `pending` | − | `earning_daily_id` + `reverses_entry_id` required |
  | `hold_release` | `pending` / `balance` | − / + | two legs per release (pending −X, balance +X); no source row |
  | `payout_debit` | `balance` | − | `payout_request_id` required |
  | `payout_refund` | `balance` | + | `payout_request_id` required |
  | `adjustment` | either | ± | no source row (admin correction) |
  | `adjustment_reversal` | same as original | ∓ | `reverses_entry_id` required |

  A check constraint enforces this mapping. Sources are nullable FKs
  (`earning_daily_id → earning_daily`, `payout_request_id → payout_requests`, both `RESTRICT`)
  so the ledger cannot lose its source row.

## Tables

### Identity and auth

| Table | Purpose | Key constraints and indexes |
|---|---|---|
| `users` | Accounts: email, Argon2id hash, verification, role, status, 2FA secret | `role ∈ {user,moderator,admin}`, `status ∈ {active,suspended,banned,deleted}`; unique `lower(email)`; index on `status`; `deleted_at` soft delete |
| `profiles` | Public identity: username, display name, avatar, bio, Trainer/trust axes | PK = `user_id`; unique `lower(username)`; username regex `^[a-z][a-z0-9_]{2,31}$`; `trainer_status`, `trust_level` checks; `approved_post_count ≥ 0`; unique username index; avatar index |
| `sessions` | Opaque session cookies | unique `token_hash`; `expires_at`, `revoked_at`; index on `user_id` |
| `oauth_accounts` | Google identity links (no provider tokens stored) | `provider ∈ {google}`; unique `(provider, provider_account_id)`; index on `user_id` |
| `auth_tokens` | Single-use verification / password-reset tokens | `token_type ∈ {email_verification,password_reset}`; unique `token_hash`; index `(user_id, token_type)` |
| `trainer_applications` | Trainer application queue and history | `status ∈ {pending,approved,rejected}`; unique partial index: one pending application per user; queue index `(status, created_at)` |

### Content and media

| Table | Purpose | Key constraints and indexes |
|---|---|---|
| `categories` | Primary post categories (no image or icon columns) | unique lowercase `slug`; index `(is_active, display_order)` |
| `tags` | Secondary topics | unique lowercase `slug` |
| `posts` | Posts: blocks JSON, plain text, cached HTML, excerpt, featured media, views, hot score, featured/AI flags | `status ∈ {draft,pending,published,rejected,hidden}`; unique lowercase `slug`; published requires `published_at`; `unique (id, author_id)` as composite FK target; generated `search_vector` (title weight A, plain_text weight B); partial indexes for published by date/category/author, hot ranking, featured, and pending moderation queue; GIN FTS + trigram indexes |
| `post_tags` | Post ↔ tag join | PK `(post_id, tag_id)`; index on `tag_id` |
| `post_revisions` | Immutable edit history snapshots | index `(post_id, created_at desc)` |
| `post_slug_redirects` | Old published slugs → post | unique lowercase `old_slug`; index on `post_id` |
| `media` | Uploaded WebP images: provider, keys, dimensions, size, hash, alt text, uploader, `post_id` usage | `provider ∈ {r2,b2}`; `width,height > 0`; `byte_size` 1 B–10 MB; unique `storage_key`; indexes on `content_hash`, `post_id`, `uploader_id`, partial orphan sweep index `(created_at) where post_id is null` |

`media` references are tracked by `media.post_id`, `posts.featured_media_id`, and
`profiles.avatar_media_id`; orphan cleanup removes `media` rows with no reference from either
side (`post_id is null` and no featured/avatar reference) and an old enough `created_at`.

### Engagement and moderation

| Table | Purpose | Key constraints and indexes |
|---|---|---|
| `comments` | One reply level; `visible/hidden/deleted`; soft delete | `status ∈ {visible,hidden,deleted}`; check `(status = 'deleted') = (deleted_at is not null)`; trigger enforces parent on same post, no self-reply, and max one reply level; indexes `(post_id, created_at)`, `parent_id`, `(author_id, created_at desc)` |
| `post_likes` | One like per user per post | PK `(post_id, user_id)`; index on `user_id` |
| `bookmarks` | One bookmark per user per post | PK `(post_id, user_id)`; index `(user_id, created_at desc)` |
| `follows` | Follow graph | PK `(follower_id, followee_id)`; `follower_id <> followee_id`; index on `followee_id` |
| `notifications` | In-site notifications | partial unread index `(user_id, created_at desc) where read_at is null`; full listing index; payload JSON |
| `reports` | User reports on posts/comments/users | `target_type ∈ {post,comment,user}` with exactly one matching target FK; `reason` and `status` checks; queue index `(status, created_at)`; target/reporter indexes |
| `moderation_actions` | Append-only moderation audit trail | `action` check list; at least one target set; append-only trigger; indexes by post, target user, moderator, and time |

### Views and earning signals

| Table | Purpose | Key constraints and indexes |
|---|---|---|
| `post_views_daily` | Daily public view aggregates for hot ranking | PK `(post_id, view_date)`; `views ≥ 0`; index on `view_date`; keeps `posts.view_count` off the per-view write path |
| `post_earning_views` | Earning-view deduplication: hashed reader identity, active seconds, valid flag | unique `(post_id, reader_hash, view_date)` = one earning view per reader per post per day; partial valid index `(post_id, view_date) where is_valid` |

### Wallet, earning, and payouts

| Table | Purpose | Key constraints and indexes |
|---|---|---|
| `wallets` | Vabna balance, pending/held, lifetime earned/withdrawn | PK = `user_id`; all amounts `bigint` and `≥ 0` |
| `wallet_ledger` | Append-only signed ledger with bucket and source references; corrections via reversing entries | `bucket ∈ {pending,balance}`; `entry_type` + bucket/source/sign mapping check; `amount_vabna <> 0`; unique `idempotency_key`; reversal entries must set `reverses_entry_id` and vice versa; `earning_daily_id`/`payout_request_id` FKs; append-only trigger; index `(wallet_user_id, created_at desc)` plus source indexes |
| `earning_daily` | Daily valid views × rate = Vabna per post, with carry-forward remainder | unique `(post_id, day)`; `remainder_in`/`remainder_out` 0–999 with amount/remainder check constraints; composite FK `(post_id, author_id) → posts(id, author_id)`; `status ∈ {pending,approved,reversed}`; index `(author_id, day)` and pending queue index |
| `payout_methods` | Encrypted bKash/Nagad/Rocket/bank details + masked display | `method_type ∈ {bkash,nagad,rocket,bank}`; non-empty ciphertext; `unique (id, user_id)` as composite FK target; active index `(user_id) where deleted_at is null` |
| `payout_requests` | Payout with Vabna amount, locked rate, BDT poisha, status, approver, transaction ID | `status ∈ {pending,approved,paid,rejected}`; unique `idempotency_key`; BDT amount rounding check; composite FK `(payout_method_id, user_id) → payout_methods(id, user_id)`; `paid` requires `transaction_id`; index `(status, created_at)` and `(user_id, created_at desc)` |
| `exchange_rates` | Append-only rate history with actor and reason | rate `> 0`; append-only trigger; index `(effective_at desc)` |

### System and search support

| Table | Purpose | Key constraints and indexes |
|---|---|---|
| `settings` | Admin-configurable thresholds, limits, rates (JSON values; numbers stored as JSON numbers, flags as JSON booleans) | key format check; PK `key`; `updated_by` actor |
| `audit_log` | Append-only audit trail for sensitive actions | append-only trigger; indexes by actor, entity, and time; hashed IP only |
| `email_outbox` | Queued transactional email with retry state | `status ∈ {queued,sending,sent,failed}`; worker index `(next_attempt_at) where status = 'queued'` |
| `background_jobs` | Per-job state/checkpoint for scheduled backend work | PK `name`; `last_status ∈ {running,succeeded,failed}`; JSON `state` |
| `search_synonyms` | Bangla/Banglish synonym mapping, admin-extendable | unique `lower(term)`; non-empty `synonyms` array |
| `search_zero_results` | Zero-result search log for admin insight | indexes on `lower(query)` and `created_at desc` |

## Foreign-key `ON DELETE` choices

| Relationship | Behaviour | Why |
|---|---|---|
| `profiles`, `sessions`, `oauth_accounts`, `auth_tokens`, `trainer_applications` → `users` | `CASCADE` | Pure account data follows a hard user delete; normal deletion is a soft delete via `users.deleted_at` |
| `posts.author_id → users`, `comments.author_id → users`, `wallets.user_id → users`, `wallet_ledger.wallet_user_id → wallets`, `earning_daily.author_id → users`, `payout_requests.user_id → users` | `RESTRICT` | Content and money history must survive; users are soft-deleted, hard delete requires explicit resolution |
| `posts.category_id → categories` | `RESTRICT` | Never orphan posts; admin hides a category or merges/reassigns before deletion |
| `posts.featured_media_id → media`, `media.post_id → posts`, `profiles.avatar_media_id → media`, `media.uploader_id → users` | `SET NULL` | Deleting media/posts/users clears references without losing the dependent row; media becomes eligible for orphan cleanup |
| `post_tags`, `post_tags.tag_id`, `post_revisions`, `post_slug_redirects`, `comments.post_id`, `post_likes`, `bookmarks`, `post_views_daily`, `post_earning_views` → `posts`/`tags` | `CASCADE` | Child rows belong to the post/tag; posts are soft-deleted, so this only runs on a hard purge |
| `comments.parent_id → comments` | `CASCADE` | Deleting a comment removes its replies (replies are one level deep) |
| `post_likes.user_id`, `bookmarks.user_id`, `follows.follower_id/followee_id`, `notifications.user_id`, `reports.target_user_id`, `payout_methods.user_id` | `CASCADE` | User-owned engagement rows follow a hard user delete |
| `moderation_actions.moderator_id`, `audit_log.actor_id`, `exchange_rates.created_by`, `settings.updated_by`, `payout_requests.approved_by`, `wallet_ledger.created_by`, `trainer_applications.reviewed_by`, `reports.resolved_by`, `notifications.actor_id`, `post_revisions.editor_id` | `SET NULL` | Audit/history rows stay after an actor is hard-deleted |
| `notifications.post_id/comment_id`, `reports.target_*`, `moderation_actions.post_id/comment_id/target_user_id`, `wallet_ledger.reverses_entry_id` | `SET NULL` / `CASCADE` / `RESTRICT` | Reports follow their target (`CASCADE`); audit and notification references are cleared (`SET NULL`); ledger reversal links cannot disappear (`RESTRICT`) |
| `earning_daily.post_id → posts`, `payout_requests.payout_method_id → payout_methods` | `RESTRICT` | Earning/payout history must not lose its source post or method record |
| `earning_daily (post_id, author_id) → posts (id, author_id)` | `RESTRICT` | Composite FK prevents `author_id` from differing from the post's author |
| `payout_requests (payout_method_id, user_id) → payout_methods (id, user_id)` | `RESTRICT` | Composite FK prevents a payout request from using another user's payout method |
| `wallet_ledger.earning_daily_id → earning_daily`, `wallet_ledger.payout_request_id → payout_requests` | `RESTRICT` | Ledger entries must keep their source row for reconciliation |

All foreign-key columns are indexed (directly or as the leading column of a composite/partial
index).

## Row Level Security and privileges

- Every table has `ENABLE ROW LEVEL SECURITY` with **zero policies** — deny-all.
- `FORCE ROW LEVEL SECURITY` is deliberately **not** set. The Go backend connects via
  `DATABASE_URL` as the table owner (Supabase `postgres`), which bypasses RLS; authorization is
  enforced in Go. If a non-owner role were ever used for the backend, deny-all would also block
  the backend — that is intentional and should not be changed without an explicit design change.
- The migrations revoke all table and sequence privileges from `anon` and `authenticated` when
  those Supabase roles exist, and remove their default privileges for future objects in `public`.
  On local PostgreSQL without those roles the revoke block is skipped safely.
- Trigger functions have `EXECUTE` revoked from `PUBLIC`.

## Full-text and typo-tolerant search

- `posts.search_vector` is a stored generated `tsvector` weighting `title` as `A` and
  `plain_text` as `B`, built with the `simple` configuration (lowercases without stemming, which
  works for Bangla tokens and Banglish words).
- GIN index on `search_vector`, plus `pg_trgm` GIN indexes on `lower(title)` and
  `lower(plain_text)` for fuzzy/typo-tolerant matching. All three are partial on published,
  non-deleted posts.
- `search_synonyms` maps Bangla/Banglish terms (`বিকাশ` ↔ `bkash`) and is admin-extendable.
- `search_zero_results` records searches with no hits for admin content planning.
- No separate search service or provider-specific columns; moving to Meilisearch/Typesense later
  requires no schema change here.

## Extensions

- `pgcrypto` (Supabase-provided; `gen_random_uuid()` is also core in PostgreSQL 13+).
- `pg_trgm` (Supabase-provided) for trigram search indexes.

## Seed / reference data (`supabase/seed.sql` and migration 4)

Both `supabase/seed.sql` (local/preview) and
`supabase/migrations/20261223000004_seed_reference_data.sql` (applied on production by the
Supabase GitHub integration) contain the same idempotent inserts
(`ON CONFLICT DO NOTHING` / `WHERE NOT EXISTS`), safe to run twice and safe to run in either
order. They contain **no** users, passwords, or secrets. They seed:

- the 12 starting categories from `REQUIREMENT.md` §6.1 with English slugs and display order 1–12;
- default settings with proper JSON types (`to_jsonb(...)`: numbers are JSON numbers, flags are
  JSON booleans): trusted threshold (5 approved posts, 7-day account), new-user daily post
  limit (2), earning 50 Vabna per 1,000 valid views, 30-day hold, minimum payout 5,000 Vabna
  mobile / 10,000 bank, valid-view seconds 30, AI daily post limit (3 — placeholder pending
  owner decision, `REQUIREMENT.md` §20), MCP publishing enabled (`true`);
- the initial exchange rate: 100 Vabna = 10 BDT (`bdt_poisha_per_100_vabna = 1000`).

## Local verification

```bash
docker run -d --name vabobd-schema-test \
  -e POSTGRES_USER=vabobd -e POSTGRES_PASSWORD=vabobd_test -e POSTGRES_DB=vabobd_test \
  -p 55432:5432 postgres:16-alpine

export PGPASSWORD=vabobd_test
for f in supabase/migrations/*.sql; do
  psql -h localhost -p 55432 -U vabobd -d vabobd_test -v ON_ERROR_STOP=1 -f "$f"
done
psql -h localhost -p 55432 -U vabobd -d vabobd_test -v ON_ERROR_STOP=1 -f supabase/seed.sql
psql -h localhost -p 55432 -U vabobd -d vabobd_test -v ON_ERROR_STOP=1 -f supabase/seed.sql
```

CI applies the same migrations to an empty `postgres:16-alpine` database and runs `seed.sql`
once (`.github/workflows/migration.yml`).
