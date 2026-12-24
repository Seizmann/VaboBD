-- VaboBD — Bangla/Banglish search synonyms (REQUIREMENT.md §10, step 11).
-- Reference data lives in a migration because production ignores seed.sql.
-- Idempotent. Expansion works both directions in the backend, so one row
-- per concept is enough; admin can extend via the admin panel.
insert into public.search_synonyms (term, synonyms) values
  ('bkash',     array['বিকাশ']),
  ('nagad',     array['নগদ']),
  ('rocket',    array['রকেট']),
  ('mobile',    array['মোবাইল']),
  ('internet',  array['ইন্টারনেট']),
  ('facebook',  array['ফেসবুক']),
  ('youtube',   array['ইউটিউব']),
  ('whatsapp',  array['হোয়াটসঅ্যাপ', 'হোয়াটসঅ্যাপ']),
  ('job',       array['চাকরি']),
  ('exam',      array['পরীক্ষা']),
  ('result',    array['রেজাল্ট', 'ফলাফল']),
  ('money',     array['টাকা']),
  ('online',    array['অনলাইন']),
  ('app',       array['অ্যাপ']),
  ('phone',     array['ফোন']),
  ('computer',  array['কম্পিউটার']),
  ('education', array['শিক্ষা']),
  ('government',array['সরকারি', 'সরকার']),
  ('bank',      array['ব্যাংক']),
  ('account',   array['অ্যাকাউন্ট', 'একাউন্ট']),
  ('free',      array['ফ্রি']),
  ('download',  array['ডাউনলোড']),
  ('video',     array['ভিডিও']),
  ('game',      array['গেম', 'খেলা']),
  ('cricket',   array['ক্রিকেট']),
  ('football',  array['ফুটবল']),
  ('ai',        array['এআই', 'কৃত্রিম বুদ্ধিমত্তা']),
  ('tips',      array['টিপস']),
  ('trick',     array['ট্রিক']),
  ('story',     array['গল্প'])
on conflict (lower(term)) do nothing;
