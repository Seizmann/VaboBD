-- VaboBD — owner decision 2026-12-24: verified badge + profile editing.
--
-- profiles.is_verified is a fourth identity axis, independent of role
-- (users.role), trust level (profiles.trust_level), and Trainer status
-- (profiles.trainer_status) — see REQUIREMENT.md §4.1. It is granted and
-- revoked by admins and moderators and carries no publishing, moderation,
-- or earning privilege; it only renders a green badge next to the name.
-- verified_at / verified_by record who granted it and when, for
-- accountability alongside the audit_log entry the backend writes.
-- Revoking clears all three columns together (check constraint below).
-- Not to be confused with users.email_verified_at (email verification).
--
-- media.purpose records why an image was uploaded (inline | featured |
-- avatar). The upload pipeline already processed per purpose but did not
-- persist it, so profile editing could not prove an avatar_media_id was
-- really uploaded as an avatar. Existing rows are backfilled from their
-- current references; anything unreferenced stays 'inline' (the default),
-- which also keeps older insert paths (tests, seeds) working unchanged.
-- No reference data changes, so supabase/seed.sql needs no sync.

set search_path = public, extensions;

alter table public.profiles
  add column is_verified boolean not null default false,
  add column verified_at timestamptz,
  add column verified_by uuid references public.users (id) on delete set null,
  add constraint profiles_verified_consistency check (
    (is_verified and verified_at is not null)
    or (not is_verified and verified_at is null and verified_by is null)
  );

alter table public.media
  add column purpose text not null default 'inline'
    check (purpose in ('inline', 'featured', 'avatar'));

update public.media m
set purpose = 'avatar'
where exists (
  select 1 from public.profiles p where p.avatar_media_id = m.id
);

update public.media m
set purpose = 'featured'
where purpose = 'inline'
  and exists (
    select 1 from public.posts p where p.featured_media_id = m.id
  );
