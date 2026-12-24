-- VaboBD seed data — idempotent (safe to run more than once).
-- Local/preview only: Supabase production deploy ignores seed.sql and applies
-- the equivalent reference data via migrations/20261223000004_seed_reference_data.sql.
-- Contains no users, passwords, or secrets.

-- Categories from REQUIREMENT.md §6.1.
insert into public.categories (name, slug, display_order) values
  ('AI ও প্রযুক্তি',                'ai-and-technology',           1),
  ('মোবাইল ও অ্যাপ',                'mobile-and-apps',             2),
  ('ইন্টারনেট ও সোশ্যাল মিডিয়া',    'internet-and-social-media',   3),
  ('টাকা ও মোবাইল ব্যাংকিং',         'money-and-mobile-banking',    4),
  ('সরকারি সেবা',                   'government-services',         5),
  ('শিক্ষা',                        'education',                   6),
  ('চাকরি ও ক্যারিয়ার',             'jobs-and-career',             7),
  ('টিপস ও ট্রিকস',                  'tips-and-tricks',             8),
  ('বিনোদন',                        'entertainment',               9),
  ('খেলাধুলা',                      'sports',                     10),
  ('গল্প ও ভাবনা',                   'stories-and-thoughts',       11),
  ('অন্যান্য',                      'other',                      12)
on conflict (slug) do nothing;

-- Default admin-configurable settings (REQUIREMENT.md §4.2, §5, §9, §12).
-- Values use proper JSON types: numbers are JSON numbers, flags are booleans.
insert into public.settings (key, value, description) values
  ('trusted_min_approved_posts',        to_jsonb(5),     'Approved posts required before a user becomes trusted'),
  ('trusted_min_account_age_days',      to_jsonb(7),     'Account age (days) required before a user becomes trusted'),
  ('new_user_daily_post_limit',         to_jsonb(2),     'Maximum posts per day for new (non-trusted) users'),
  ('earning_vabna_per_1000_valid_views', to_jsonb(50),   'Vabna earned per 1,000 valid views'),
  ('earning_hold_days',                 to_jsonb(30),    'Days earned Vabna is held before becoming withdrawable'),
  ('payout_min_vabna_mobile',           to_jsonb(5000),  'Minimum payout in Vabna for bKash/Nagad/Rocket'),
  ('payout_min_vabna_bank',             to_jsonb(10000), 'Minimum payout in Vabna for bank transfer'),
  ('valid_view_seconds',                to_jsonb(30),    'Active visible seconds required for a valid earning view'),
  ('ai_daily_post_limit',               to_jsonb(3),     'Daily AI/MCP post limit (placeholder pending owner decision, REQUIREMENT.md §20)'),
  ('mcp_publishing_enabled',            to_jsonb(true),  'Emergency switch: allow MCP/AI publishing'),
  ('media_daily_upload_limit',          to_jsonb(50),    'Maximum image uploads per user per day')
on conflict (key) do nothing;

-- Initial exchange rate: 100 Vabna = 10 BDT = 1000 poisha.
insert into public.exchange_rates (bdt_poisha_per_100_vabna, effective_at, reason)
select 1000, '2026-12-23T00:00:00Z'::timestamptz, 'Initial rate: 100 Vabna = 10 BDT'
where not exists (select 1 from public.exchange_rates);

-- Bangla/Banglish search synonyms (REQUIREMENT.md §10). Kept in sync with
-- migration 20261224000006_search_synonyms_seed.sql (production path).
insert into public.search_synonyms (term, synonyms) values
  ('bkash', array['বিকাশ']), ('nagad', array['নগদ']), ('rocket', array['রকেট']),
  ('mobile', array['মোবাইল']), ('internet', array['ইন্টারনেট']),
  ('facebook', array['ফেসবুক']), ('youtube', array['ইউটিউব']),
  ('whatsapp', array['হোয়াটসঅ্যাপ', 'হোয়াটসঅ্যাপ']),
  ('job', array['চাকরি']), ('exam', array['পরীক্ষা']),
  ('result', array['রেজাল্ট', 'ফলাফল']), ('money', array['টাকা']),
  ('online', array['অনলাইন']), ('app', array['অ্যাপ']), ('phone', array['ফোন']),
  ('computer', array['কম্পিউটার']), ('education', array['শিক্ষা']),
  ('government', array['সরকারি', 'সরকার']), ('bank', array['ব্যাংক']),
  ('account', array['অ্যাকাউন্ট', 'একাউন্ট']), ('free', array['ফ্রি']),
  ('download', array['ডাউনলোড']), ('video', array['ভিডিও']),
  ('game', array['গেম', 'খেলা']), ('cricket', array['ক্রিকেট']),
  ('football', array['ফুটবল']), ('ai', array['এআই', 'কৃত্রিম বুদ্ধিমত্তা']),
  ('tips', array['টিপস']), ('trick', array['ট্রিক']), ('story', array['গল্প'])
on conflict (lower(term)) do nothing;
