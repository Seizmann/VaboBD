-- VaboBD — roadmap step 17 (hardening): user-facing Trainer application.
--
-- trainer_applications shipped in 20261223000001 with the review queue
-- (status/message/reviewed_*) and a one-pending-per-user partial unique
-- index, but no way for an applicant to point at a sample of their
-- writing. Step 17 adds the optional sample post reference used by
-- POST /api/v1/me/trainer-application. ON DELETE SET NULL: deleting the
-- sample post must not delete the application history.
-- No reference data changes, so supabase/seed.sql needs no sync.

set search_path = public, extensions;

alter table public.trainer_applications
  add column sample_post_id uuid references public.posts (id) on delete set null;

create index trainer_applications_sample_post_idx
  on public.trainer_applications (sample_post_id)
  where sample_post_id is not null;
