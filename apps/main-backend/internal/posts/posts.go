package posts

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/gofiber/fiber/v3"
	"github.com/gofiber/fiber/v3/middleware/requestid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/Seizmann/VaboBD/apps/main-backend/internal/auth"
	"github.com/Seizmann/VaboBD/apps/main-backend/internal/email"
	"github.com/Seizmann/VaboBD/apps/main-backend/internal/notify"
)

// Service holds posts dependencies. Auth provides session + CSRF middleware.
type Service struct {
	pool *pgxpool.Pool
	auth *auth.Service
	now  func() time.Time
}

func NewService(pool *pgxpool.Pool, authSvc *auth.Service) *Service {
	return &Service{pool: pool, auth: authSvc, now: time.Now}
}

// Register mounts public, author, and moderation routes.
func (s *Service) Register(app *fiber.App) {
	g := app.Group("/api/v1", s.auth.CSRFOriginCheck)
	g.Get("/categories", s.listCategories)
	g.Get("/tags", s.listTags)
	g.Get("/posts", s.listPosts)
	g.Get("/posts/:slug", s.getPostBySlug)
	g.Get("/sitemap/:kind", s.sitemapEntries)

	g.Post("/posts", s.auth.RequireAuth, s.createPost)
	g.Get("/me/posts", s.auth.RequireAuth, s.myPosts)
	g.Get("/me/posts/:id", s.auth.RequireAuth, s.myPost)
	g.Patch("/posts/:id", s.auth.RequireAuth, s.updatePost)
	g.Post("/posts/:id/submit", s.auth.RequireAuth, s.submitPost)
	g.Post("/posts/:id/unpublish", s.auth.RequireAuth, s.unpublishPost)
	g.Delete("/posts/:id", s.auth.RequireAuth, s.deletePost)

	g.Get("/moderation/pending", s.auth.RequireAuth, s.requireModerator, s.pendingQueue)
	g.Post("/moderation/posts/:id/approve", s.auth.RequireAuth, s.requireModerator, s.approvePost)
	g.Post("/moderation/posts/:id/reject", s.auth.RequireAuth, s.requireModerator, s.rejectPost)
	g.Post("/moderation/posts/:id/hide", s.auth.RequireAuth, s.requireModerator, s.hidePost)
	g.Post("/moderation/posts/:id/unhide", s.auth.RequireAuth, s.requireModerator, s.unhidePost)
	g.Post("/moderation/posts/:id/feature", s.auth.RequireAuth, s.requireModerator, s.featurePost)
}

func (s *Service) requireModerator(c fiber.Ctx) error {
	p := auth.PrincipalFrom(c)
	if p == nil || (p.Role != "moderator" && p.Role != "admin") {
		return writeErr(c, fiber.StatusForbidden, "forbidden", "Moderator access required")
	}
	return c.Next()
}

// --- shared helpers ---

type errEnvelope struct {
	Error struct {
		Code      string `json:"code"`
		Message   string `json:"message"`
		RequestID string `json:"request_id,omitempty"`
	} `json:"error"`
}

func writeErr(c fiber.Ctx, status int, code, message string) error {
	var env errEnvelope
	env.Error.Code = code
	env.Error.Message = message
	env.Error.RequestID = requestid.FromContext(c)
	return c.Status(status).JSON(env)
}

func internalErr(c fiber.Ctx) error {
	return writeErr(c, fiber.StatusInternalServerError, "internal_error", "Internal server error")
}

func notFound(c fiber.Ctx) error {
	return writeErr(c, fiber.StatusNotFound, "not_found", "Not found")
}

func bindJSON(c fiber.Ctx, v any) bool {
	return json.Unmarshal(c.Body(), v) == nil
}

type authorRef struct {
	Username      string  `json:"username"`
	DisplayName   string  `json:"display_name"`
	AvatarMediaID *string `json:"avatar_media_id"`
	// IsVerified is the staff-granted green badge (REQUIREMENT §4.1),
	// not email verification.
	IsVerified bool `json:"is_verified"`
}

type categoryRef struct {
	Name string `json:"name"`
	Slug string `json:"slug"`
}

type postItem struct {
	ID              string      `json:"id"`
	Title           string      `json:"title"`
	Slug            string      `json:"slug"`
	Excerpt         string      `json:"excerpt"`
	Status          string      `json:"status,omitempty"`
	Category        categoryRef `json:"category"`
	Tags            []string    `json:"tags"`
	Author          authorRef   `json:"author"`
	FeaturedMediaID *string     `json:"featured_media_id"`
	IsFeatured      bool        `json:"is_featured"`
	IsAIGenerated   bool        `json:"is_ai_generated"`
	ViewCount       int64       `json:"view_count"`
	LikeCount       int64       `json:"like_count"`
	CommentCount    int64       `json:"comment_count"`
	PublishedAt     *time.Time  `json:"published_at"`
	CreatedAt       time.Time   `json:"created_at"`
	UpdatedAt       time.Time   `json:"updated_at"`
	// full-post fields
	BlockJSON       json.RawMessage `json:"block_json,omitempty"`
	RenderedHTML    string          `json:"rendered_html,omitempty"`
	RejectionReason *string         `json:"rejection_reason,omitempty"`

	authorID   string
	categoryID string
	plainText  string
	// hotScore ranks sort=hot; never serialized.
	hotScore  int64
	deletedAt *time.Time
}

