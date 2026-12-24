// Package search implements public post search (REQUIREMENT.md §10,
// roadmap step 11): PostgreSQL FTS (title weight A, plain text B) +
// pg_trgm typo tolerance, Bangla/Banglish synonym expansion from the
// search_synonyms table, suggestions, and zero-result logging for the
// admin panel. Ranking blends relevance, popularity, and recency:
//
//	score = 4*ts_rank_cd(search_vector, query)
//	      + 2*trigram similarity(title, q)
//	      + tag/category/author match boosts (1.5 / 1.0 / 1.0)
//	      + 0.05*ln(1 + views + 5*likes)
//	      + 0.3*exp(-age_days/30)
package search

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"strconv"
	"strings"
	"time"
	"unicode"

	"github.com/gofiber/fiber/v3"
	"github.com/gofiber/fiber/v3/middleware/requestid"
	"github.com/jackc/pgx/v5/pgxpool"
)

type Service struct {
	pool *pgxpool.Pool
}

func NewService(pool *pgxpool.Pool) *Service { return &Service{pool: pool} }

func (s *Service) Register(app *fiber.App) {
	app.Get("/api/v1/search", s.search)
	app.Get("/api/v1/search/suggest", s.suggest)
}

// --- query handling ---

// normalize lowercases, strips punctuation, collapses whitespace.
func normalize(q string) string {
	var b strings.Builder
	lastSpace := true
	for _, r := range strings.ToLower(strings.TrimSpace(q)) {
		// Marks included: Bangla vowel signs (া ি ু) are Mn/Mc, not letters.
		if unicode.IsLetter(r) || unicode.IsDigit(r) || unicode.Is(unicode.M, r) {
			b.WriteRune(r)
			lastSpace = false
		} else if !lastSpace {
			b.WriteRune(' ')
			lastSpace = true
		}
	}
	return strings.TrimSpace(b.String())
}

func terms(q string) []string {
	n := normalize(q)
	if n == "" {
		return nil
	}
	t := strings.Fields(n)
	if len(t) > 8 {
		t = t[:8]
	}
	return t
}

// expand returns, per query term, the term plus its synonyms (both
// directions: term->synonyms and synonym->term+ siblings).
func (s *Service) expand(ctx context.Context, ts []string) [][]string {
	groups := make([][]string, len(ts))
	for i, t := range ts {
		groups[i] = []string{t}
	}
	rows, err := s.pool.Query(ctx, `
		select lower(term), synonyms from search_synonyms
		where lower(term) = any($1)
		   or exists (select 1 from unnest(synonyms) sy where lower(sy) = any($1))`, ts)
	if err != nil {
		return groups
	}
	defer rows.Close()
	type row struct {
		term string
		syns []string
	}
	var found []row
	for rows.Next() {
		var r row
		if rows.Scan(&r.term, &r.syns) == nil {
			found = append(found, r)
		}
	}
	for i, t := range ts {
		seen := map[string]bool{t: true}
		for _, r := range found {
			match := r.term == t
			for _, sy := range r.syns {
				if normalize(sy) == t {
					match = true
				}
			}
			if !match {
				continue
			}
			for _, v := range append([]string{r.term}, r.syns...) {
				if nv := normalize(v); nv != "" && !seen[nv] {
					seen[nv] = true
					groups[i] = append(groups[i], nv)
				}
			}
		}
	}
	return groups
}

// tsQuery builds a prefix tsquery string: (a:* | b:*) & (c:*).
// Variants are normalized (letters/digits/spaces only) before quoting.
func tsQuery(groups [][]string) string {
	var parts []string
	for _, g := range groups {
		var alts []string
		for _, v := range g {
			words := strings.Fields(v)
			var wp []string
			for _, w := range words {
				wp = append(wp, "'"+w+"':*")
			}
			if len(wp) > 0 {
				alts = append(alts, "("+strings.Join(wp, " & ")+")")
			}
		}
		if len(alts) > 0 {
			parts = append(parts, "("+strings.Join(alts, " | ")+")")
		}
	}
	return strings.Join(parts, " & ")
}

func allVariants(groups [][]string) []string {
	seen := map[string]bool{}
	var out []string
	for _, g := range groups {
		for _, v := range g {
			if !seen[v] {
				seen[v] = true
				out = append(out, v)
			}
		}
	}
	return out
}

// --- search ---

