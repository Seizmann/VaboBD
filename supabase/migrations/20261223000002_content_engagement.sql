-- VaboBD — content, media, engagement, moderation, and view tracking.

set search_path = public, extensions;

-- ---------------------------------------------------------------------------
-- categories — no image/icon columns by design (§6.1, §2.3).
-- Slugs are stored lowercase and unique, which makes uniqueness case-insensitive.
-- ---------------------------------------------------------------------------
create table public.categories (
  id            uuid primary key default gen_random_uuid(),
  name          text not null check (char_length(name) > 0),
  slug          text not null unique check (slug ~ '^[a-z0-9]+(-[a-z0-9]+)*$'),
  description   text not null default '',
  display_order integer not null default 0,
  is_active     boolean not null default true,
  created_at    timestamptz not null default now(),
  updated_at    timestamptz not null default now()
);

create index categories_active_order_idx on public.categories (is_active, display_order);

-- ---------------------------------------------------------------------------
-- tags — secondary topics. One primary category per post; extra topics via tags.
-- ---------------------------------------------------------------------------
create table public.tags (
  id         uuid primary key default gen_random_uuid(),
  name       text not null check (char_length(name) > 0),
  slug       text not null unique check (slug ~ '^[a-z0-9]+(-[a-z0-9]+)*$'),
  created_at timestamptz not null default now()
);

-- ---------------------------------------------------------------------------
-- posts — structured blocks + extracted plain text + cached rendered HTML.
-- featured_media_id FK is added after media is created below.
-- ---------------------------------------------------------------------------
create table public.posts (
  id                uuid primary key default gen_random_uuid(),
  author_id         uuid not null references public.users (id) on delete restrict,
  category_id       uuid not null references public.categories (id) on delete restrict,
  title             text not null default '',
  slug              text not null unique check (slug ~ '^[a-z0-9]+(-[a-z0-9]+)*$'),
  status            text not null default 'draft'
                    check (status in ('draft', 'pending', 'published', 'rejected', 'hidden')),
  block_json        jsonb not null default '[]'::jsonb,
  plain_text        text not null default '',
  rendered_html     text not null default '',
  excerpt           text not null default '',
  featured_media_id uuid,
  view_count        bigint not null default 0 check (view_count >= 0),
  hot_score         double precision not null default 0,
  is_featured       boolean not null default false,
  is_ai_generated   boolean not null default false,
  published_at      timestamptz,
  rejection_reason  text,
  search_vector     tsvector generated always as (
                      setweight(to_tsvector('simple', coalesce(title, '')), 'A') ||
                      setweight(to_tsvector('simple', coalesce(plain_text, '')), 'B')
                    ) stored,
  deleted_at        timestamptz,
  created_at        timestamptz not null default now(),
  updated_at        timestamptz not null default now(),
  check (status <> 'published' or published_at is not null),
  -- Composite FK target so earning_daily can prove post and author match.
  unique (id, author_id)
);

-- Public read paths: published posts by date, category, author, hot, featured.
create index posts_published_at_idx on public.posts (published_at desc)
  where status = 'published' and deleted_at is null;
create index posts_category_published_idx on public.posts (category_id, published_at desc)
  where status = 'published' and deleted_at is null;
create index posts_author_published_idx on public.posts (author_id, published_at desc)
  where status = 'published' and deleted_at is null;
create index posts_hot_idx on public.posts (hot_score desc, published_at desc)
  where status = 'published' and deleted_at is null;
create index posts_featured_idx on public.posts (published_at desc)
  where is_featured and status = 'published' and deleted_at is null;

-- Moderation queue.
create index posts_pending_queue_idx on public.posts (created_at)
  where status = 'pending' and deleted_at is null;

-- Search: FTS on title (A) + plain text (B), plus trigrams for typo tolerance
-- and Bangla/Banglish matching. Published rows only.
create index posts_search_vector_idx on public.posts using gin (search_vector)
  where status = 'published' and deleted_at is null;
create index posts_title_trgm_idx on public.posts using gin (lower(title) gin_trgm_ops)
  where status = 'published' and deleted_at is null;
create index posts_plain_text_trgm_idx on public.posts using gin (lower(plain_text) gin_trgm_ops)
  where status = 'published' and deleted_at is null;

-- ---------------------------------------------------------------------------
-- media — images only (WebP), served from R2 (primary) or B2 (archive/overflow).
-- post_id (usage) + profiles.avatar_media_id + posts.featured_media_id drive
-- orphan cleanup: a row with no references and no deleted_at can be purged.
-- ---------------------------------------------------------------------------
create table public.media (
  id            uuid primary key default gen_random_uuid(),
  uploader_id   uuid references public.users (id) on delete set null,
  post_id       uuid references public.posts (id) on delete set null,
  provider      text not null check (provider in ('r2', 'b2')),
  storage_key   text not null unique check (char_length(storage_key) > 0),
  thumbnail_key text,
  width         integer not null check (width > 0),
  height        integer not null check (height > 0),
  byte_size     bigint not null check (byte_size between 1 and 10485760),
  content_hash  text not null check (char_length(content_hash) > 0),
  alt_text      text not null default '',
  created_at    timestamptz not null default now(),
  updated_at    timestamptz not null default now()
);

