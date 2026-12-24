# Search (roadmap step 11)

PostgreSQL FTS + pg_trgm, no separate search service (REQUIREMENT.md §10).

## Endpoints

- `GET /api/v1/search?q=&cursor=&limit=` — published posts only.
  Response `{posts, next_cursor, total, query}`; post shape matches the
  posts list. Empty query returns an empty page (not an error).
- `GET /api/v1/search/suggest?q=` — up to 8 suggestions
  (`{type: post|tag|category, label, href}`) for the header autocomplete.
- Admin (staff + TOTP): `GET /api/v1/admin/search/zero-results`,
  `GET /api/v1/admin/search/synonyms`; admin-only, audit-logged
  `POST /api/v1/admin/search/synonyms` (upsert by term) and
  `DELETE /api/v1/admin/search/synonyms/:id`.

## How matching works

- `posts.search_vector` (generated, migration 2): title weight A,
  plain text weight B, `simple` config (no stemming — Bangla-safe).
  GIN index + trigram indexes on title/plain text, published rows only.
- Query terms are normalized (lowercase, punctuation stripped, Bangla
  vowel-sign marks preserved), expanded through `search_synonyms` in
  both directions (বিকাশ ↔ bkash), and matched as prefix tsquery:
  `(bkash:* | বিকাশ:*) & (account:* | অ্যাকাউন্ট:*)`.
- A post also matches on title trigram similarity > 0.25 (typos),
  title substring, exact tag name/slug, category name/slug, or author
  username/display name.
- Ranking: `4*ts_rank_cd + 2*title similarity + tag 1.5 / category 1.0 /
  author 1.0 boosts + 0.05*ln(1+views+5*likes) + 0.3*recency decay
  (30-day half-life-ish)`. Cursor is (score, id) keyset.

## Synonyms

Seeded by migration `20261224000006_search_synonyms_seed.sql` (~30 common
Bangla/Banglish pairs; production ignores `seed.sql`, which is kept in
sync). Add more from the admin panel → Search insight, or the API above.
One row per concept is enough — expansion is bidirectional.

## Zero results

A search with no matches inserts the normalized query into
`search_zero_results` (no user/IP identity). The admin panel aggregates
by query with hit counts for content planning.
