# Main web (apps/main-web, roadmap step 7)

Next.js App Router + TypeScript, plain CSS adapted from the owner-approved
prototype (Figma `sfZQlIDjNIRIg1FyP0yCFp`): cream, dark green + gold, serif
logo, pill nav, rounded cards. Fonts: Noto Sans/Serif Bengali via
`next/font/google`.

## Pages

Home (Featured → Hot → Recent with cursor load-more → সব Category),
`/post/<slug>` (block renderer, AI label, OG/Twitter meta, JSON-LD,
related posts, old-slug 301), `/category/<slug>`, `/tag/<slug>`,
`/categories`, `/@username` (rewrite to `/profile/<username>`), `/search`
(honest placeholder until step 11 search; category/tag browsing),
auth: `/login`, `/register`, `/verify-email`, `/forgot-password`,
`/reset-password`, `/auth/google/complete`; `/write` editor and
`/my-posts` (step 8, below); legal pages (step 16); `/sitemap.xml`
(index, below), `/robots.txt`, `/feed.xml`.

## Sitemaps

`/sitemap.xml` is a sitemap index. Each content kind gets its own
paginated dynamic sitemap under `/sitemaps/`: `pages.xml` (home,
categories index, legal/info pages), `posts-<n>.xml`,
`authors-<n>.xml` (profile URLs, authors with a published post),
`tags-<n>.xml` and `categories-<n>.xml` — 1,000 URLs per file,
newest first, with `lastmod`. Data comes from the backend
`GET /api/v1/sitemap/:kind` inventory API (complete list, not the
50-capped UI lists), revalidated hourly; when the API is down the
sitemaps still serve with the static pages. `robots.txt` points at
the index.

## Single-post page

Breadcrumb + BreadcrumbList JSON-LD, reading time, updated date,
table of contents (heading anchors `section-<n>`, shown with 3+
headings), share row (Facebook/WhatsApp/Telegram/X + copy link),
reading progress bar, reader font-size control (remembered), and
back-to-top. External links inside the article/comments first open a
leaving-site popup naming the destination host; only the explicit
continue button opens it in a new tab (`noopener`). Same-site,
subdomain, anchor, mailto/tel and modifier-clicks are untouched;
share intents opt out via `data-no-external-guard`.

## Editor (step 8)

`/write` (login required, email-verified to save/submit) is the animated
block editor: title, category, tags, excerpt, featured image upload
(`purpose=featured`, 1200×630 = OG), and a reorderable block list
(paragraph, heading, image, gallery, quote, code, table, button, callout,
warning, timeline, accordion, tabs, spoiler, divider, list). Text blocks
edit through Tiptap (bold/italic/strike/inline-code/link); storage is the
`packages/blocks` block_json shape (`rich` segments + plain `text`), never
raw HTML/CSS for regular users. Each block has animation preset
(fade/slide/zoom/typewriter/gradient/bounce/scroll-reveal), align, colour/
gradient swatch, radius and shadow pickers. Live preview renders the same
`<Blocks>` component as the published post (split view on desktop,
edit/preview tabs on mobile). Drafts autosave ~5s after changes (POST then
PATCH), with a localStorage backup; `/write?draft=<id>` resumes, `/my-posts`
lists own posts by status. Submit shows pending-review vs published.
Image upload goes through the backend pipeline; until R2 env is set the API
returns `503 media_not_configured` and the editor says so in Bangla.

Public data is server-fetched from the Go API with 60s revalidation and
degrades to empty states when the API is unreachable — the site renders
before the backend is deployed. Auth calls run in the browser with
`credentials: "include"` (shared `.vabobd.top` session cookie).

Raw `html` blocks render as escaped text until a sanitizer lands
(step 17) — never unsanitized `dangerouslySetInnerHTML`.

## Engagement (step 9)

Post page: like/bookmark (optimistic), comment count, report form,
threaded comments (reply one level, edit/delete own, report others),
follow button on the author card. Header shows a notification bell with
unread badge plus bookmarks link when logged in; the bell and an open
`/notifications` list poll the unread/list endpoints every 30s while
the tab is visible (plus refetch on navigation/focus), so a comment,
like, or follow from someone else appears without a manual refresh.
`/notifications` lists every notification type in Bangla (engagement,
post approve/reject, trainer, payout, verified badge) with links to
the post/comment, profile, wallet, or My Posts as applicable (click
marks read, "সব পড়া হয়েছে" marks all) and
`/bookmarks` lists saved posts; both redirect to login when
unauthenticated and are robots-disallowed. `/@username` now uses the
public profile endpoint (bio, trainer badge, post/follower/following
counts, follow button), falling back to post-author identity when the
API is down.

## Profile editing + verified badge (owner decision 2026-12-24)

Your own profile shows an **Edit Profile** button (client session check;
other profiles keep Follow) leading to `/settings/profile` (login
required, `noindex`, robots-disallowed): profile picture
upload/change/remove with preview (backend image pipeline,
`purpose=avatar`, JPEG/PNG/WebP/GIF ≤10 MB), display name (1–80 chars)
and bio (≤280 chars) with character counts. A chosen picture uploads
immediately (preview shows the server-processed image; an abandoned
upload is orphan-cleanup eligible), then save sends
`PATCH /api/v1/me/profile` with only the changed
fields (`avatar_media_id: null` removes the picture); success returns to
`/@username`. Email-unverified accounts see a verify-first notice (the
backend gates the write like comments/posts/uploads). Verified accounts
(staff-selected, REQUIREMENT §4.1) show a green badge next to their name
on the profile page, post meta + author card, comments, post lists, and
the header; `account_verified` / `verification_removed` notifications
render in Bangla.

## Vercel setup

- Project root directory: `apps/main-web` (monorepo; install from repo root
  with pnpm workspace).
- Domain: `vabobd.top` (+ `www` → apex redirect in Vercel).
- Env vars:
  - `NEXT_PUBLIC_API_BASE_URL=https://api.vabobd.top`
  - `NEXT_PUBLIC_SITE_URL=https://vabobd.top`
  - `NEXT_PUBLIC_TURNSTILE_SITE_KEY` (when Turnstile is enabled)

## Local

```bash
pnpm install
pnpm --filter @vabobd/main-web dev
pnpm --filter @vabobd/main-web lint
pnpm --filter @vabobd/main-web typecheck
pnpm --filter @vabobd/main-web test
pnpm --filter @vabobd/main-web build   # succeeds with API unreachable
```