// Hot-score weights, interpolated into postSelect below.
const (
	hotWeightValidView = 1
	hotWeightLike      = 5
	hotWeightComment   = 10
)

var postSelect = fmt.Sprintf(`
select p.id::text, p.title, p.slug, p.excerpt, p.status,
  c.name, c.slug, p.author_id::text, p.category_id::text,
  pr.username, pr.display_name, pr.avatar_media_id::text, pr.is_verified,
  p.featured_media_id::text, p.is_featured, p.is_ai_generated,
  p.view_count, hv.hot_score, p.published_at, p.created_at, p.updated_at,
  p.block_json, p.plain_text, p.rendered_html, p.rejection_reason, p.deleted_at,
  coalesce((select array_agg(t.slug order by t.slug) from post_tags pt
            join tags t on t.id = pt.tag_id where pt.post_id = p.id), '{}'),
  (select count(*) from post_likes pl where pl.post_id = p.id),
  (select count(*) from comments cm where cm.post_id = p.id and cm.status = 'visible')
from posts p
join categories c on c.id = p.category_id
join profiles pr on pr.user_id = p.author_id
-- Hot score (owner decision 2026-12-24): engagement in the last 7
-- Asia/Dhaka calendar days (today + previous 6), weighted by strength:
--   score = valid_views*1 + likes*5 + comments*10
-- A valid view (30s+ active read) is the base signal; a like is a
-- deliberate endorsement worth several reads; a visible comment is the
-- strongest signal, worth two likes. The 7-day window itself provides
-- freshness, so no extra time decay is applied. Weights are the
-- hotWeight* constants below, interpolated into this query.
-- Window start is Dhaka midnight 6 days ago; view_date is a Dhaka date
-- (see wallet.views), likes/comments compare created_at to the same
-- instant. Per-post counts ride existing indexes: post_earning_views
-- (post_id, view_date) partial, post_likes PK (post_id, user_id),
-- comments (post_id, created_at). Zero-score posts fall back to
-- recency in the hot order, so Hot never empties.
left join lateral (
  select
    (select count(*) from post_earning_views pev
      where pev.post_id = p.id and pev.is_valid
        and pev.view_date >= (now() at time zone 'Asia/Dhaka')::date - 6) * %d
    + (select count(*) from post_likes pl
        where pl.post_id = p.id
          and pl.created_at >= ((now() at time zone 'Asia/Dhaka')::date - 6)
                                at time zone 'Asia/Dhaka') * %d
    + (select count(*) from comments cm
        where cm.post_id = p.id and cm.status = 'visible'
          and cm.created_at >= ((now() at time zone 'Asia/Dhaka')::date - 6)
                                at time zone 'Asia/Dhaka') * %d
    as hot_score
) hv on true `, hotWeightValidView, hotWeightLike, hotWeightComment)

func scanPost(row pgx.Row) (*postItem, error) {
	var p postItem
	var tags []string
	err := row.Scan(&p.ID, &p.Title, &p.Slug, &p.Excerpt, &p.Status,
		&p.Category.Name, &p.Category.Slug, &p.authorID, &p.categoryID,
		&p.Author.Username, &p.Author.DisplayName, &p.Author.AvatarMediaID,
		&p.Author.IsVerified, &p.FeaturedMediaID, &p.IsFeatured, &p.IsAIGenerated,
		&p.ViewCount, &p.hotScore, &p.PublishedAt, &p.CreatedAt, &p.UpdatedAt,
		&p.BlockJSON, &p.plainText, &p.RenderedHTML, &p.RejectionReason, &p.deletedAt,
		&tags, &p.LikeCount, &p.CommentCount)
	if err != nil {
		return nil, err
	}
	if tags == nil {
		tags = []string{}
	}
	p.Tags = tags
	return &p, nil
}

// listView strips full-post fields for list responses.
func (p *postItem) listView() postItem {
	v := *p
	v.BlockJSON = nil
	v.RenderedHTML = ""
	v.RejectionReason = nil
	return v
}

func (s *Service) settingInt(ctx context.Context, key string, fallback int) int {
	var raw []byte
	err := s.pool.QueryRow(ctx, `select value from settings where key = $1`, key).Scan(&raw)
	if err != nil {
		return fallback
	}
	var n int
	if json.Unmarshal(raw, &n) != nil {
		return fallback
	}
	return n
}

// --- public reads ---

func (s *Service) listCategories(c fiber.Ctx) error {
	rows, err := s.pool.Query(c.Context(), `
		select c.name, c.slug, c.description, c.display_order,
		  (select count(*) from posts p where p.category_id = c.id
		     and p.status = 'published' and p.deleted_at is null)
		from categories c where c.is_active order by c.display_order, c.name`)
	if err != nil {
		return internalErr(c)
	}
	defer rows.Close()
	type cat struct {
		Name        string `json:"name"`
		Slug        string `json:"slug"`
		Description string `json:"description"`
		PostCount   int64  `json:"post_count"`
	}
	out := []cat{}
	for rows.Next() {
		var v cat
		var order int
		if err := rows.Scan(&v.Name, &v.Slug, &v.Description, &order, &v.PostCount); err != nil {
			return internalErr(c)
		}
		out = append(out, v)
	}
	if rows.Err() != nil {
		return internalErr(c)
	}
	return c.JSON(fiber.Map{"categories": out})
}

