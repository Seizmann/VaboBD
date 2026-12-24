// Package internalapi is the backend internal API for the MCP server
// (REQUIREMENT.md §12, roadmap step 15). Authenticated by a shared service
// token (INTERNAL_API_TOKEN), never by browser session; acts as the
// official AI account. It exposes only what MCP may do: publish AI posts,
// upload images through the media pipeline, and read stats. Wallet,
// payouts, rates, bans and deleting others' posts are unreachable here.
package internalapi

import (
	"context"
	"crypto/subtle"
	"encoding/json"
	"errors"
	"strings"
	"time"

	"github.com/gofiber/fiber/v3"
	"github.com/gofiber/fiber/v3/middleware/requestid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/Seizmann/VaboBD/apps/main-backend/internal/auth"
	"github.com/Seizmann/VaboBD/apps/main-backend/internal/media"
	"github.com/Seizmann/VaboBD/apps/main-backend/internal/posts"
)

type Service struct {
	pool         *pgxpool.Pool
	token        string
	officialUser string
	media        *media.Service
	now          func() time.Time
	dhaka        *time.Location
}

func NewService(pool *pgxpool.Pool, token, officialUsername string, mediaSvc *media.Service) *Service {
	loc, err := time.LoadLocation("Asia/Dhaka")
	if err != nil {
		loc = time.UTC
	}
	return &Service{pool: pool, token: token, officialUser: officialUsername,
		media: mediaSvc, now: time.Now, dhaka: loc}
}

func (s *Service) Register(app *fiber.App) {
	g := app.Group("/api/v1/internal", s.requireToken)
	g.Post("/posts", s.publishPost)
	g.Post("/media", s.uploadMedia)
	g.Get("/stats", s.stats)
}

func writeErr(c fiber.Ctx, status int, code, message string) error {
	return c.Status(status).JSON(fiber.Map{"error": fiber.Map{
		"code": code, "message": message, "request_id": requestid.FromContext(c),
	}})
}

func internalErr(c fiber.Ctx) error {
	return writeErr(c, fiber.StatusInternalServerError, "internal_error", "Internal server error")
}

// requireToken: absent server token = internal API disabled (503); wrong
// or missing bearer token = 401. Constant-time comparison.
func (s *Service) requireToken(c fiber.Ctx) error {
	if s.token == "" {
		return writeErr(c, fiber.StatusServiceUnavailable, "internal_disabled",
			"Internal API is not configured")
	}
	got := strings.TrimSpace(strings.TrimPrefix(c.Get(fiber.HeaderAuthorization), "Bearer "))
	if got == "" || subtle.ConstantTimeCompare([]byte(got), []byte(s.token)) != 1 {
		return writeErr(c, fiber.StatusUnauthorized, "unauthorized", "Invalid internal token")
	}
	return c.Next()
}

// official resolves the official AI account principal.
func (s *Service) official(ctx context.Context) (*auth.Principal, error) {
	var p auth.Principal
	var verified bool
	err := s.pool.QueryRow(ctx, `
		select u.id::text, u.email, u.email_verified_at is not null, u.role, u.status,
		       pr.username, pr.display_name, pr.trust_level, pr.trainer_status, u.is_official
		from users u join profiles pr on pr.user_id = u.id
		where u.is_official and ($1 = '' or pr.username = $1)
		order by u.created_at limit 1`, s.officialUser).Scan(
		&p.ID, &p.Email, &verified, &p.Role, &p.Status, &p.Username,
		&p.DisplayName, &p.TrustLevel, &p.TrainerStatus, &p.IsOfficial)
	if err != nil {
		return nil, err
	}
	p.EmailVerified = verified
	return &p, nil
}

func (s *Service) settingBool(ctx context.Context, key string, fallback bool) bool {
	var v bool
	if err := s.pool.QueryRow(ctx,
		`select (value)::boolean from settings where key = $1`, key).Scan(&v); err != nil {
		return fallback
	}
	return v
}

func (s *Service) settingInt(ctx context.Context, key string, fallback int) int {
	var v int
	if err := s.pool.QueryRow(ctx,
		`select (value)::int from settings where key = $1`, key).Scan(&v); err != nil || v < 0 {
		return fallback
	}
	return v
}

type publishInput struct {
	Title           string          `json:"title"`
	Slug            string          `json:"slug"`
	CategorySlug    string          `json:"category_slug"`
	Tags            []string        `json:"tags"`
	Excerpt         string          `json:"excerpt"`
	FeaturedMediaID string          `json:"featured_media_id"`
	BlockJSON       json.RawMessage `json:"block_json"`
}

