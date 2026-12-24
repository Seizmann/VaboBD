# Wallet, Vabna, and earning

Roadmap step 13 (REQUIREMENT.md §9). Trainers earn **Vabna (ভাবনা)** from
valid views on their published posts. Payouts (methods, requests,
approval, manual payment) are step 14 — see `docs/payouts.md`.

## Rules (owner decisions, §9.1/§9.3)

| Rule | Value | Setting key |
| --- | --- | --- |
| Earning | 50 Vabna per 1,000 valid views | `earning_vabna_per_1000_valid_views` |
| Starting rate | 100 Vabna = ৳10 (1000 poisha per 100 Vabna) | `exchange_rates` seed |
| Hold | 30 days before withdrawable | `earning_hold_days` |
| Min payout | 5,000 Vabna mobile (bKash/Nagad/Rocket), 10,000 bank | `payout_min_vabna_mobile`, `payout_min_vabna_bank` |
| Valid view | ≥30s active visible time + scroll | `valid_view_seconds` |

Settings and the initial exchange rate are seeded by migration
`20261223000004`; no new migration was needed for this step. All numbers
are admin-configurable (settings page / wallet rate form). Rate changes
insert a new append-only `exchange_rates` row effective immediately —
**forward-only**: past `earning_daily` amounts (in Vabna) and ledger
entries never move; a payout locks the rate at request time (step 14).

## Views

`POST /api/v1/posts/:slug/view` (optional auth)
`{active_seconds, scrolled, anonymous_id?}` → `{counted, valid, view_count}`.

- **Public count** is light: one count per reader per post per
  Asia/Dhaka day (`post_views_daily` + `posts.view_count`, incremented
  only on the first ping that day). Author/staff views count publicly.
- **Earning valid view** additionally requires: ≥ `valid_view_seconds`
  active visible seconds, scroll, post published, author is an approved
  Trainer, reader is not the author, not admin/moderator, not a bot
  (UA list incl. crawlers, link previews, headless, empty UA). Bots get
  neither count nor validity. Unpublished posts 404.
- One `post_earning_views` row per reader/post/day is both the dedupe
  record and the qualification record: the light load ping inserts it,
  the valid ping updates it (`active_seconds` keeps the max, `is_valid`
  once true stays true).
- **Reader identity**: logged-in = HMAC(user id); guest =
  HMAC(anonymous_id + IP + UA), keyed by `AUTH_ENCRYPTION_KEY`. Raw IP
  is never stored or logged. Anonymous id alone would be trivially
  rotated; IP alone would merge Bangladesh mobile-NAT users (§9.3) —
  hence the combination. Note: `c.IP()` follows the existing auth
  pattern; behind Cloudflare Tunnel the anonymous id is what mainly
  separates guests.
- Rate limit: 600 pings/minute per hashed IP (in-memory, single
  instance; generous because of shared NAT).
- Frontend `ViewTracker`: light ping on load, active time only while
  `document.visibilityState === "visible"`, scroll flag at 300px or
  25% of the page, one valid ping at threshold (also on `pagehide`),
  `keepalive` fetch with credentials, anonymous id in localStorage.
  **Do Not Track**: the earning ping and anonymous id are skipped; the
  light public-count ping still fires without an id.

## Earning job

In-process worker in the backend (like the email worker): runs at
startup (catch-up) and hourly. A PostgreSQL advisory lock
(`pg_try_advisory_lock`) makes concurrent instances safe; every money
movement is also idempotent by unique constraint, so reruns and
concurrent runs can never double-credit.

1. **Daily earning** — for completed Asia/Dhaka days (`day < today`)
   with valid views and no `earning_daily` row yet, oldest first:
   `amount = floor((valid_views × rate + remainder_in) / 1000)`,
   `remainder_out` carries to the post's next processed day (gap days
   carry from the last processed day). Example: 19 views at 50/1000 →
   0 Vabna, remainder 950; 1 view next day → 1 Vabna, remainder 0.
   Amount 0 still records the row (remainder chain) with no ledger
   entry (`wallet_ledger.amount_vabna <> 0`). Amount > 0: wallet
   auto-created, `earning` ledger credit to the **pending** bucket
   (idempotency key `earning:<earning_daily_id>`),
   `pending += amount`, `lifetime_earned += amount` — one transaction
   per day-row. Validity was gated at ping time, so a post hidden or a
   badge revoked after the earning day still gets its pending row; the
   hold release reverses it (below).