func (s *Service) listTags(c fiber.Ctx) error {
	limit := clampLimit(c.Query("limit"), 30)
	rows, err := s.pool.Query(c.Context(), `
		select t.name, t.slug, count(p.id)
		from tags t
		join post_tags pt on pt.tag_id = t.id
		join posts p on p.id = pt.post_id and p.status = 'published' and p.deleted_at is null
		group by t.id order by count(p.id) desc, t.slug limit $1`, limit)
	if err != nil {
		return internalErr(c)
	}
	defer rows.Close()
	type tag struct {
		Name      string `json:"name"`
		Slug      string `json:"slug"`
		PostCount int64  `json:"post_count"`
	}
	out := []tag{}
	for rows.Next() {
		var v tag
		if err := rows.Scan(&v.Name, &v.Slug, &v.PostCount); err != nil {
			return internalErr(c)
		}
		out = append(out, v)
	}
	if rows.Err() != nil {
		return internalErr(c)
	}
	return c.JSON(fiber.Map{"tags": out})
}

func clampLimit(raw string, def int) int {
	n, err := strconv.Atoi(raw)
	if err != nil || n < 1 {
		return def
	}
	if n > 50 {
		return 50
	}
	return n
}

func (s *Service) listPosts(c fiber.Ctx) error {
	sort := c.Query("sort", "recent")
	if sort != "recent" && sort != "hot" && sort != "featured" {
		return writeErr(c, fiber.StatusBadRequest, "invalid_sort", "sort must be recent, hot, or featured")
	}
	limit := clampLimit(c.Query("limit"), 20)

	where := []string{"p.status = 'published'", "p.deleted_at is null"}
	args := []any{}
	add := func(cond string, val any) {
		args = append(args, val)
		where = append(where, strings.Replace(cond, "?", "$"+strconv.Itoa(len(args)), 1))
	}
	if v := c.Query("category"); v != "" {
		add("c.slug = ?", v)
	}
	if v := c.Query("author"); v != "" {
		add("pr.username = ?", strings.ToLower(v))
	}
	if v := c.Query("tag"); v != "" {
		add(`exists (select 1 from post_tags pt join tags t on t.id = pt.tag_id
		             where pt.post_id = p.id and t.slug = ?)`, v)
	}
	if sort == "featured" {
		where = append(where, "p.is_featured")
	}
	if raw := c.Query("cursor"); raw != "" {
		cur, err := decodeCursor(raw)
		if err != nil {
			return writeErr(c, fiber.StatusBadRequest, "invalid_cursor", "Invalid cursor")
		}
		if sort == "hot" {
			args = append(args, cur.HotScore, cursorTime(cur), cur.ID)
			n := len(args)
			where = append(where, "(hv.hot_score, p.published_at, p.id) < ($"+strconv.Itoa(n-2)+", $"+strconv.Itoa(n-1)+", $"+strconv.Itoa(n)+"::uuid)")
		} else {
			args = append(args, cursorTime(cur), cur.ID)
			n := len(args)
			where = append(where, "(p.published_at, p.id) < ($"+strconv.Itoa(n-1)+", $"+strconv.Itoa(n)+"::uuid)")
		}
	}
	order := "p.published_at desc, p.id desc"
	if sort == "hot" {
		order = "hv.hot_score desc, p.published_at desc, p.id desc"
	}
	args = append(args, limit+1)
	query := postSelect + "where " + strings.Join(where, " and ") +
		" order by " + order + " limit $" + strconv.Itoa(len(args))

	rows, err := s.pool.Query(c.Context(), query, args...)
	if err != nil {
		return internalErr(c)
	}
	defer rows.Close()
	items := []postItem{}
	for rows.Next() {
		p, err := scanPost(rows)
		if err != nil {
			return internalErr(c)
		}
		items = append(items, p.listView())
	}
	if rows.Err() != nil {
		return internalErr(c)
	}
	next := ""
	if len(items) > limit {
		last := items[limit-1]
		items = items[:limit]
		cur := cursor{ID: last.ID, HotScore: last.hotScore}
		if last.PublishedAt != nil {
			cur.PublishedNano = last.PublishedAt.UnixNano()
		}
		next = encodeCursor(cur)
	}
	return c.JSON(fiber.Map{"posts": items, "next_cursor": next})
}

func (s *Service) getPostBySlug(c fiber.Ctx) error {
	slug := strings.ToLower(c.Params("slug"))
	p, err := scanPost(s.pool.QueryRow(c.Context(),
		postSelect+`where p.slug = $1 and p.status = 'published' and p.deleted_at is null`, slug))
	if errors.Is(err, pgx.ErrNoRows) {
		// Old slug? Redirect to the current one.
		var current string
		err := s.pool.QueryRow(c.Context(), `
			select p.slug from post_slug_redirects r join posts p on p.id = r.post_id
			where r.old_slug = $1 and p.status = 'published' and p.deleted_at is null`, slug).Scan(&current)
		if err == nil {
			return c.Redirect().Status(fiber.StatusMovedPermanently).To("/api/v1/posts/" + current)
		}
		return notFound(c)
	}
	if err != nil {
		return internalErr(c)
	}
	// view_count is owned by roadmap step 13 (valid-view tracking); not
	// incremented here.
	return c.JSON(fiber.Map{"post": p})
}

