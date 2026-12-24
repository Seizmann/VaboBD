-- VaboBD — roadmap step 17 (hardening): TOTP replay protection.
--
-- A TOTP code is valid for its whole 30-second step (plus one step of
-- clock-skew tolerance either side), so without server-side state the
-- same code can be replayed — e.g. a phished/shoulder-surfed login code
-- reused within the window, or the setup-confirm code reused at login.
-- users.totp_last_used_step records the highest time-step counter ever
-- accepted for the account; the backend rejects any code whose step is
-- <= the recorded one and claims the step with a conditional UPDATE so
-- concurrent replays cannot both pass. NULL = no code accepted yet
-- (also reset when a new secret is set up or TOTP is disabled).
-- No reference data changes, so supabase/seed.sql needs no sync.

set search_path = public, extensions;

alter table public.users
  add column totp_last_used_step bigint;