type postItem struct {
	ID              string     `json:"id"`
	Title           string     `json:"title"`
	Slug            string     `json:"slug"`
	Excerpt         string     `json:"excerpt"`
	Category        catRef     `json:"category"`
	Tags            []string   `json:"tags"`
	Author          authorRef  `json:"author"`
	FeaturedMediaID *string    `json:"featured_media_id"`
	IsFeatured      bool       `json:"is_featured"`
	IsAIGenerated   bool       `json:"is_ai_generated"`
	ViewCount       int64      `json:"view_count"`
	LikeCount       int64      `json:"like_count"`
	CommentCount    int64      `json:"comment_count"`
	PublishedAt     *time.Time `json:"published_at"`
	CreatedAt       time.Time  `json:"created_at"`
	UpdatedAt       time.Time  `json:"updated_at"`
	score           float64
}

type catRef struct {
	Name string `json:"name"`
	Slug string `json:"slug"`
}
type authorRef struct {
	Username      string  `json:"username"`
	DisplayName   string  `json:"display_name"`
	AvatarMediaID *string `json:"avatar_media_id"`
	IsVerified    bool    `json:"is_verified"`
}

type cursor struct {
	Score float64 `json:"s"`
	ID    string  `json:"id"`
}

func encodeCursor(c cursor) string {
	b, _ := json.Marshal(c)
	return base64.RawURLEncoding.EncodeToString(b)
}
func decodeCursor(raw string) (cursor, bool) {
	b, err := base64.RawURLEncoding.DecodeString(raw)
	if err != nil {
		return cursor{}, false
	}
	var c cursor
	if json.Unmarshal(b, &c) != nil || c.ID == "" {
		return cursor{}, false
	}
	return c, true
}

const matchWhere = `
p.status = 'published' and p.deleted_at is null and (
  p.search_vector @@ to_tsquery('simple', $1)
  or similarity(lower(p.title), $2) > 0.25
  or lower(p.title) like '%' || $2 || '%'
  or exists (select 1 from post_tags pt join tags t on t.id = pt.tag_id
             where pt.post_id = p.id and (lower(t.name) = any($3) or lower(t.slug) = any($3)))
  or lower(c.name) = any($3) or c.slug = any($3)
  or lower(pr.username) = any($3) or lower(pr.display_name) like '%' || $2 || '%'
)`

const scoreExpr = `
(4 * ts_rank_cd(p.search_vector, to_tsquery('simple', $1))
 + 2 * similarity(lower(p.title), $2)
 + case when exists (select 1 from post_tags pt join tags t on t.id = pt.tag_id
        where pt.post_id = p.id and (lower(t.name) = any($3) or lower(t.slug) = any($3)))
        then 1.5 else 0 end
 + case when lower(c.name) = any($3) or c.slug = any($3) then 1.0 else 0 end
 + case when lower(pr.username) = any($3) then 1.0 else 0 end
 + 0.05 * ln(1 + p.view_count + 5 * (select count(*) from post_likes pl where pl.post_id = p.id))
 + 0.3 * exp(-greatest(extract(epoch from now() - coalesce(p.published_at, p.created_at)) / 86400, 0) / 30))`