// --- author writes ---

type postInput struct {
	Title           *string         `json:"title"`
	Slug            *string         `json:"slug"`
	CategorySlug    *string         `json:"category_slug"`
	Tags            *[]string       `json:"tags"`
	BlockJSON       json.RawMessage `json:"block_json"`
	Excerpt         *string         `json:"excerpt"`
	FeaturedMediaID *string         `json:"featured_media_id"`
}

func canRawHTML(p *auth.Principal) bool {
	return p.Role == "admin" || p.IsOfficial
}

func (s *Service) slugTaken(ctx context.Context, slug, excludePostID string) bool {
	var exists bool
	err := s.pool.QueryRow(ctx, `
		select exists(select 1 from posts where slug = $1 and (nullif($2, '') is null or id <> nullif($2, '')::uuid))
		    or exists(select 1 from post_slug_redirects where old_slug = $1)`,
		slug, excludePostID).Scan(&exists)
	return err != nil || exists // fail closed
}

func (s *Service) resolveCategory(ctx context.Context, slug string) (string, error) {
	var id string
	err := s.pool.QueryRow(ctx,
		`select id::text from categories where slug = $1 and is_active`, slug).Scan(&id)
	return id, err
}

func (s *Service) validateFeaturedMedia(ctx context.Context, mediaID, authorID string) error {
	var owner *string
	err := s.pool.QueryRow(ctx, `select uploader_id::text from media where id = $1::uuid`, mediaID).Scan(&owner)
	if err != nil {
		return errors.New("featured media not found")
	}
	if owner == nil || *owner != authorID {
		return errors.New("featured media must belong to the author")
	}
	return nil
}

func SetPostTags(ctx context.Context, tx pgx.Tx, postID string, tags []tagInput) error {
	if _, err := tx.Exec(ctx, `delete from post_tags where post_id = $1::uuid`, postID); err != nil {
		return err
	}
	for _, t := range tags {
		var tagID string
		err := tx.QueryRow(ctx, `
			insert into tags (name, slug) values ($1, $2)
			on conflict (slug) do update set name = tags.name
			returning id::text`, t.Name, t.Slug).Scan(&tagID)
		if err != nil {
			return err
		}
		if _, err := tx.Exec(ctx,
			`insert into post_tags (post_id, tag_id) values ($1::uuid, $2::uuid) on conflict do nothing`,
			postID, tagID); err != nil {
			return err
		}
	}
	return nil
}

func (s *Service) createPost(c fiber.Ctx) error {
	p := auth.PrincipalFrom(c)
	if !p.EmailVerified {
		return writeErr(c, fiber.StatusForbidden, "email_not_verified", "Verify your email before posting")
	}
	var in postInput
	if !bindJSON(c, &in) || in.Title == nil || in.CategorySlug == nil {
		return writeErr(c, fiber.StatusBadRequest, "invalid_input", "title and category_slug are required")
	}
	title := strings.TrimSpace(*in.Title)
	if title == "" || len([]rune(title)) > 300 {
		return writeErr(c, fiber.StatusBadRequest, "invalid_title", "Title must be 1-300 characters")
	}
	ctx := c.Context()
	categoryID, err := s.resolveCategory(ctx, strings.ToLower(strings.TrimSpace(*in.CategorySlug)))
	if err != nil {
		return writeErr(c, fiber.StatusBadRequest, "invalid_category", "Unknown category")
	}
	blocks := in.BlockJSON
	if len(blocks) == 0 {
		blocks = json.RawMessage("[]")
	}
	plain, err := validateBlocks(blocks, canRawHTML(p))
	if errors.Is(err, errRawHTMLForbidden) {
		return writeErr(c, fiber.StatusForbidden, "raw_html_forbidden", "Raw HTML blocks are admin/official only")
	}
	if err != nil {
		return writeErr(c, fiber.StatusBadRequest, "invalid_blocks", err.Error())
	}
	var tags []tagInput
	if in.Tags != nil {
		tags, err = normalizeTags(*in.Tags)
		if err != nil {
			return writeErr(c, fiber.StatusBadRequest, "invalid_tags", err.Error())
		}
	}
	if in.FeaturedMediaID != nil && *in.FeaturedMediaID != "" {
		if err := s.validateFeaturedMedia(ctx, *in.FeaturedMediaID, p.ID); err != nil {
			return writeErr(c, fiber.StatusBadRequest, "invalid_featured_media", err.Error())
		}
	}
	slug := ""
	if in.Slug != nil && strings.TrimSpace(*in.Slug) != "" {
		slug = strings.ToLower(strings.TrimSpace(*in.Slug))
		if !slugRe.MatchString(slug) {
			return writeErr(c, fiber.StatusBadRequest, "invalid_slug", "Slug must be lowercase letters, digits, hyphens")
		}
		if s.slugTaken(ctx, slug, "") {
			return writeErr(c, fiber.StatusConflict, "slug_taken", "Slug is already used")
		}
	} else {
		base := slugifyTitle(title)
		if base == "" {
			base = randomSlug()
		}
		slug = uniqueSlug(base, func(cand string) bool { return s.slugTaken(ctx, cand, "") })
	}
	excerpt := ""
	if in.Excerpt != nil {
		excerpt = strings.TrimSpace(*in.Excerpt)
	}
	if excerpt == "" {
		excerpt = excerptFrom(plain)
	}

	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return internalErr(c)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	var postID string
	err = tx.QueryRow(ctx, `
		insert into posts (author_id, category_id, title, slug, status, block_json,
		  plain_text, excerpt, featured_media_id, is_ai_generated)
		values ($1::uuid, $2::uuid, $3, $4, 'draft', $5, $6, $7, nullif($8,'')::uuid, $9)
		returning id::text`,
		p.ID, categoryID, title, slug, blocks, plain, excerpt,
		strVal(in.FeaturedMediaID), p.IsOfficial).Scan(&postID)
	if err != nil {
		return internalErr(c)
	}
	if err := SetPostTags(ctx, tx, postID, tags); err != nil {
		return internalErr(c)
	}
	if err := tx.Commit(ctx); err != nil {
		return internalErr(c)
	}
	post, err := s.postByID(ctx, postID)
	if err != nil {
		return internalErr(c)
	}
	return c.Status(fiber.StatusCreated).JSON(fiber.Map{"post": post})
}