create index media_content_hash_idx on public.media (content_hash);
create index media_post_id_idx on public.media (post_id);
create index media_uploader_id_idx on public.media (uploader_id);
create index media_orphan_sweep_idx on public.media (created_at) where post_id is null;

alter table public.posts
  add constraint posts_featured_media_fk
  foreign key (featured_media_id) references public.media (id) on delete set null;
create index posts_featured_media_idx on public.posts (featured_media_id)
  where featured_media_id is not null;

alter table public.profiles
  add constraint profiles_avatar_media_fk
  foreign key (avatar_media_id) references public.media (id) on delete set null;
create index profiles_avatar_media_idx on public.profiles (avatar_media_id)
  where avatar_media_id is not null;

-- ---------------------------------------------------------------------------
-- post_tags / post_revisions / post_slug_redirects
-- ---------------------------------------------------------------------------
create table public.post_tags (
  post_id    uuid not null references public.posts (id) on delete cascade,
  tag_id     uuid not null references public.tags (id) on delete cascade,
  created_at timestamptz not null default now(),
  primary key (post_id, tag_id)
);

create index post_tags_tag_id_idx on public.post_tags (tag_id);

create table public.post_revisions (
  id            uuid primary key default gen_random_uuid(),
  post_id       uuid not null references public.posts (id) on delete cascade,
  editor_id     uuid references public.users (id) on delete set null,
  title         text not null default '',
  block_json    jsonb not null default '[]'::jsonb,
  plain_text    text not null default '',
  rendered_html text not null default '',
  excerpt       text not null default '',
  created_at    timestamptz not null default now()
);

create index post_revisions_post_id_idx on public.post_revisions (post_id, created_at desc);

create table public.post_slug_redirects (
  id         uuid primary key default gen_random_uuid(),
  post_id    uuid not null references public.posts (id) on delete cascade,
  old_slug   text not null unique check (old_slug ~ '^[a-z0-9]+(-[a-z0-9]+)*$'),
  created_at timestamptz not null default now()
);

create index post_slug_redirects_post_id_idx on public.post_slug_redirects (post_id);

-- ---------------------------------------------------------------------------
-- comments — one reply level (enforced by trigger below).
-- visible | hidden | deleted; deleted is the soft-delete state.
-- ---------------------------------------------------------------------------
create table public.comments (
  id         uuid primary key default gen_random_uuid(),
  post_id    uuid not null references public.posts (id) on delete cascade,
  author_id  uuid not null references public.users (id) on delete restrict,
  parent_id  uuid references public.comments (id) on delete cascade,
  body       text not null check (char_length(body) > 0),
  status     text not null default 'visible'
             check (status in ('visible', 'hidden', 'deleted')),
  deleted_at timestamptz,
  created_at timestamptz not null default now(),
  updated_at timestamptz not null default now(),
  check ((status = 'deleted') = (deleted_at is not null))
);

create index comments_post_id_idx on public.comments (post_id, created_at);
create index comments_parent_id_idx on public.comments (parent_id);
create index comments_author_id_idx on public.comments (author_id, created_at desc);

create or replace function public.enforce_comment_reply_depth()
returns trigger
language plpgsql
as $$
declare
  parent_post_id uuid;
  parent_parent_id uuid;
begin
  if new.parent_id is null then
    return new;
  end if;
  if new.parent_id = new.id then
    raise exception 'A comment cannot reply to itself';
  end if;

  select post_id, parent_id
    into parent_post_id, parent_parent_id
    from public.comments
   where id = new.parent_id;

  if not found then
    raise exception 'Parent comment does not exist';
  end if;
  if parent_post_id <> new.post_id then
    raise exception 'Reply must belong to the same post as its parent';
  end if;
  if parent_parent_id is not null then
    raise exception 'Only one reply level is allowed';
  end if;

  return new;
end;
$$;

create trigger comments_enforce_reply_depth
  before insert or update of parent_id, post_id on public.comments
  for each row execute function public.enforce_comment_reply_depth();

-- ---------------------------------------------------------------------------
-- Engagement: likes, bookmarks, follows, notifications, reports.
-- ---------------------------------------------------------------------------
create table public.post_likes (
  post_id    uuid not null references public.posts (id) on delete cascade,
  user_id    uuid not null references public.users (id) on delete cascade,
  created_at timestamptz not null default now(),
  primary key (post_id, user_id)
);

create index post_likes_user_id_idx on public.post_likes (user_id);

create table public.bookmarks (
  post_id    uuid not null references public.posts (id) on delete cascade,
  user_id    uuid not null references public.users (id) on delete cascade,
  created_at timestamptz not null default now(),
  primary key (post_id, user_id)
);

create index bookmarks_user_id_idx on public.bookmarks (user_id, created_at desc);

create table public.follows (
  follower_id uuid not null references public.users (id) on delete cascade,
  followee_id uuid not null references public.users (id) on delete cascade,
  created_at  timestamptz not null default now(),
  primary key (follower_id, followee_id),
  check (follower_id <> followee_id)
);

