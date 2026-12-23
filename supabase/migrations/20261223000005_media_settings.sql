-- VaboBD — media daily upload limit setting (REQUIREMENT.md §8.2 default).
-- Idempotent; safe after seed.sql or applied twice.
insert into public.settings (key, value, description) values
  ('media_daily_upload_limit', to_jsonb(50), 'Maximum image uploads per user per day')
on conflict (key) do nothing;