func (s *Service) search(c fiber.Ctx) error {
	q := normalize(c.Query("q"))
	ts := terms(q)
	limit := clampLimit(c.Query("limit"))
	if len(ts) == 0 {
		return c.JSON(fiber.Map{"posts": []postItem{}, "next_cursor": nil, "total": 0, "query": q})
	}
	ctx := c.Context()
	groups := s.expand(ctx, ts)
	tsq := tsQuery(groups)
	variants := allVariants(groups)

	var total int64
	err := s.pool.QueryRow(ctx, `
		select count(*) from posts p
		join categories c on c.id = p.category_id
		join profiles pr on pr.user_id = p.author_id
		where `+matchWhere, tsq, q, variants).Scan(&total)
	if err != nil {
		return internalErr(c)
	}
	if total == 0 {
		// Zero-result insight for content planning; no identity stored.
		_, _ = s.pool.Exec(ctx, `insert into search_zero_results (query) values ($1)`, q)
		return c.JSON(fiber.Map{"posts": []postItem{}, "next_cursor": nil, "total": 0, "query": q})
	}

	args := []any{tsq, q, variants}
	where := matchWhere
	if raw := c.Query("cursor"); raw != "" {
		cur, ok := decodeCursor(raw)
		if !ok {
			return writeErr(c, fiber.StatusBadRequest, "invalid_cursor", "Invalid cursor")
		}
		args = append(args, cur.Score, cur.ID)
		where += ` and (` + scoreExpr + `, p.id) < ($4, $5::uuid)`
	}
	args = append(args, limit+1)
	rows, err := s.pool.Query(ctx, `
		select p.id::text, p.title, p.slug, p.excerpt, c.name, c.slug,
		  pr.username, pr.display_name, pr.avatar_media_id::text, pr.is_verified,
		  p.featured_media_id::text,
		  p.is_featured, p.is_ai_generated, p.view_count,
		  (select count(*) from post_likes pl where pl.post_id = p.id),
		  (select count(*) from comments cm where cm.post_id = p.id and cm.status = 'visible'),
		  p.published_at, p.created_at, p.updated_at,
		  coalesce((select array_agg(t.slug order by t.slug) from post_tags pt
		            join tags t on t.id = pt.tag_id where pt.post_id = p.id), '{}'),
		  `+scoreExpr+` as score
		from posts p
		join categories c on c.id = p.category_id
		join profiles pr on pr.user_id = p.author_id
		where `+where+`
		order by score desc, p.id desc
		limit $`+strconv.Itoa(len(args)), args...)
	if err != nil {
		return internalErr(c)
	}
	defer rows.Close()
	items := []postItem{}
	for rows.Next() {
		var p postItem
		if err := rows.Scan(&p.ID, &p.Title, &p.Slug, &p.Excerpt, &p.Category.Name, &p.Category.Slug,
			&p.Author.Username, &p.Author.DisplayName, &p.Author.AvatarMediaID,
			&p.Author.IsVerified, &p.FeaturedMediaID,
			&p.IsFeatured, &p.IsAIGenerated, &p.ViewCount, &p.LikeCount, &p.CommentCount,
			&p.PublishedAt, &p.CreatedAt, &p.UpdatedAt, &p.Tags, &p.score); err != nil {
			return internalErr(c)
		}
		if p.Tags == nil {
			p.Tags = []string{}
		}
		items = append(items, p)
	}
	if rows.Err() != nil {
		return internalErr(c)
	}
	var next any
	if len(items) > limit {
		last := items[limit-1]
		next = encodeCursor(cursor{Score: last.score, ID: last.ID})
		items = items[:limit]
	}
	return c.JSON(fiber.Map{"posts": items, "next_cursor": next, "total": total, "query": q})
}

// --- suggest ---

func (s *Service) suggest(c fiber.Ctx) error {
	q := normalize(c.Query("q"))
	if len([]rune(q)) < 2 {
		return c.JSON(fiber.Map{"suggestions": []any{}})
	}
	ctx := c.Context()
	groups := s.expand(ctx, terms(q))
	variants := allVariants(groups)
	type sug struct {
		Type  string `json:"type"` // post | tag | category
		Label string `json:"label"`
		Href  string `json:"href"`
	}
	out := []sug{}
	rows, err := s.pool.Query(ctx, `
		select title, slug from posts
		where status = 'published' and deleted_at is null
		  and (lower(title) like '%' || $1 || '%' or similarity(lower(title), $1) > 0.3
		       or search_vector @@ to_tsquery('simple', $2))
		order by similarity(lower(title), $1) desc, published_at desc limit 5`,
		q, tsQuery(groups))
	if err == nil {
		for rows.Next() {
			var title, slug string
			if rows.Scan(&title, &slug) == nil {
				out = append(out, sug{"post", title, "/post/" + slug})
			}
		}
		rows.Close()
	}
	rows, err = s.pool.Query(ctx, `
		select t.name, t.slug from tags t
		where lower(t.name) like '%' || $1 || '%' or lower(t.slug) = any($2)
		order by t.name limit 3`, q, variants)
	if err == nil {
		for rows.Next() {
			var name, slug string
			if rows.Scan(&name, &slug) == nil {
				out = append(out, sug{"tag", name, "/tag/" + slug})
			}
		}
		rows.Close()
	}
	rows, err = s.pool.Query(ctx, `
		select name, slug from categories
		where is_active and (lower(name) like '%' || $1 || '%' or slug = any($2))
		order by display_order limit 3`, q, variants)
	if err == nil {
		for rows.Next() {
			var name, slug string
			if rows.Scan(&name, &slug) == nil {
				out = append(out, sug{"category", name, "/category/" + slug})
			}
		}
		rows.Close()
	}
	if len(out) > 8 {
		out = out[:8]
	}
	return c.JSON(fiber.Map{"suggestions": out})
}

func clampLimit(raw string) int {
	n, err := strconv.Atoi(raw)
	if err != nil || n < 1 {
		return 20
	}
	if n > 50 {
		return 50
	}
	return n
}

// --- errors (same envelope as other packages) ---

func writeErr(c fiber.Ctx, status int, code, message string) error {
	return c.Status(status).JSON(fiber.Map{"error": fiber.Map{
		"code": code, "message": message, "request_id": requestid.FromContext(c),
	}})
}
func internalErr(c fiber.Ctx) error {
	return writeErr(c, fiber.StatusInternalServerError, "internal", "Something went wrong")
}