func strVal(s *string) string {
	if s == nil {
		return ""
	}
	return *s
}

func (s *Service) postByID(ctx context.Context, id string) (*postItem, error) {
	return scanPost(s.pool.QueryRow(ctx, postSelect+`where p.id = $1::uuid and p.deleted_at is null`, id))
}

// ownPost loads a post the principal may manage (author or admin). Others
// get 404 so draft existence never leaks.
func (s *Service) ownPost(c fiber.Ctx) (*postItem, *auth.Principal, bool) {
	p := auth.PrincipalFrom(c)
	post, err := s.postByID(c.Context(), c.Params("id"))
	if err != nil || (post.authorID != p.ID && p.Role != "admin") {
		_ = notFound(c)
		return nil, p, false
	}
	return post, p, true
}

func (s *Service) myPosts(c fiber.Ctx) error {
	p := auth.PrincipalFrom(c)
	status := c.Query("status")
	query := postSelect + `where p.author_id = $1::uuid and p.deleted_at is null`
	args := []any{p.ID}
	if status != "" {
		switch status {
		case "draft", "pending", "published", "rejected", "hidden":
			args = append(args, status)
			query += " and p.status = $2"
		default:
			return writeErr(c, fiber.StatusBadRequest, "invalid_status", "Unknown status")
		}
	}
	query += " order by p.updated_at desc limit 100"
	rows, err := s.pool.Query(c.Context(), query, args...)
	if err != nil {
		return internalErr(c)
	}
	defer rows.Close()
	items := []postItem{}
	for rows.Next() {
		post, err := scanPost(rows)
		if err != nil {
			return internalErr(c)
		}
		items = append(items, post.listView())
	}
	if rows.Err() != nil {
		return internalErr(c)
	}
	return c.JSON(fiber.Map{"posts": items})
}

func (s *Service) myPost(c fiber.Ctx) error {
	post, _, ok := s.ownPost(c)
	if !ok {
		return nil
	}
	return c.JSON(fiber.Map{"post": post})
}