// publishPost creates and directly publishes an AI post (owner decision
// §12) after safeguards: emergency switch, daily limit (Asia/Dhaka day),
// duplicate title, valid category, featured image present.
func (s *Service) publishPost(c fiber.Ctx) error {
	ctx := c.Context()
	if !s.settingBool(ctx, "mcp_publishing_enabled", true) {
		return writeErr(c, fiber.StatusForbidden, "ai_publishing_disabled",
			"AI publishing is disabled by the admin emergency switch")
	}
	official, err := s.official(ctx)
	if errors.Is(err, pgx.ErrNoRows) {
		return writeErr(c, fiber.StatusServiceUnavailable, "official_account_missing",
			"No official AI account is configured")
	} else if err != nil {
		return internalErr(c)
	}
	if official.Status != "active" || !official.EmailVerified {
		return writeErr(c, fiber.StatusServiceUnavailable, "official_account_inactive",
			"Official AI account is not active and verified")
	}
	var in publishInput
	if err := json.Unmarshal(c.Body(), &in); err != nil {
		return writeErr(c, fiber.StatusBadRequest, "invalid_input", "Invalid JSON body")
	}
	title := strings.TrimSpace(in.Title)
	if title == "" || len([]rune(title)) > 300 {
		return writeErr(c, fiber.StatusBadRequest, "invalid_title", "Title must be 1-300 characters")
	}
	if strings.TrimSpace(in.CategorySlug) == "" {
		return writeErr(c, fiber.StatusBadRequest, "invalid_category", "category_slug is required")
	}
	if strings.TrimSpace(in.FeaturedMediaID) == "" {
		return writeErr(c, fiber.StatusBadRequest, "featured_image_required",
			"AI posts require a featured image (upload one first)")
	}
	plain, err := posts.ValidateBlocks(in.BlockJSON, true)
	if err != nil || strings.TrimSpace(plain) == "" {
		msg := "block_json must contain readable content"
		if err != nil {
			msg = err.Error()
		}
		return writeErr(c, fiber.StatusBadRequest, "invalid_blocks", msg)
	}
	tags, err := posts.NormalizeTags(in.Tags)
	if err != nil {
		return writeErr(c, fiber.StatusBadRequest, "invalid_tags", err.Error())
	}
	var categoryID string
	err = s.pool.QueryRow(ctx,
		`select id::text from categories where slug = $1 and is_active`,
		strings.ToLower(strings.TrimSpace(in.CategorySlug))).Scan(&categoryID)
	if err != nil {
		return writeErr(c, fiber.StatusBadRequest, "invalid_category", "Unknown category")
	}
	// Featured media must belong to the official account.
	var mediaOK bool
	err = s.pool.QueryRow(ctx, `select exists(select 1 from media
		where id = $1::uuid and uploader_id = $2::uuid)`,
		in.FeaturedMediaID, official.ID).Scan(&mediaOK)
	if err != nil || !mediaOK {
		return writeErr(c, fiber.StatusBadRequest, "invalid_featured_media",
			"Featured media not found for the official account")
	}
	// Duplicate title among published/pending posts (any author).
	var dup bool
	err = s.pool.QueryRow(ctx, `select exists(select 1 from posts
		where lower(title) = lower($1) and status in ('pending','published')
		  and deleted_at is null)`, title).Scan(&dup)
	if err != nil {
		return internalErr(c)
	}
	if dup {
		return writeErr(c, fiber.StatusConflict, "duplicate_title",
			"A post with this title already exists")
	}
	// Daily limit, Asia/Dhaka day, counted inside the insert transaction
	// with an advisory lock so concurrent publishes cannot overshoot.
	limit := s.settingInt(ctx, "ai_daily_post_limit", 3)
	slug := strings.ToLower(strings.TrimSpace(in.Slug))
	if slug != "" && !posts.ValidSlug(slug) {
		return writeErr(c, fiber.StatusBadRequest, "invalid_slug",
			"Slug must be lowercase letters, digits, hyphens")
	}
	if slug == "" {
		base := posts.SlugifyTitle(title)
		if base == "" {
			base = posts.RandomSlug()
		}
		slug = posts.UniqueSlug(base, func(cand string) bool {
			var taken bool
			err := s.pool.QueryRow(ctx, `select exists(select 1 from posts where slug = $1)
				or exists(select 1 from post_slug_redirects where old_slug = $1)`, cand).Scan(&taken)
			return err != nil || taken
		})
	}
	excerpt := strings.TrimSpace(in.Excerpt)
	if excerpt == "" {
		excerpt = posts.ExcerptFrom(plain)
	}
	dayStart := time.Date(s.now().In(s.dhaka).Year(), s.now().In(s.dhaka).Month(),
		s.now().In(s.dhaka).Day(), 0, 0, 0, 0, s.dhaka)

	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return internalErr(c)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	if _, err := tx.Exec(ctx, `select pg_advisory_xact_lock(hashtext('vabobd-ai-publish'))`); err != nil {
		return internalErr(c)
	}
	var today int
	err = tx.QueryRow(ctx, `select count(*) from posts
		where author_id = $1::uuid and is_ai_generated
		  and status in ('published','pending','hidden') and deleted_at is null
		  and published_at >= $2`, official.ID, dayStart).Scan(&today)
	if err != nil {
		return internalErr(c)
	}
	if today >= limit {
		return writeErr(c, fiber.StatusTooManyRequests, "ai_daily_limit",
			"Daily AI post limit reached")
	}
	var postID string
	err = tx.QueryRow(ctx, `
		insert into posts (author_id, category_id, title, slug, status, block_json,
		  plain_text, excerpt, featured_media_id, is_ai_generated, published_at)
		values ($1::uuid, $2::uuid, $3, $4, 'published', $5, $6, $7, $8::uuid, true, now())
		returning id::text`,
		official.ID, categoryID, title, slug, in.BlockJSON, plain, excerpt,
		in.FeaturedMediaID).Scan(&postID)
	if err != nil {
		if strings.Contains(err.Error(), "duplicate key") {
			return writeErr(c, fiber.StatusConflict, "slug_taken", "Slug is already used")
		}
		return internalErr(c)
	}
	if err := posts.SetPostTags(ctx, tx, postID, tags); err != nil {
		return internalErr(c)
	}
	meta, _ := json.Marshal(map[string]any{"slug": slug, "title": title, "via": "mcp"})
	if _, err := tx.Exec(ctx, `
		insert into audit_log (actor_id, action, entity_type, entity_id, metadata)
		values ($1::uuid, 'ai_post_published', 'post', $2, $3::jsonb)`,
		official.ID, postID, string(meta)); err != nil {
		return internalErr(c)
	}
	if _, err := tx.Exec(ctx,
		`update profiles set approved_post_count = approved_post_count + 1 where user_id = $1::uuid`,
		official.ID); err != nil {
		return internalErr(c)
	}
	if err := tx.Commit(ctx); err != nil {
		return internalErr(c)
	}
	return c.Status(fiber.StatusCreated).JSON(fiber.Map{"post": fiber.Map{
		"id": postID, "slug": slug, "title": title, "status": "published",
		"is_ai_generated": true, "url": "https://vabobd.top/post/" + slug,
		"ai_posts_today": today + 1, "ai_daily_limit": limit,
	}})
}

