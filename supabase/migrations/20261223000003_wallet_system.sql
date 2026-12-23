-- VaboBD — wallet/earning, payouts, exchange rates, and system tables.

set search_path = public, extensions;

-- ---------------------------------------------------------------------------
-- wallets — integer Vabna only. balance = withdrawable, pending = in hold.
-- ---------------------------------------------------------------------------
create table public.wallets (
  user_id                   uuid primary key references public.users (id) on delete restrict,
  balance_vabna             bigint not null default 0 check (balance_vabna >= 0),
  pending_vabna             bigint not null default 0 check (pending_vabna >= 0),
  lifetime_earned_vabna     bigint not null default 0 check (lifetime_earned_vabna >= 0),
  lifetime_withdrawn_vabna  bigint not null default 0 check (lifetime_withdrawn_vabna >= 0),
  created_at                timestamptz not null default now(),
  updated_at                timestamptz not null default now()
);

-- ---------------------------------------------------------------------------
-- wallet_ledger — append-only. Corrections are reversing entries pointing at
-- the original entry. Every entry has a unique idempotency key.
-- amount_vabna is signed: positive = credit, negative = debit.
-- ---------------------------------------------------------------------------
create table public.wallet_ledger (
  id                uuid primary key default gen_random_uuid(),
  wallet_user_id    uuid not null references public.wallets (user_id) on delete restrict,
  entry_type        text not null check (entry_type in (
                      'earning', 'earning_reversal',
                      'payout_debit', 'payout_refund',
                      'adjustment', 'adjustment_reversal'
                    )),
  amount_vabna      bigint not null check (amount_vabna <> 0),
  idempotency_key   text not null unique check (char_length(idempotency_key) > 0),
  reverses_entry_id uuid references public.wallet_ledger (id) on delete restrict,
  note              text not null default '',
  created_by        uuid references public.users (id) on delete set null,
  created_at        timestamptz not null default now(),
  check ((entry_type in ('earning_reversal', 'adjustment_reversal')) = (reverses_entry_id is not null))
);

create index wallet_ledger_wallet_time_idx on public.wallet_ledger (wallet_user_id, created_at desc);
create index wallet_ledger_reverses_idx on public.wallet_ledger (reverses_entry_id)
  where reverses_entry_id is not null;

-- ---------------------------------------------------------------------------
-- earning_daily — per-post daily valid views, applied rate, and Vabna earned.
-- amount = floor(valid_views * rate / 1000), enforced by check.
-- ---------------------------------------------------------------------------
create table public.earning_daily (
  id           uuid primary key default gen_random_uuid(),
  post_id      uuid not null references public.posts (id) on delete restrict,
  author_id    uuid not null references public.users (id) on delete restrict,
  day          date not null,
  valid_views  integer not null default 0 check (valid_views >= 0),
  rate_vabna_per_1000_views bigint not null check (rate_vabna_per_1000_views >= 0),
  amount_vabna bigint not null check (amount_vabna >= 0),
  status       text not null default 'pending'
               check (status in ('pending', 'approved', 'reversed')),
  approved_at  timestamptz,
  reversal_reason text,
  created_at   timestamptz not null default now(),
  updated_at   timestamptz not null default now(),
  unique (post_id, day),
  check (amount_vabna = (valid_views::bigint * rate_vabna_per_1000_views) / 1000)
);

create index earning_daily_author_day_idx on public.earning_daily (author_id, day);
create index earning_daily_pending_idx on public.earning_daily (day) where status = 'pending';

-- ---------------------------------------------------------------------------
-- payout_methods — bKash/Nagad/Rocket/bank details encrypted at rest.
-- Only the masked display value is stored in plaintext.
-- ---------------------------------------------------------------------------
create table public.payout_methods (
  id                 uuid primary key default gen_random_uuid(),
  user_id            uuid not null references public.users (id) on delete cascade,
  method_type        text not null check (method_type in ('bkash', 'nagad', 'rocket', 'bank')),
  encrypted_payload  bytea not null check (octet_length(encrypted_payload) > 0),
  masked_value       text not null check (char_length(masked_value) > 0),
  deleted_at         timestamptz,
  created_at         timestamptz not null default now(),
  updated_at         timestamptz not null default now()
);

create index payout_methods_user_idx on public.payout_methods (user_id) where deleted_at is null;