func (s *Service) updatePost(c fiber.Ctx) error {
	post, p, ok := s.ownPost(c)
	if !ok {
		return nil
	}
	var in postInput
	if !bindJSON(c, &in) {
		return writeErr(c, fiber.StatusBadRequest, "invalid_input", "Invalid JSON")
	}
	ctx := c.Context()
	title, categoryID, slug, excerpt := post.Title, post.categoryID, post.Slug, post.Excerpt
	blocks, plain := post.BlockJSON, post.plainText
	featured := strVal(post.FeaturedMediaID)
	major := false

	if in.Title != nil {
		title = strings.TrimSpace(*in.Title)
		if title == "" || len([]rune(title)) > 300 {
			return writeErr(c, fiber.StatusBadRequest, "invalid_title", "Title must be 1-300 characters")
		}
		if title != post.Title {
			major = true
		}
	}
	if in.CategorySlug != nil {
		id, err := s.resolveCategory(ctx, strings.ToLower(strings.TrimSpace(*in.CategorySlug)))
		if err != nil {
			return writeErr(c, fiber.StatusBadRequest, "invalid_category", "Unknown category")
		}
		categoryID = id
	}
	if len(in.BlockJSON) > 0 {
		var err error
		plain, err = validateBlocks(in.BlockJSON, canRawHTML(p))
		if errors.Is(err, errRawHTMLForbidden) {
			return writeErr(c, fiber.StatusForbidden, "raw_html_forbidden", "Raw HTML blocks are admin/official only")
		}
		if err != nil {
			return writeErr(c, fiber.StatusBadRequest, "invalid_blocks", err.Error())
		}
		if string(in.BlockJSON) != string(post.BlockJSON) {
			major = true
		}
		blocks = in.BlockJSON
	}
	if in.Excerpt != nil {
		excerpt = strings.TrimSpace(*in.Excerpt)
	}
	if in.FeaturedMediaID != nil {
		featured = strings.TrimSpace(*in.FeaturedMediaID)
		if featured != "" {
			if err := s.validateFeaturedMedia(ctx, featured, post.authorID); err != nil {
				return writeErr(c, fiber.StatusBadRequest, "invalid_featured_media", err.Error())
			}
		}
	}
	slugChanged := false
	if in.Slug != nil && strings.TrimSpace(*in.Slug) != "" {
		newSlug := strings.ToLower(strings.TrimSpace(*in.Slug))
		if !slugRe.MatchString(newSlug) {
			return writeErr(c, fiber.StatusBadRequest, "invalid_slug", "Slug must be lowercase letters, digits, hyphens")
		}
		if newSlug != post.Slug {
			if s.slugTaken(ctx, newSlug, post.ID) {
				return writeErr(c, fiber.StatusConflict, "slug_taken", "Slug is already used")
			}
			slug, slugChanged = newSlug, true
		}
	}
	var tags []tagInput
	tagsSet := false
	if in.Tags != nil {
		var err error
		tags, err = normalizeTags(*in.Tags)
		if err != nil {
			return writeErr(c, fiber.StatusBadRequest, "invalid_tags", err.Error())
		}
		tagsSet = true
	}

	// Major edit of a published post by a non-trusted author returns it to
	// review (REQUIREMENT §4.2 DEFAULT). Trusted/admin/official stay live.
	status := post.Status
	if status == "published" && major && p.TrustLevel != "trusted" && p.Role == "user" && !p.IsOfficial {
		status = "pending"
	}

	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return internalErr(c)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	// Revision of the previous version, every update.
	if _, err := tx.Exec(ctx, `
		insert into post_revisions (post_id, editor_id, title, block_json, plain_text, rendered_html, excerpt)
		values ($1::uuid, $2::uuid, $3, $4, $5, $6, $7)`,
		post.ID, p.ID, post.Title, post.BlockJSON, post.plainText, post.RenderedHTML, post.Excerpt); err != nil {
		return internalErr(c)
	}
	if slugChanged && post.PublishedAt != nil {
		if _, err := tx.Exec(ctx, `
			insert into post_slug_redirects (post_id, old_slug) values ($1::uuid, $2)
			on conflict (old_slug) do nothing`, post.ID, post.Slug); err != nil {
			return internalErr(c)
		}
	}
	if _, err := tx.Exec(ctx, `
		update posts set title=$2, category_id=$3::uuid, slug=$4, block_json=$5,
		  plain_text=$6, excerpt=$7, featured_media_id=nullif($8,'')::uuid,
		  status=$9, updated_at=now()
		where id=$1::uuid`,
		post.ID, title, categoryID, slug, blocks, plain, excerpt, featured, status); err != nil {
		return internalErr(c)
	}
	if tagsSet {
		if err := SetPostTags(ctx, tx, post.ID, tags); err != nil {
			return internalErr(c)
		}
	}
	if err := tx.Commit(ctx); err != nil {
		return internalErr(c)
	}
	updated, err := s.postByID(ctx, post.ID)
	if err != nil {
		return internalErr(c)
	}
	return c.JSON(fiber.Map{"post": updated})
}

func (s *Service) submitPost(c fiber.Ctx) error {
	post, p, ok := s.ownPost(c)
	if !ok {
		return nil
	}
	if !p.EmailVerified {
		return writeErr(c, fiber.StatusForbidden, "email_not_verified", "Verify your email before posting")
	}
	if post.Status != "draft" && post.Status != "rejected" {
		return writeErr(c, fiber.StatusConflict, "invalid_state", "Only draft or rejected posts can be submitted")
	}
	if strings.TrimSpace(post.Title) == "" || len(post.BlockJSON) == 0 || string(post.BlockJSON) == "[]" {
		return writeErr(c, fiber.StatusBadRequest, "incomplete_post", "Title and content are required")
	}
	ctx := c.Context()
	// Duplicate title among own pending/published posts.
	var dup bool
	err := s.pool.QueryRow(ctx, `
		select exists(select 1 from posts where author_id=$1::uuid and id<>$2::uuid
		  and lower(title)=lower($3) and status in ('pending','published') and deleted_at is null)`,
		post.authorID, post.ID, post.Title).Scan(&dup)
	if err != nil {
		return internalErr(c)
	}
	if dup {
		return writeErr(c, fiber.StatusConflict, "duplicate_title", "You already have a post with this title")
	}
	direct := p.TrustLevel == "trusted" || p.Role != "user" || p.IsOfficial
	if !direct {
		limit := s.settingInt(ctx, "new_user_daily_post_limit", 2)
		var today int
		// Submissions today (UTC day). No submitted_at column exists; a post
		// in pending/published/rejected/hidden whose updated_at is today
		// approximates today's submissions (documented).
		err := s.pool.QueryRow(ctx, `
			select count(*) from posts where author_id=$1::uuid
			  and status in ('pending','published','rejected','hidden')
			  and deleted_at is null
			  and updated_at >= date_trunc('day', now() at time zone 'utc') at time zone 'utc'`,
			post.authorID).Scan(&today)
		if err != nil {
			return internalErr(c)
		}
		if today >= limit {
			return writeErr(c, fiber.StatusTooManyRequests, "daily_post_limit", "Daily post limit reached")
		}
	}
	if direct {
		if _, err := s.pool.Exec(ctx, `
			update posts set status='published', published_at=coalesce(published_at, now()),
			  rejection_reason=null, updated_at=now() where id=$1::uuid`, post.ID); err != nil {
			return internalErr(c)
		}
		_, _ = s.pool.Exec(ctx,
			`update profiles set approved_post_count = approved_post_count + 1 where user_id=$1::uuid`, post.authorID)
	} else {
		if _, err := s.pool.Exec(ctx, `
			update posts set status='pending', rejection_reason=null, updated_at=now()
			where id=$1::uuid`, post.ID); err != nil {
			return internalErr(c)
		}
	}
	updated, err := s.postByID(ctx, post.ID)
	if err != nil {
		return internalErr(c)
	}
	return c.JSON(fiber.Map{"post": updated})
}

