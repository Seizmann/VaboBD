package posts

import (
	"strconv"
	"time"

	"github.com/gofiber/fiber/v3"
)

// Sitemap data feeds the web app's per-kind dynamic sitemaps
// (/sitemaps/posts-1.xml, /sitemaps/authors-1.xml, ...). Unlike the
// public list endpoints (capped at 50 for UI use), this returns a
// complete, paginated inventory so no published URL drops out of the
// sitemap as the site grows. Only public, indexable content is
// included: published posts, authors with at least one published
// post, tags used by published posts, and active categories.

const (
	sitemapDefaultLimit = 1000
	sitemapMaxLimit     = 5000
)

// sitemapQueries maps a sitemap kind to its count and page queries.
// Page queries take $1 = limit, $2 = offset and return
// (slug, updated_at) rows; for authors the slug is the username.
var sitemapQueries = map[string]struct{ count, page string }{
	"posts": {
		count: `select count(*) from posts
			where status = 'published' and deleted_at is null`,
		page: `select slug, updated_at from posts
			where status = 'published' and deleted_at is null
			order by updated_at desc, slug limit $1 offset $2`,
	},
	"authors": {
		count: `select count(*) from (
			select pr.user_id from profiles pr
			join users u on u.id = pr.user_id and u.status = 'active' and u.deleted_at is null
			join posts p on p.author_id = pr.user_id
				and p.status = 'published' and p.deleted_at is null
			group by pr.user_id) t`,
		page: `select pr.username,
				greatest(pr.updated_at, max(p.updated_at)) as updated_at
			from profiles pr
			join users u on u.id = pr.user_id and u.status = 'active' and u.deleted_at is null
			join posts p on p.author_id = pr.user_id
				and p.status = 'published' and p.deleted_at is null
			group by pr.user_id, pr.username, pr.updated_at
			order by updated_at desc, pr.username limit $1 offset $2`,
	},
	"tags": {
		count: `select count(*) from (
			select t.id from tags t
			join post_tags pt on pt.tag_id = t.id
			join posts p on p.id = pt.post_id
				and p.status = 'published' and p.deleted_at is null
			group by t.id) t`,
		page: `select t.slug, max(p.updated_at) as updated_at
			from tags t
			join post_tags pt on pt.tag_id = t.id
			join posts p on p.id = pt.post_id
				and p.status = 'published' and p.deleted_at is null
			group by t.id, t.slug
			order by updated_at desc, t.slug limit $1 offset $2`,
	},
	"categories": {
		count: `select count(*) from categories where is_active`,
		page: `select c.slug,
				greatest(c.updated_at, coalesce(max(p.updated_at), c.updated_at)) as updated_at
			from categories c
			left join posts p on p.category_id = c.id
				and p.status = 'published' and p.deleted_at is null
			where c.is_active
			group by c.id, c.slug, c.updated_at
			order by updated_at desc, c.slug limit $1 offset $2`,
	},
}

func clampSitemapLimit(raw string) int {
	n, err := strconv.Atoi(raw)
	if err != nil || n < 1 {
		return sitemapDefaultLimit
	}
	if n > sitemapMaxLimit {
		return sitemapMaxLimit
	}
	return n
}

func clampSitemapOffset(raw string) int {
	n, err := strconv.Atoi(raw)
	if err != nil || n < 0 {
		return 0
	}
	return n
}

// GET /api/v1/sitemap/:kind?limit=&offset=
// kind is one of posts, authors, tags, categories.
func (s *Service) sitemapEntries(c fiber.Ctx) error {
	kind := c.Params("kind")
	q, ok := sitemapQueries[kind]
	if !ok {
		return writeErr(c, fiber.StatusNotFound, "not_found", "Unknown sitemap kind")
	}
	limit := clampSitemapLimit(c.Query("limit"))
	offset := clampSitemapOffset(c.Query("offset"))

	var total int64
	if err := s.pool.QueryRow(c.Context(), q.count).Scan(&total); err != nil {
		return internalErr(c)
	}
	rows, err := s.pool.Query(c.Context(), q.page, limit, offset)
	if err != nil {
		return internalErr(c)
	}
	defer rows.Close()
	type entry struct {
		Slug      string    `json:"slug"`
		UpdatedAt time.Time `json:"updated_at"`
	}
	out := []entry{}
	for rows.Next() {
		var v entry
		if err := rows.Scan(&v.Slug, &v.UpdatedAt); err != nil {
			return internalErr(c)
		}
		out = append(out, v)
	}
	if rows.Err() != nil {
		return internalErr(c)
	}
	return c.JSON(fiber.Map{
		"kind":    kind,
		"total":   total,
		"limit":   limit,
		"offset":  offset,
		"entries": out,
	})
}