// uploadMedia runs the normal media pipeline as the official account.
func (s *Service) uploadMedia(c fiber.Ctx) error {
	ctx := c.Context()
	if !s.settingBool(ctx, "mcp_publishing_enabled", true) {
		return writeErr(c, fiber.StatusForbidden, "ai_publishing_disabled",
			"AI publishing is disabled by the admin emergency switch")
	}
	official, err := s.official(ctx)
	if errors.Is(err, pgx.ErrNoRows) {
		return writeErr(c, fiber.StatusServiceUnavailable, "official_account_missing",
			"No official AI account is configured")
	} else if err != nil {
		return internalErr(c)
	}
	auth.SetPrincipal(c, official)
	if err := s.media.Upload(c); err != nil {
		return err
	}
	if c.Response().StatusCode() < 300 {
		meta, _ := json.Marshal(map[string]any{"via": "mcp"})
		_, _ = s.pool.Exec(ctx, `
			insert into audit_log (actor_id, action, entity_type, entity_id, metadata)
			values ($1::uuid, 'ai_media_uploaded', 'media', '', $2::jsonb)`,
			official.ID, string(meta))
	}
	return nil
}

func (s *Service) stats(c fiber.Ctx) error {
	ctx := c.Context()
	var published, aiPublished, aiToday int
	var totalViews int64
	err := s.pool.QueryRow(ctx, `
		select count(*) filter (where status = 'published' and deleted_at is null),
		       count(*) filter (where status = 'published' and is_ai_generated and deleted_at is null),
		       coalesce(sum(view_count) filter (where status = 'published' and deleted_at is null), 0)
		from posts`).Scan(&published, &aiPublished, &totalViews)
	if err != nil {
		return internalErr(c)
	}
	dayStart := time.Date(s.now().In(s.dhaka).Year(), s.now().In(s.dhaka).Month(),
		s.now().In(s.dhaka).Day(), 0, 0, 0, 0, s.dhaka)
	_ = s.pool.QueryRow(ctx, `select count(*) from posts
		where is_ai_generated and status in ('published','pending','hidden')
		  and deleted_at is null and published_at >= $1`, dayStart).Scan(&aiToday)
	return c.JSON(fiber.Map{
		"published_posts": published, "ai_published_posts": aiPublished,
		"total_views": totalViews, "ai_posts_today": aiToday,
		"ai_daily_limit":        s.settingInt(ctx, "ai_daily_post_limit", 3),
		"ai_publishing_enabled": s.settingBool(ctx, "mcp_publishing_enabled", true),
	})
}