func (s *Service) unpublishPost(c fiber.Ctx) error {
	post, _, ok := s.ownPost(c)
	if !ok {
		return nil
	}
	if post.Status != "published" {
		return writeErr(c, fiber.StatusConflict, "invalid_state", "Only published posts can be unpublished")
	}
	if _, err := s.pool.Exec(c.Context(),
		`update posts set status='draft', updated_at=now() where id=$1::uuid`, post.ID); err != nil {
		return internalErr(c)
	}
	updated, err := s.postByID(c.Context(), post.ID)
	if err != nil {
		return internalErr(c)
	}
	return c.JSON(fiber.Map{"post": updated})
}

func (s *Service) deletePost(c fiber.Ctx) error {
	post, _, ok := s.ownPost(c)
	if !ok {
		return nil
	}
	if _, err := s.pool.Exec(c.Context(),
		`update posts set deleted_at=now(), updated_at=now() where id=$1::uuid`, post.ID); err != nil {
		return internalErr(c)
	}
	return c.JSON(fiber.Map{"status": "deleted"})
}

// --- moderation-lite ---

func (s *Service) pendingQueue(c fiber.Ctx) error {
	rows, err := s.pool.Query(c.Context(),
		postSelect+`where p.status='pending' and p.deleted_at is null order by p.created_at asc limit 100`)
	if err != nil {
		return internalErr(c)
	}
	defer rows.Close()
	items := []postItem{}
	for rows.Next() {
		post, err := scanPost(rows)
		if err != nil {
			return internalErr(c)
		}
		items = append(items, post.listView())
	}
	if rows.Err() != nil {
		return internalErr(c)
	}
	return c.JSON(fiber.Map{"posts": items})
}

func (s *Service) moderationPost(c fiber.Ctx) (*postItem, bool) {
	post, err := s.postByID(c.Context(), c.Params("id"))
	if err != nil {
		_ = notFound(c)
		return nil, false
	}
	return post, true
}

func (s *Service) approvePost(c fiber.Ctx) error {
	post, ok := s.moderationPost(c)
	if !ok {
		return nil
	}
	if post.Status != "pending" {
		return writeErr(c, fiber.StatusConflict, "invalid_state", "Only pending posts can be approved")
	}
	ctx := c.Context()
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return internalErr(c)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	if _, err := tx.Exec(ctx, `
		update posts set status='published', published_at=coalesce(published_at, now()),
		  rejection_reason=null, updated_at=now() where id=$1::uuid`, post.ID); err != nil {
		return internalErr(c)
	}
	if _, err := tx.Exec(ctx,
		`update profiles set approved_post_count = approved_post_count + 1 where user_id=$1::uuid`,
		post.authorID); err != nil {
		return internalErr(c)
	}
	if err := tx.Commit(ctx); err != nil {
		return internalErr(c)
	}
	notify.Notify(ctx, s.pool, post.authorID, auth.PrincipalFrom(c).ID,
		"post_approved", &post.ID, nil, map[string]any{"title": post.Title, "slug": post.Slug})
	email.Enqueue(ctx, s.pool, post.authorID, "post_approved",
		map[string]any{"title": post.Title, "slug": post.Slug})
	s.maybeAutoTrust(ctx, post.authorID)
	updated, err := s.postByID(ctx, post.ID)
	if err != nil {
		return internalErr(c)
	}
	return c.JSON(fiber.Map{"post": updated})
}