-- ---------------------------------------------------------------------------
-- payout_requests — Vabna amount locked at the current rate; BDT in poisha.
-- bdt_amount_poisha = floor(vabna_amount * locked_rate / 100), enforced by check.
-- ---------------------------------------------------------------------------
create table public.payout_requests (
  id                              uuid primary key default gen_random_uuid(),
  user_id                         uuid not null references public.users (id) on delete restrict,
  payout_method_id                uuid not null references public.payout_methods (id) on delete restrict,
  vabna_amount                    bigint not null check (vabna_amount > 0),
  locked_rate_poisha_per_100_vabna bigint not null check (locked_rate_poisha_per_100_vabna > 0),
  bdt_amount_poisha               bigint not null check (bdt_amount_poisha >= 0),
  status                          text not null default 'pending'
                                  check (status in ('pending', 'approved', 'paid', 'rejected')),
  idempotency_key                 text not null unique check (char_length(idempotency_key) > 0),
  approved_by                     uuid references public.users (id) on delete set null,
  approved_at                     timestamptz,
  paid_at                         timestamptz,
  rejected_at                     timestamptz,
  rejection_reason                text,
  transaction_id                  text,
  created_at                      timestamptz not null default now(),
  updated_at                      timestamptz not null default now(),
  check (bdt_amount_poisha = (vabna_amount * locked_rate_poisha_per_100_vabna) / 100),
  check (status <> 'paid' or transaction_id is not null)
);

create index payout_requests_status_idx on public.payout_requests (status, created_at);
create index payout_requests_user_idx on public.payout_requests (user_id, created_at desc);

-- ---------------------------------------------------------------------------
-- exchange_rates — append-only rate history. Rate is integer poisha per
-- 100 Vabna: 100 Vabna = 10 BDT = 1000 poisha at launch.
-- ---------------------------------------------------------------------------
create table public.exchange_rates (
  id                          uuid primary key default gen_random_uuid(),
  bdt_poisha_per_100_vabna    bigint not null check (bdt_poisha_per_100_vabna > 0),
  effective_at                timestamptz not null default now(),
  created_by                  uuid references public.users (id) on delete set null,
  reason                      text not null default '',
  created_at                  timestamptz not null default now()
);

create index exchange_rates_effective_at_idx on public.exchange_rates (effective_at desc);

-- ---------------------------------------------------------------------------
-- settings — admin-configurable thresholds, limits, and rates.
-- ---------------------------------------------------------------------------
create table public.settings (
  key         text primary key check (key ~ '^[a-z][a-z0-9_]*$'),
  value       jsonb not null,
  description text not null default '',
  updated_by  uuid references public.users (id) on delete set null,
  created_at  timestamptz not null default now(),
  updated_at  timestamptz not null default now()
);

-- ---------------------------------------------------------------------------
-- audit_log — append-only trail for sensitive actions.
-- ---------------------------------------------------------------------------
create table public.audit_log (
  id          uuid primary key default gen_random_uuid(),
  actor_id    uuid references public.users (id) on delete set null,
  action      text not null check (char_length(action) > 0),
  entity_type text not null default '',
  entity_id   text,
  metadata    jsonb not null default '{}'::jsonb,
  ip_hash     text,
  created_at  timestamptz not null default now()
);

create index audit_log_actor_idx on public.audit_log (actor_id, created_at desc);
create index audit_log_entity_idx on public.audit_log (entity_type, entity_id);
create index audit_log_created_at_idx on public.audit_log (created_at desc);

-- ---------------------------------------------------------------------------
-- email_outbox — queued transactional email with retry state.
-- ---------------------------------------------------------------------------
create table public.email_outbox (
  id                  uuid primary key default gen_random_uuid(),
  to_email            text not null check (char_length(to_email) > 0),
  template            text not null check (char_length(template) > 0),
  payload             jsonb not null default '{}'::jsonb,
  status              text not null default 'queued'
                      check (status in ('queued', 'sending', 'sent', 'failed')),
  attempts            integer not null default 0 check (attempts >= 0),
  next_attempt_at     timestamptz not null default now(),
  last_error          text,
  provider_message_id text,
  sent_at             timestamptz,
  created_at          timestamptz not null default now(),
  updated_at          timestamptz not null default now()
);

create index email_outbox_queue_idx on public.email_outbox (next_attempt_at)
  where status = 'queued';
create index email_outbox_status_idx on public.email_outbox (status, created_at);

