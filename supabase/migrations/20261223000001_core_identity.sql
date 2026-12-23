-- VaboBD — core identity: extensions, shared helpers, users and auth tables.
-- Supabase is used as the PostgreSQL database only; no Supabase Auth objects.
-- Only the Go backend connects (via DATABASE_URL), so RLS is deny-all safety net.

set search_path = public, extensions;

create extension if not exists pgcrypto;
create extension if not exists pg_trgm;

-- Keep updated_at honest on mutable tables (attached to tables in the wallet/system file).
create or replace function public.set_updated_at()
returns trigger
language plpgsql
as $$
begin
  new.updated_at := now();
  return new;
end;
$$;

-- Append-only tables reject UPDATE and DELETE outright.
create or replace function public.prevent_update_delete()
returns trigger
language plpgsql
as $$
begin
  raise exception 'Table % is append-only; % is not allowed', tg_table_name, tg_op;
end;
$$;

-- ---------------------------------------------------------------------------
-- users — accounts. Three independent axes live across users/profiles:
--   users.role (user | moderator | admin)
--   profiles.trust_level (new | trusted)
--   profiles.trainer_status (none | pending | approved | revoked)
-- ---------------------------------------------------------------------------
create table public.users (
  id                 uuid primary key default gen_random_uuid(),
  email              text not null check (char_length(email) > 0),
  password_hash      text check (password_hash is null or char_length(password_hash) > 0),
  email_verified_at  timestamptz,
  role               text not null default 'user'
                     check (role in ('user', 'moderator', 'admin')),
  is_official        boolean not null default false,
  status             text not null default 'active'
                     check (status in ('active', 'suspended', 'banned', 'deleted')),
  totp_secret_encrypted text,
  last_login_at      timestamptz,
  deleted_at         timestamptz,
  created_at         timestamptz not null default now(),
  updated_at         timestamptz not null default now()
);

create unique index users_email_lower_key on public.users (lower(email));
create index users_status_idx on public.users (status);

-- ---------------------------------------------------------------------------
-- profiles — public identity and the trainer/trust axes. 1:1 with users.
-- ---------------------------------------------------------------------------
create table public.profiles (
  user_id             uuid primary key references public.users (id) on delete cascade,
  username            text not null
                      check (username = lower(username) and char_length(username) between 3 and 32),
  display_name        text not null default '',
  avatar_media_id     uuid, -- FK added after media exists (content migration)
  bio                 text not null default '',
  trainer_status      text not null default 'none'
                      check (trainer_status in ('none', 'pending', 'approved', 'revoked')),
  is_founding_trainer boolean not null default false,
  trust_level         text not null default 'new'
                      check (trust_level in ('new', 'trusted')),
  approved_post_count integer not null default 0 check (approved_post_count >= 0),
  username_changed_at timestamptz,
  created_at          timestamptz not null default now(),
  updated_at          timestamptz not null default now()
);

create unique index profiles_username_lower_key on public.profiles (lower(username));

-- ---------------------------------------------------------------------------
-- sessions — opaque session cookies. Only the token hash is stored.
-- ---------------------------------------------------------------------------
create table public.sessions (
  id           uuid primary key default gen_random_uuid(),
  user_id      uuid not null references public.users (id) on delete cascade,
  token_hash   text not null unique,
  user_agent   text not null default '',
  ip_hash      text, -- hashed only; raw IP is never stored
  expires_at   timestamptz not null,
  revoked_at   timestamptz,
  last_seen_at timestamptz not null default now(),
  created_at   timestamptz not null default now()
);

create index sessions_user_id_idx on public.sessions (user_id);

-- ---------------------------------------------------------------------------
-- oauth_accounts — v1 supports Google only. No provider tokens stored.
-- ---------------------------------------------------------------------------
create table public.oauth_accounts (
  id                  uuid primary key default gen_random_uuid(),
  user_id             uuid not null references public.users (id) on delete cascade,
  provider            text not null check (provider in ('google')),
  provider_account_id text not null,
  provider_email      text,
  created_at          timestamptz not null default now(),
  unique (provider, provider_account_id)
);

create index oauth_accounts_user_id_idx on public.oauth_accounts (user_id);

-- ---------------------------------------------------------------------------
-- auth_tokens — single-use email verification and password reset tokens.
-- Only hashes are stored; raw tokens never touch the database.
-- ---------------------------------------------------------------------------
create table public.auth_tokens (
  id         uuid primary key default gen_random_uuid(),
  user_id    uuid not null references public.users (id) on delete cascade,
  token_type text not null
             check (token_type in ('email_verification', 'password_reset')),
  token_hash text not null unique,
  expires_at timestamptz not null,
  used_at    timestamptz,
  created_at timestamptz not null default now()
);

create index auth_tokens_user_id_idx on public.auth_tokens (user_id, token_type);

-- ---------------------------------------------------------------------------
-- trainer_applications — Trainer recruitment queue and history.
-- ---------------------------------------------------------------------------
create table public.trainer_applications (
  id            uuid primary key default gen_random_uuid(),
  user_id       uuid not null references public.users (id) on delete cascade,
  status        text not null default 'pending'
                check (status in ('pending', 'approved', 'rejected')),
  message       text not null default '',
  reviewed_by   uuid references public.users (id) on delete set null,
  review_reason text,
  reviewed_at   timestamptz,
  created_at    timestamptz not null default now(),
  updated_at    timestamptz not null default now()
);

create index trainer_applications_queue_idx on public.trainer_applications (status, created_at);
create index trainer_applications_user_id_idx on public.trainer_applications (user_id);
-- At most one open application per user.
create unique index trainer_applications_one_pending_per_user
  on public.trainer_applications (user_id) where status = 'pending';