// maybeAutoTrust promotes to trusted when settings thresholds are met and
// the author has no rejected/hidden posts (REQUIREMENT §4.2 DEFAULT).
func (s *Service) maybeAutoTrust(ctx context.Context, authorID string) {
	minApproved := s.settingInt(ctx, "trusted_min_approved_posts", 5)
	minAgeDays := s.settingInt(ctx, "trusted_min_account_age_days", 7)
	var approved int
	var createdAt time.Time
	var trust string
	err := s.pool.QueryRow(ctx, `
		select p.approved_post_count, p.trust_level, u.created_at
		from profiles p join users u on u.id = p.user_id where p.user_id=$1::uuid`,
		authorID).Scan(&approved, &trust, &createdAt)
	if err != nil || trust == "trusted" || approved < minApproved {
		return
	}
	if s.now().Sub(createdAt) < time.Duration(minAgeDays)*24*time.Hour {
		return
	}
	var violations int
	err = s.pool.QueryRow(ctx, `
		select count(*) from posts where author_id=$1::uuid
		  and status in ('rejected','hidden') and deleted_at is null`, authorID).Scan(&violations)
	if err != nil || violations > 0 {
		return
	}
	_, _ = s.pool.Exec(ctx,
		`update profiles set trust_level='trusted' where user_id=$1::uuid`, authorID)
}

func (s *Service) rejectPost(c fiber.Ctx) error {
	post, ok := s.moderationPost(c)
	if !ok {
		return nil
	}
	var in struct {
		Reason string `json:"reason"`
	}
	_ = bindJSON(c, &in)
	reason := strings.TrimSpace(in.Reason)
	if reason == "" {
		return writeErr(c, fiber.StatusBadRequest, "reason_required", "Rejection reason is required")
	}
	if post.Status != "pending" {
		return writeErr(c, fiber.StatusConflict, "invalid_state", "Only pending posts can be rejected")
	}
	if _, err := s.pool.Exec(c.Context(), `
		update posts set status='rejected', rejection_reason=$2, updated_at=now()
		where id=$1::uuid`, post.ID, reason); err != nil {
		return internalErr(c)
	}
	notify.Notify(c.Context(), s.pool, post.authorID, auth.PrincipalFrom(c).ID,
		"post_rejected", &post.ID, nil,
		map[string]any{"title": post.Title, "slug": post.Slug, "reason": reason})
	email.Enqueue(c.Context(), s.pool, post.authorID, "post_rejected",
		map[string]any{"title": post.Title, "slug": post.Slug, "reason": reason})
	updated, err := s.postByID(c.Context(), post.ID)
	if err != nil {
		return internalErr(c)
	}
	return c.JSON(fiber.Map{"post": updated})
}

func (s *Service) hidePost(c fiber.Ctx) error {
	post, ok := s.moderationPost(c)
	if !ok {
		return nil
	}
	if post.Status != "published" && post.Status != "pending" {
		return writeErr(c, fiber.StatusConflict, "invalid_state", "Only published or pending posts can be hidden")
	}
	if _, err := s.pool.Exec(c.Context(),
		`update posts set status='hidden', updated_at=now() where id=$1::uuid`, post.ID); err != nil {
		return internalErr(c)
	}
	updated, err := s.postByID(c.Context(), post.ID)
	if err != nil {
		return internalErr(c)
	}
	return c.JSON(fiber.Map{"post": updated})
}

func (s *Service) unhidePost(c fiber.Ctx) error {
	post, ok := s.moderationPost(c)
	if !ok {
		return nil
	}
	if post.Status != "hidden" {
		return writeErr(c, fiber.StatusConflict, "invalid_state", "Only hidden posts can be unhidden")
	}
	if _, err := s.pool.Exec(c.Context(), `
		update posts set status='published', published_at=coalesce(published_at, now()), updated_at=now()
		where id=$1::uuid`, post.ID); err != nil {
		return internalErr(c)
	}
	updated, err := s.postByID(c.Context(), post.ID)
	if err != nil {
		return internalErr(c)
	}
	return c.JSON(fiber.Map{"post": updated})
}

func (s *Service) featurePost(c fiber.Ctx) error {
	post, ok := s.moderationPost(c)
	if !ok {
		return nil
	}
	var in struct {
		Featured bool `json:"featured"`
	}
	if !bindJSON(c, &in) {
		return writeErr(c, fiber.StatusBadRequest, "invalid_input", "Invalid JSON")
	}
	// Featured is staff-only (moderator/admin route gate); authors cannot
	// set is_featured through create/update/internal payloads. The audit
	// row commits in the same tx as the flag change.
	ctx := c.Context()
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return internalErr(c)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	if _, err := tx.Exec(ctx,
		`update posts set is_featured=$2, updated_at=now() where id=$1::uuid`, post.ID, in.Featured); err != nil {
		return internalErr(c)
	}
	action := "post.unfeatured"
	if in.Featured {
		action = "post.featured"
	}
	meta, _ := json.Marshal(map[string]any{"featured": in.Featured, "slug": post.Slug})
	if _, err := tx.Exec(ctx, `
		insert into audit_log (actor_id, action, entity_type, entity_id, metadata)
		values ($1::uuid, $2, 'post', $3, $4::jsonb)`,
		auth.PrincipalFrom(c).ID, action, post.ID, string(meta)); err != nil {
		return internalErr(c)
	}
	if err := tx.Commit(ctx); err != nil {
		return internalErr(c)
	}
	updated, err := s.postByID(ctx, post.ID)
	if err != nil {
		return internalErr(c)
	}
	return c.JSON(fiber.Map{"post": updated})
}