-- ---------------------------------------------------------------------------
-- background_jobs — state/checkpoint for scheduled backend jobs.
-- ---------------------------------------------------------------------------
create table public.background_jobs (
  name             text primary key check (char_length(name) > 0),
  last_status      text check (last_status in ('running', 'succeeded', 'failed')),
  last_started_at  timestamptz,
  last_finished_at timestamptz,
  last_error       text,
  state            jsonb not null default '{}'::jsonb,
  created_at       timestamptz not null default now(),
  updated_at       timestamptz not null default now()
);

-- ---------------------------------------------------------------------------
-- Search support: Bangla/Banglish synonym mapping and zero-result log.
-- ---------------------------------------------------------------------------
create table public.search_synonyms (
  id         uuid primary key default gen_random_uuid(),
  term       text not null check (char_length(term) > 0),
  synonyms   text[] not null check (cardinality(synonyms) >= 1),
  created_at timestamptz not null default now(),
  updated_at timestamptz not null default now()
);

create unique index search_synonyms_term_lower_key on public.search_synonyms (lower(term));

create table public.search_zero_results (
  id         uuid primary key default gen_random_uuid(),
  query      text not null check (char_length(query) > 0),
  created_at timestamptz not null default now()
);

create index search_zero_results_query_idx on public.search_zero_results (lower(query));
create index search_zero_results_created_at_idx on public.search_zero_results (created_at desc);

-- ---------------------------------------------------------------------------
-- updated_at triggers on every mutable table.
-- ---------------------------------------------------------------------------
do $$
declare
  t text;
begin
  foreach t in array array[
    'users', 'profiles', 'trainer_applications',
    'categories', 'posts', 'media', 'comments', 'reports',
    'post_views_daily', 'post_earning_views',
    'wallets', 'earning_daily', 'payout_methods', 'payout_requests',
    'settings', 'email_outbox', 'background_jobs', 'search_synonyms'
  ] loop
    execute format(
      'create trigger %I_set_updated_at before update on public.%I for each row execute function public.set_updated_at()',
      t, t
    );
  end loop;
end;
$$;

-- ---------------------------------------------------------------------------
-- Append-only enforcement: ledger, rate history, audit trail, moderation log.
-- ---------------------------------------------------------------------------
do $$
declare
  t text;
begin
  foreach t in array array[
    'wallet_ledger', 'exchange_rates', 'audit_log', 'moderation_actions'
  ] loop
    execute format(
      'create trigger %I_append_only before update or delete on public.%I for each row execute function public.prevent_update_delete()',
      t, t
    );
  end loop;
end;
$$;

-- ---------------------------------------------------------------------------
-- RLS: enabled on every table with NO policies = deny-all safety net.
-- The Go backend connects via DATABASE_URL as the table owner, which is not
-- subject to RLS unless FORCE ROW LEVEL SECURITY is set (deliberately not set).
-- ---------------------------------------------------------------------------
do $$
declare
  t text;
begin
  foreach t in array array[
    'users', 'profiles', 'sessions', 'oauth_accounts', 'auth_tokens', 'trainer_applications',
    'categories', 'tags', 'posts', 'media', 'post_tags', 'post_revisions',
    'post_slug_redirects', 'comments', 'post_likes', 'bookmarks', 'follows',
    'notifications', 'reports', 'moderation_actions',
    'post_views_daily', 'post_earning_views',
    'wallets', 'wallet_ledger', 'earning_daily', 'payout_methods', 'payout_requests',
    'exchange_rates', 'settings', 'audit_log', 'email_outbox', 'background_jobs',
    'search_synonyms', 'search_zero_results'
  ] loop
    execute format('alter table public.%I enable row level security', t);
  end loop;
end;
$$;

-- Revoke table/sequence privileges from Supabase's anon and authenticated
-- roles where they exist (local PostgreSQL has no such roles; skip safely).
do $$
begin
  if exists (select 1 from pg_roles where rolname = 'anon') then
    execute 'revoke all on all tables in schema public from anon';
    execute 'revoke all on all sequences in schema public from anon';
    execute 'alter default privileges in schema public revoke all on tables from anon';
    execute 'alter default privileges in schema public revoke all on sequences from anon';
  end if;
  if exists (select 1 from pg_roles where rolname = 'authenticated') then
    execute 'revoke all on all tables in schema public from authenticated';
    execute 'revoke all on all sequences in schema public from authenticated';
    execute 'alter default privileges in schema public revoke all on tables from authenticated';
    execute 'alter default privileges in schema public revoke all on sequences from authenticated';
  end if;
end;
$$;

revoke execute on function public.set_updated_at() from public;
revoke execute on function public.prevent_update_delete() from public;
revoke execute on function public.enforce_comment_reply_depth() from public;