create index follows_followee_id_idx on public.follows (followee_id);

create table public.notifications (
  id         uuid primary key default gen_random_uuid(),
  user_id    uuid not null references public.users (id) on delete cascade,
  type       text not null check (char_length(type) > 0),
  actor_id   uuid references public.users (id) on delete set null,
  post_id    uuid references public.posts (id) on delete set null,
  comment_id uuid references public.comments (id) on delete set null,
  payload    jsonb not null default '{}'::jsonb,
  read_at    timestamptz,
  created_at timestamptz not null default now()
);

create index notifications_user_id_idx on public.notifications (user_id, created_at desc);
create index notifications_unread_idx on public.notifications (user_id, created_at desc)
  where read_at is null;

create table public.reports (
  id              uuid primary key default gen_random_uuid(),
  reporter_id     uuid references public.users (id) on delete set null,
  target_type     text not null check (target_type in ('post', 'comment', 'user')),
  target_post_id  uuid references public.posts (id) on delete cascade,
  target_comment_id uuid references public.comments (id) on delete cascade,
  target_user_id  uuid references public.users (id) on delete cascade,
  reason          text not null
                  check (reason in ('copyright', 'false_claim', 'fraud', 'spam', 'harassment', 'other')),
  details         text not null default '',
  status          text not null default 'open'
                  check (status in ('open', 'reviewing', 'resolved', 'dismissed')),
  resolved_by     uuid references public.users (id) on delete set null,
  resolution_note text,
  resolved_at     timestamptz,
  created_at      timestamptz not null default now(),
  updated_at      timestamptz not null default now(),
  check (
    (target_type = 'post' and target_post_id is not null
      and target_comment_id is null and target_user_id is null) or
    (target_type = 'comment' and target_comment_id is not null
      and target_post_id is null and target_user_id is null) or
    (target_type = 'user' and target_user_id is not null
      and target_post_id is null and target_comment_id is null)
  )
);

create index reports_queue_idx on public.reports (status, created_at);
create index reports_target_post_idx on public.reports (target_post_id);
create index reports_target_comment_idx on public.reports (target_comment_id);
create index reports_target_user_idx on public.reports (target_user_id);
create index reports_reporter_idx on public.reports (reporter_id);

-- ---------------------------------------------------------------------------
-- moderation_actions — append-only audit trail of moderation decisions.
-- ---------------------------------------------------------------------------
create table public.moderation_actions (
  id             uuid primary key default gen_random_uuid(),
  moderator_id   uuid references public.users (id) on delete set null,
  action         text not null check (action in (
                   'post_approved', 'post_rejected', 'post_hidden', 'post_restored',
                   'post_featured', 'post_unfeatured',
                   'comment_hidden', 'comment_restored', 'comment_deleted',
                   'user_warned', 'user_suspended', 'user_banned', 'user_unbanned',
                   'trainer_approved', 'trainer_rejected', 'trainer_revoked'
                 )),
  post_id        uuid references public.posts (id) on delete set null,
  comment_id     uuid references public.comments (id) on delete set null,
  target_user_id uuid references public.users (id) on delete set null,
  reason         text not null default '',
  created_at     timestamptz not null default now(),
  check (post_id is not null or comment_id is not null or target_user_id is not null)
);

create index moderation_actions_post_idx on public.moderation_actions (post_id, created_at desc);
create index moderation_actions_target_user_idx on public.moderation_actions (target_user_id, created_at desc);
create index moderation_actions_moderator_idx on public.moderation_actions (moderator_id, created_at desc);
create index moderation_actions_created_at_idx on public.moderation_actions (created_at desc);

-- ---------------------------------------------------------------------------
-- post_views_daily — daily public view aggregates (never update posts.view_count
-- on every request; the backend rolls these up on a schedule).
-- ---------------------------------------------------------------------------
create table public.post_views_daily (
  post_id    uuid not null references public.posts (id) on delete cascade,
  view_date  date not null,
  views      bigint not null default 0 check (views >= 0),
  created_at timestamptz not null default now(),
  updated_at timestamptz not null default now(),
  primary key (post_id, view_date)
);

create index post_views_daily_date_idx on public.post_views_daily (view_date);

-- ---------------------------------------------------------------------------
-- post_earning_views — earning-view deduplication and qualification.
-- One earning view per reader per post per day. reader_hash is a hash of
-- account / anonymous ID + device/IP signals; raw IP is never stored.
-- ---------------------------------------------------------------------------
create table public.post_earning_views (
  id             uuid primary key default gen_random_uuid(),
  post_id        uuid not null references public.posts (id) on delete cascade,
  reader_hash    text not null check (char_length(reader_hash) > 0),
  view_date      date not null,
  active_seconds integer not null default 0 check (active_seconds >= 0),
  is_valid       boolean not null default false,
  created_at     timestamptz not null default now(),
  updated_at     timestamptz not null default now(),
  unique (post_id, reader_hash, view_date)
);

create index post_earning_views_valid_idx on public.post_earning_views (post_id, view_date)
  where is_valid;
