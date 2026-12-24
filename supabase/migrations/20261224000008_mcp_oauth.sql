-- VaboBD — MCP OAuth 2.1 authorization server (REQUIREMENT §12).
--
-- GitHub-style flow: MCP clients discover this authorization server from
-- the MCP resource metadata, register dynamically (RFC 7591), send the
-- user to /oauth/authorize, login + consent happen on vabobd.top with the
-- normal session cookie, and tokens come from /oauth/token (PKCE S256
-- required). Only hashes of codes/tokens/secrets are stored.
-- RLS deny-all like every other table; authorization lives in Go.

set search_path = public, extensions;

create table public.oauth_clients (
  client_id          text primary key,
  secret_hash        text, -- null for public clients (PKCE protects them)
  name               text not null default '',
  redirect_uris      text[] not null,
  grant_types        text[] not null default array['authorization_code','refresh_token'],
  token_endpoint_auth_method text not null default 'none'
                     check (token_endpoint_auth_method in ('none','client_secret_post')),
  created_by         uuid references public.users (id) on delete set null,
  created_at         timestamptz not null default now()
);

-- Pending authorization request: created by GET /oauth/authorize after
-- validation + session check, consumed by the consent page on
-- vabobd.top. Short-lived; the consent page only carries this id.
create table public.oauth_authorization_requests (
  id              uuid primary key default gen_random_uuid(),
  client_id       text not null references public.oauth_clients (client_id) on delete cascade,
  user_id         uuid not null references public.users (id) on delete cascade,
  redirect_uri    text not null,
  scopes          text not null,
  code_challenge  text not null,
  state           text not null default '',
  status          text not null default 'pending'
                  check (status in ('pending','approved','denied','expired')),
  expires_at      timestamptz not null,
  created_at      timestamptz not null default now()
);

create index oauth_auth_requests_user_idx
  on public.oauth_authorization_requests (user_id);

create table public.oauth_authorization_codes (
  code_hash       text primary key,
  client_id       text not null references public.oauth_clients (client_id) on delete cascade,
  user_id         uuid not null references public.users (id) on delete cascade,
  redirect_uri    text not null,
  scopes          text not null,
  code_challenge  text not null,
  expires_at      timestamptz not null,
  used_at         timestamptz,
  created_at      timestamptz not null default now()
);

create table public.oauth_access_tokens (
  token_hash  text primary key,
  client_id   text not null references public.oauth_clients (client_id) on delete cascade,
  user_id     uuid not null references public.users (id) on delete cascade,
  family_id   uuid not null,
  scopes      text not null,
  expires_at  timestamptz not null,
  revoked_at  timestamptz,
  created_at  timestamptz not null default now()
);

create index oauth_access_tokens_user_idx on public.oauth_access_tokens (user_id);
create index oauth_access_tokens_family_idx on public.oauth_access_tokens (family_id);

create table public.oauth_refresh_tokens (
  token_hash  text primary key,
  client_id   text not null references public.oauth_clients (client_id) on delete cascade,
  user_id     uuid not null references public.users (id) on delete cascade,
  family_id   uuid not null,
  scopes      text not null,
  expires_at  timestamptz not null,
  revoked_at  timestamptz,
  created_at  timestamptz not null default now()
);

create index oauth_refresh_tokens_family_idx on public.oauth_refresh_tokens (family_id);

alter table public.oauth_clients enable row level security;
alter table public.oauth_authorization_requests enable row level security;
alter table public.oauth_authorization_codes enable row level security;
alter table public.oauth_access_tokens enable row level security;
alter table public.oauth_refresh_tokens enable row level security;

do $$
begin
  if exists (select 1 from pg_roles where rolname = 'anon') then
    execute 'revoke all on public.oauth_clients, public.oauth_authorization_requests, public.oauth_authorization_codes, public.oauth_access_tokens, public.oauth_refresh_tokens from anon';
  end if;
  if exists (select 1 from pg_roles where rolname = 'authenticated') then
    execute 'revoke all on public.oauth_clients, public.oauth_authorization_requests, public.oauth_authorization_codes, public.oauth_access_tokens, public.oauth_refresh_tokens from authenticated';
  end if;
end $$;