2. **Hold release** — pending rows with `day <= today(Dhaka) − hold_days`:
   - Post still published → `approved`, two `hold_release` legs
     (pending −X, balance +X; keys `hold:<id>:pending` / `:balance`),
     `pending -= X`, `balance += X`. The ledger bucket/source contract
     requires `earning_daily_id IS NULL` for `hold_release`, so the link
     is in the idempotency key and note.
   - Post hidden/deleted/rejected (any non-published state) →
     `reversed`, `earning_reversal` −X in pending with
     `reverses_entry_id` pointing at the original credit (key
     `reversal:<id>`), `pending -= X`, `lifetime_earned -= X`.

Day boundary is **Asia/Dhaka** everywhere (view date, earning day, hold
cutoff). Money is integer Vabna/poisha only; approximate BDT is
`floor(vabna × poisha_per_100 / 100)`.

## Invariants (tested)

- Ledger bucket sums equal wallet buckets
  (`sum(pending legs) = pending_vabna`, same for balance).
- `lifetime_earned` = earning credits − earning reversals.
- Double/concurrent job runs produce exactly one credit per day-row.
- Remainder chain matches the schema check constraints.
- Rate change never alters past earning amounts.

## API

| Route | Auth | Notes |
| --- | --- | --- |
| `POST /api/v1/posts/:slug/view` | optional | public + valid view ping |
| `GET /api/v1/me/wallet` | user | balances, rate, approx poisha, mins, settings |
| `GET /api/v1/me/wallet/ledger?limit&cursor` | user | newest first, cursor paginated |
| `GET /api/v1/me/earning?limit` | user | daily rows + totals by status |
| `GET /api/v1/admin/wallet/overview` | staff + TOTP | totals, top earners, recent ledger |
| `GET /api/v1/admin/wallet/exchange-rates` | staff + TOTP | rate history |
| `POST /api/v1/admin/wallet/exchange-rate` | admin + TOTP | `{bdt_poisha_per_100_vabna, reason}` → 201, audited |

Moderators are read-only; the rate change is admin-only and writes an
`audit_log` row (`wallet.exchange_rate_changed`) in the same transaction.

## UI

- main-web `/wallet` (login-required, `noindex`, robots-disallowed):
  balance/hold/lifetime/rate cards, approximate ৳, payout-minimum
  progress, daily earning table, ledger list; non-Trainers get an
  explainer CTA. Header shows a ভাবনা link when logged in.
- Admin SPA `#/wallet`: overview totals, top earners, current rate +
  history + change form (admin only; moderators see read-only), recent
  ledger.

## Manual verification

1. Deploy backend (job starts with the process; check logs for
   `wallet earning job started`), deploy main-web + admin.
2. As a Trainer, publish a post; from another account/browser read it
   ≥30s with scroll. `posts.view_count` +1; one `post_earning_views`
   row with `is_valid = true` for today (Dhaka).
3. Next Dhaka day (or backdate a test row in a staging DB): within an
   hour an `earning_daily` row appears; `/wallet` shows pending/hold.
4. Admin `#/wallet`: totals move; change the rate with a reason —
   history shows the new row, audit log has the entry, user wallet
   approx ৳ updates, past earning amounts unchanged. Moderator sees
   the page but no form.
5. Hide a post with pending earning older than the hold (staging:
   backdate `earning_daily.day`): next job run reverses it and pending
   drops.

## Known limits

- Valid-view signals are client-reported (active seconds/scroll);
  server-side checks are dedupe, exclusions, bot UA, and rate limit.
  Suspicious-traffic review (§9.3) is not built yet.
- A reader who views as guest then logs in the same day can count
  twice (different reader hashes); accepted for v1.
- Payouts, payout methods, and Vabna transfers: step 14 / out of v1.
