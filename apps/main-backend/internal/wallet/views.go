package wallet

import (
	"errors"
	"strings"

	"github.com/gofiber/fiber/v3"
	"github.com/jackc/pgx/v5"

	"github.com/Seizmann/VaboBD/apps/main-backend/internal/auth"
)

// viewDecision is the pure valid-view rule (§9.3), split out for unit
// tests. Public counting is separate and lighter: every non-bot reader
// counts once per post per Dhaka day, including author/staff.
type viewDecision struct {
	ActiveSeconds    int64
	Scrolled         bool
	ValidViewSeconds int64
	IsAuthor         bool
	IsStaff          bool
	IsBot            bool
	PostPublished    bool
	AuthorIsTrainer  bool
}

func (d viewDecision) valid() bool {
	return d.PostPublished && d.AuthorIsTrainer &&
		!d.IsAuthor && !d.IsStaff && !d.IsBot &&
		d.Scrolled && d.ActiveSeconds >= d.ValidViewSeconds
}

type viewRequest struct {
	ActiveSeconds int64  `json:"active_seconds"`
	Scrolled      bool   `json:"scrolled"`
	AnonymousID   string `json:"anonymous_id"`
}

type viewResponse struct {
	Counted   bool  `json:"counted"`
	Valid     bool  `json:"valid"`
	ViewCount int64 `json:"view_count"`
}

// recordView handles POST /api/v1/posts/:slug/view (optional auth).
//
// One post_earning_views row per reader/post/Dhaka-day is both the
// public-count dedupe and the earning qualification record: the light
// ping on load inserts it (counted=true, post_views_daily +1,
// posts.view_count +1); the later valid ping updates the same row
// (active_seconds keeps the max, is_valid once true stays true).
// Bots get no row and no count. Unpublished posts 404 like public reads.
func (s *Service) recordView(c fiber.Ctx) error {
	slug := c.Params("slug")
	var in viewRequest
	if len(c.Body()) > 0 && !bindJSON(c, &in) {
		return writeErr(c, fiber.StatusBadRequest, "invalid_input", "Invalid JSON body")
	}
	if in.ActiveSeconds < 0 {
		return writeErr(c, fiber.StatusBadRequest, "invalid_input", "active_seconds must not be negative")
	}
	if in.ActiveSeconds > 86400 {
		in.ActiveSeconds = 86400
	}
	in.AnonymousID = strings.TrimSpace(in.AnonymousID)
	if len(in.AnonymousID) > 128 {
		return writeErr(c, fiber.StatusBadRequest, "invalid_input", "anonymous_id is too long")
	}
	if !s.limiter.allow(s.ipHash(c.IP())) {
		return writeErr(c, fiber.StatusTooManyRequests, "rate_limited", "Too many view pings")
	}

	ctx := c.Context()
	var postID, authorID, status, trainerStatus string
	var viewCount int64
	err := s.pool.QueryRow(ctx, `
		select p.id::text, p.author_id::text, p.status, p.view_count,
		       coalesce(pr.trainer_status, 'none')
		from posts p
		left join profiles pr on pr.user_id = p.author_id
		where p.slug = $1 and p.deleted_at is null`, slug).
		Scan(&postID, &authorID, &status, &viewCount, &trainerStatus)
	if errors.Is(err, pgx.ErrNoRows) || status != "published" {
		return notFound(c)
	}
	if err != nil {
		return internalErr(c)
	}

	ua := c.Get(fiber.HeaderUserAgent)
	if botUA(ua) {
		return c.JSON(viewResponse{Counted: false, Valid: false, ViewCount: viewCount})
	}

	p := auth.PrincipalFrom(c)
	set := s.settings(ctx)
	decision := viewDecision{
		ActiveSeconds:    in.ActiveSeconds,
		Scrolled:         in.Scrolled,
		ValidViewSeconds: set.ValidViewSeconds,
		IsAuthor:         p != nil && p.ID == authorID,
		IsStaff:          p != nil && (p.Role == "admin" || p.Role == "moderator"),
		IsBot:            false,
		PostPublished:    true,
		AuthorIsTrainer:  trainerStatus == "approved",
	}
	reader := s.readerHash(p, in.AnonymousID, c.IP(), ua)
	day := dhakaDay(s.now())

	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return internalErr(c)
	}
	defer func() { _ = tx.Rollback(ctx) }()

	var inserted, isValid bool
	err = tx.QueryRow(ctx, `
		insert into post_earning_views (post_id, reader_hash, view_date, active_seconds, is_valid)
		values ($1::uuid, $2, $3::date, $4, $5)
		on conflict (post_id, reader_hash, view_date) do update
		set active_seconds = greatest(post_earning_views.active_seconds, excluded.active_seconds),
		    is_valid = post_earning_views.is_valid or excluded.is_valid,
		    updated_at = now()
		returning (xmax = 0), is_valid`,
		postID, reader, day, in.ActiveSeconds, decision.valid()).
		Scan(&inserted, &isValid)
	if err != nil {
		return internalErr(c)
	}
	if inserted {
		if _, err := tx.Exec(ctx, `
			insert into post_views_daily (post_id, view_date, views)
			values ($1::uuid, $2::date, 1)
			on conflict (post_id, view_date) do update
			set views = post_views_daily.views + 1, updated_at = now()`,
			postID, day); err != nil {
			return internalErr(c)
		}
		if err := tx.QueryRow(ctx, `
			update posts set view_count = view_count + 1, updated_at = now()
			where id = $1::uuid returning view_count`, postID).Scan(&viewCount); err != nil {
			return internalErr(c)
		}
	}
	if err := tx.Commit(ctx); err != nil {
		return internalErr(c)
	}
	return c.JSON(viewResponse{Counted: inserted, Valid: isValid, ViewCount: viewCount})
}
