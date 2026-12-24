// Package engagement implements roadmap step 9 (REQUIREMENT §6.4, §4):
// comments (one reply level), post likes, bookmarks, follows, public
// profiles, notifications, and reports. Authorization lives here in Go;
// suspended/banned sessions are already rejected by auth.RequireAuth.
package engagement

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"log/slog"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/gofiber/fiber/v3"
	"github.com/gofiber/fiber/v3/middleware/requestid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/Seizmann/VaboBD/apps/main-backend/internal/auth"
	"github.com/Seizmann/VaboBD/apps/main-backend/internal/notify"
)

type Service struct {
	pool    *pgxpool.Pool
	auth    *auth.Service
	now     func() time.Time
	limiter *commentLimiter
}

func NewService(pool *pgxpool.Pool, authSvc *auth.Service) *Service {
	return &Service{pool: pool, auth: authSvc, now: time.Now, limiter: newCommentLimiter()}
}

// Register mounts engagement routes. CSRF Origin check covers all
// state-changing routes in the group.
func (s *Service) Register(app *fiber.App) {
	g := app.Group("/api/v1", s.auth.CSRFOriginCheck)

	g.Get("/posts/:slug/comments", s.listComments)
	g.Post("/posts/:slug/comments", s.auth.RequireAuth, s.createComment)
	g.Patch("/comments/:id", s.auth.RequireAuth, s.editComment)
	g.Delete("/comments/:id", s.auth.RequireAuth, s.deleteComment)

	g.Get("/posts/:slug/engagement", s.auth.OptionalAuth, s.postEngagement)
	g.Post("/posts/:slug/like", s.auth.RequireAuth, s.likePost)
	g.Delete("/posts/:slug/like", s.auth.RequireAuth, s.unlikePost)
	g.Post("/posts/:slug/bookmark", s.auth.RequireAuth, s.bookmarkPost)
	g.Delete("/posts/:slug/bookmark", s.auth.RequireAuth, s.unbookmarkPost)
	g.Get("/me/bookmarks", s.auth.RequireAuth, s.myBookmarks)

	g.Patch("/me/profile", s.auth.RequireAuth, s.updateMyProfile)
	g.Get("/users/:username", s.auth.OptionalAuth, s.publicProfile)
	g.Post("/users/:username/follow", s.auth.RequireAuth, s.followUser)
	g.Delete("/users/:username/follow", s.auth.RequireAuth, s.unfollowUser)

	g.Get("/me/notifications", s.auth.RequireAuth, s.myNotifications)
	g.Get("/me/notifications/unread-count", s.auth.RequireAuth, s.unreadCount)
	g.Post("/me/notifications/read", s.auth.RequireAuth, s.markNotificationsRead)

	g.Post("/reports", s.auth.RequireAuth, s.createReport)
	g.Get("/moderation/reports", s.auth.RequireAuth, s.requireModerator, s.listReports)
	g.Post("/moderation/reports/:id/resolve", s.auth.RequireAuth, s.requireModerator, s.resolveReport)
	g.Post("/moderation/comments/:id/hide", s.auth.RequireAuth, s.requireModerator, s.hideComment)
	g.Post("/moderation/comments/:id/unhide", s.auth.RequireAuth, s.requireModerator, s.unhideComment)
}

func (s *Service) requireModerator(c fiber.Ctx) error {
	p := auth.PrincipalFrom(c)
	if p == nil || (p.Role != "moderator" && p.Role != "admin") {
		return writeErr(c, fiber.StatusForbidden, "forbidden", "Moderator access required")
	}
	return c.Next()
}

// --- shared helpers (same envelope as auth/posts) ---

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

// requireVerified gates engagement writes to verified accounts (§4.1).
// Returns nil principal when the rejection response was already written.
func requireVerified(c fiber.Ctx) *auth.Principal {
	p := auth.PrincipalFrom(c)
	if p == nil {
		_ = writeErr(c, fiber.StatusUnauthorized, "unauthorized", "Login required")
		return nil
	}
	if !p.EmailVerified {
		_ = writeErr(c, fiber.StatusForbidden, "email_not_verified", "Verify your email first")
		return nil
	}
	return p
}

var uuidRe = regexp.MustCompile(`^[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12}$`)

func validUUID(s string) bool { return uuidRe.MatchString(s) }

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

// cursor is the opaque pagination token: last row's (created_at, id).
type cursor struct {
	Nano int64  `json:"n"`
	ID   string `json:"i"`
}

func encodeCursor(c cursor) string {
	raw, _ := json.Marshal(c)
	return base64.RawURLEncoding.EncodeToString(raw)
}

func decodeCursor(s string) (cursor, error) {
	var c cursor
	raw, err := base64.RawURLEncoding.DecodeString(s)
	if err != nil || json.Unmarshal(raw, &c) != nil || !validUUID(c.ID) {
		return c, errors.New("invalid cursor")
	}
	return c, nil
}

// publishedPost resolves a slug to a published post id + author id.
func (s *Service) publishedPost(ctx context.Context, slug string) (id, authorID string, err error) {
	err = s.pool.QueryRow(ctx, `
		select id::text, author_id::text from posts
		where slug = $1 and status = 'published' and deleted_at is null`,
		strings.ToLower(slug)).Scan(&id, &authorID)
	return id, authorID, err
}

func (s *Service) notify(ctx context.Context, recipientID, actorID, typ string, postID, commentID *string, payload map[string]any) {
	notify.Notify(ctx, s.pool, recipientID, actorID, typ, postID, commentID, payload)
}

// --- comments ---

const (
	maxCommentChars  = 2000
	newUserLinkLimit = 2
	commentRateLimit = 10 // per minute per user, in-memory (single instance)
)

var linkRe = regexp.MustCompile(`(?i)(https?://|www\.)[^\s]+`)

// countLinks counts URLs in a comment body (spam guard for new users).
func countLinks(body string) int { return len(linkRe.FindAllString(body, -1)) }

// validateCommentBody returns an error code, or "" when valid.
func validateCommentBody(body, trustLevel string) string {
	trimmed := strings.TrimSpace(body)
	if trimmed == "" || utf8.RuneCountInString(trimmed) > maxCommentChars {
		return "invalid_comment"
	}
	if trustLevel == "new" && countLinks(trimmed) > newUserLinkLimit {
		return "too_many_links"
	}
	return ""
}

// commentLimiter is a small in-memory sliding-window limiter.
type commentLimiter struct {
	mu   sync.Mutex
	hits map[string][]time.Time
}

func newCommentLimiter() *commentLimiter {
	return &commentLimiter{hits: map[string][]time.Time{}}
}

func (l *commentLimiter) allow(userID string, now time.Time) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	cutoff := now.Add(-time.Minute)
	kept := l.hits[userID][:0]
	for _, t := range l.hits[userID] {
		if t.After(cutoff) {
			kept = append(kept, t)
		}
	}
	if len(kept) >= commentRateLimit {
		l.hits[userID] = kept
		return false
	}
	l.hits[userID] = append(kept, now)
	return true
}

type authorRef struct {
	Username      string  `json:"username"`
	DisplayName   string  `json:"display_name"`
	AvatarMediaID *string `json:"avatar_media_id"`
	// IsVerified is the staff-granted green badge (REQUIREMENT §4.1),
	// not email verification.
	IsVerified bool `json:"is_verified"`
}

type commentItem struct {
	ID        string        `json:"id"`
	PostID    string        `json:"post_id"`
	ParentID  *string       `json:"parent_id"`
	Body      string        `json:"body"`
	Status    string        `json:"status"`
	Author    authorRef     `json:"author"`
	Edited    bool          `json:"edited"`
	CreatedAt time.Time     `json:"created_at"`
	UpdatedAt time.Time     `json:"updated_at"`
	Replies   []commentItem `json:"replies,omitempty"`

	authorID string
}

const commentSelect = `
select cm.id::text, cm.post_id::text, cm.parent_id::text, cm.body, cm.status,
  cm.author_id::text, pr.username, pr.display_name, pr.avatar_media_id::text,
  pr.is_verified, cm.created_at, cm.updated_at
from comments cm join profiles pr on pr.user_id = cm.author_id `

func scanComment(row pgx.Row) (*commentItem, error) {
	var cm commentItem
	err := row.Scan(&cm.ID, &cm.PostID, &cm.ParentID, &cm.Body, &cm.Status,
		&cm.authorID, &cm.Author.Username, &cm.Author.DisplayName,
		&cm.Author.AvatarMediaID, &cm.Author.IsVerified,
		&cm.CreatedAt, &cm.UpdatedAt)
	if err != nil {
		return nil, err
	}
	cm.Edited = cm.UpdatedAt.After(cm.CreatedAt.Add(time.Second))
	if cm.Status == "deleted" {
		cm.Body = "" // tombstone: replies remain, body never shown again
	}
	return &cm, nil
}

func (s *Service) listComments(c fiber.Ctx) error {
	ctx := c.Context()
	postID, _, err := s.publishedPost(ctx, c.Params("slug"))
	if errors.Is(err, pgx.ErrNoRows) {
		return notFound(c)
	}
	if err != nil {
		return internalErr(c)
	}
	limit := clampLimit(c.Query("limit"), 20)
	args := []any{postID}
	where := `cm.post_id = $1::uuid and cm.parent_id is null and cm.status in ('visible','deleted')`
	if raw := c.Query("cursor"); raw != "" {
		cur, err := decodeCursor(raw)
		if err != nil {
			return writeErr(c, fiber.StatusBadRequest, "invalid_cursor", "Invalid cursor")
		}
		args = append(args, time.Unix(0, cur.Nano).UTC(), cur.ID)
		where += ` and (cm.created_at, cm.id) > ($2, $3::uuid)`
	}
	args = append(args, limit+1)
	rows, err := s.pool.Query(ctx, commentSelect+`where `+where+
		` order by cm.created_at asc, cm.id asc limit $`+strconv.Itoa(len(args)), args...)
	if err != nil {
		return internalErr(c)
	}
	defer rows.Close()
	top := []commentItem{}
	for rows.Next() {
		cm, err := scanComment(rows)
		if err != nil {
			return internalErr(c)
		}
		cm.Replies = []commentItem{}
		top = append(top, *cm)
	}
	if rows.Err() != nil {
		return internalErr(c)
	}
	next := ""
	if len(top) > limit {
		last := top[limit-1]
		top = top[:limit]
		next = encodeCursor(cursor{Nano: last.CreatedAt.UnixNano(), ID: last.ID})
	}
	// Replies for this page of top-level comments (one query).
	if len(top) > 0 {
		ids := make([]string, len(top))
		for i := range top {
			ids[i] = top[i].ID
		}
		rrows, err := s.pool.Query(ctx, commentSelect+`
			where cm.parent_id = any($1::uuid[]) and cm.status in ('visible','deleted')
			order by cm.created_at asc, cm.id asc`, ids)
		if err != nil {
			return internalErr(c)
		}
		defer rrows.Close()
		byParent := map[string]int{}
		for i := range top {
			byParent[top[i].ID] = i
		}
		for rrows.Next() {
			r, err := scanComment(rrows)
			if err != nil {
				return internalErr(c)
			}
			if idx, ok := byParent[*r.ParentID]; ok {
				top[idx].Replies = append(top[idx].Replies, *r)
			}
		}
		if rrows.Err() != nil {
			return internalErr(c)
		}
		// Drop deleted tombstones that have no replies left to anchor.
		kept := top[:0]
		for _, cm := range top {
			if cm.Status == "deleted" && len(cm.Replies) == 0 {
				continue
			}
			kept = append(kept, cm)
		}
		top = kept
	}
	var count int64
	_ = s.pool.QueryRow(ctx,
		`select count(*) from comments where post_id=$1::uuid and status='visible'`, postID).Scan(&count)
	return c.JSON(fiber.Map{"comments": top, "next_cursor": next, "comment_count": count})
}

func (s *Service) createComment(c fiber.Ctx) error {
	p := requireVerified(c)
	if p == nil {
		return nil
	}
	var in struct {
		Body     string  `json:"body"`
		ParentID *string `json:"parent_id"`
	}
	if !bindJSON(c, &in) {
		return writeErr(c, fiber.StatusBadRequest, "invalid_input", "Invalid JSON")
	}
	if code := validateCommentBody(in.Body, p.TrustLevel); code != "" {
		msg := "Comment must be 1-2000 characters"
		if code == "too_many_links" {
			msg = "New users can include at most 2 links in a comment"
		}
		return writeErr(c, fiber.StatusBadRequest, code, msg)
	}
	if !s.limiter.allow(p.ID, s.now()) {
		return writeErr(c, fiber.StatusTooManyRequests, "rate_limited", "Too many comments; wait a minute")
	}
	ctx := c.Context()
	postID, postAuthorID, err := s.publishedPost(ctx, c.Params("slug"))
	if errors.Is(err, pgx.ErrNoRows) {
		return notFound(c)
	}
	if err != nil {
		return internalErr(c)
	}
	parentAuthorID := ""
	if in.ParentID != nil && *in.ParentID != "" {
		if !validUUID(*in.ParentID) {
			return writeErr(c, fiber.StatusBadRequest, "invalid_parent", "Invalid parent comment")
		}
		var parentPostID string
		var parentParentID *string
		var parentStatus string
		err := s.pool.QueryRow(ctx, `
			select post_id::text, parent_id::text, status, author_id::text
			from comments where id = $1::uuid`, *in.ParentID).
			Scan(&parentPostID, &parentParentID, &parentStatus, &parentAuthorID)
		if errors.Is(err, pgx.ErrNoRows) || parentPostID != postID || parentStatus != "visible" {
			return writeErr(c, fiber.StatusBadRequest, "invalid_parent", "Parent comment not found on this post")
		}
		if err != nil {
			return internalErr(c)
		}
		if parentParentID != nil {
			return writeErr(c, fiber.StatusBadRequest, "reply_to_reply", "Replies are one level deep")
		}
	} else {
		in.ParentID = nil
	}
	var id string
	err = s.pool.QueryRow(ctx, `
		insert into comments (post_id, author_id, parent_id, body)
		values ($1::uuid, $2::uuid, $3::uuid, $4) returning id::text`,
		postID, p.ID, in.ParentID, strings.TrimSpace(in.Body)).Scan(&id)
	if err != nil {
		return internalErr(c)
	}
	if in.ParentID != nil {
		// A reply notifies the parent commenter, and also the post
		// author when they are a different person — otherwise the
		// author never hears about discussion on their own post.
		// notify() itself skips self-actions.
		s.notify(ctx, parentAuthorID, p.ID, "reply", &postID, &id, nil)
		if postAuthorID != parentAuthorID {
			s.notify(ctx, postAuthorID, p.ID, "comment", &postID, &id, nil)
		}
	} else {
		s.notify(ctx, postAuthorID, p.ID, "comment", &postID, &id, nil)
	}
	cm, err := scanComment(s.pool.QueryRow(ctx, commentSelect+`where cm.id = $1::uuid`, id))
	if err != nil {
		return internalErr(c)
	}
	return c.Status(fiber.StatusCreated).JSON(fiber.Map{"comment": cm})
}

func (s *Service) commentByID(ctx context.Context, id string) (*commentItem, error) {
	if !validUUID(id) {
		return nil, pgx.ErrNoRows
	}
	return scanComment(s.pool.QueryRow(ctx, commentSelect+`where cm.id = $1::uuid`, id))
}

func (s *Service) editComment(c fiber.Ctx) error {
	p := requireVerified(c)
	if p == nil {
		return nil
	}
	var in struct {
		Body string `json:"body"`
	}
	if !bindJSON(c, &in) {
		return writeErr(c, fiber.StatusBadRequest, "invalid_input", "Invalid JSON")
	}
	if code := validateCommentBody(in.Body, p.TrustLevel); code != "" {
		return writeErr(c, fiber.StatusBadRequest, code, "Comment must be 1-2000 characters")
	}
	ctx := c.Context()
	cm, err := s.commentByID(ctx, c.Params("id"))
	if errors.Is(err, pgx.ErrNoRows) || (err == nil && cm.authorID != p.ID) {
		return notFound(c) // no ownership leak
	}
	if err != nil {
		return internalErr(c)
	}
	if cm.Status != "visible" {
		return writeErr(c, fiber.StatusConflict, "invalid_state", "Only visible comments can be edited")
	}
	if _, err := s.pool.Exec(ctx,
		`update comments set body=$2, updated_at=now() where id=$1::uuid`,
		cm.ID, strings.TrimSpace(in.Body)); err != nil {
		return internalErr(c)
	}
	updated, err := s.commentByID(ctx, cm.ID)
	if err != nil {
		return internalErr(c)
	}
	return c.JSON(fiber.Map{"comment": updated})
}

func (s *Service) deleteComment(c fiber.Ctx) error {
	p := auth.PrincipalFrom(c)
	ctx := c.Context()
	cm, err := s.commentByID(ctx, c.Params("id"))
	isMod := p.Role == "moderator" || p.Role == "admin"
	if errors.Is(err, pgx.ErrNoRows) || (err == nil && cm.authorID != p.ID && !isMod) {
		return notFound(c)
	}
	if err != nil {
		return internalErr(c)
	}
	if cm.Status == "deleted" {
		return c.JSON(fiber.Map{"status": "deleted"}) // idempotent
	}
	if _, err := s.pool.Exec(ctx, `
		update comments set status='deleted', deleted_at=now(), updated_at=now(),
		  body='[deleted]' where id=$1::uuid`, cm.ID); err != nil {
		return internalErr(c)
	}
	return c.JSON(fiber.Map{"status": "deleted"})
}

func (s *Service) hideComment(c fiber.Ctx) error   { return s.setCommentStatus(c, "hidden") }
func (s *Service) unhideComment(c fiber.Ctx) error { return s.setCommentStatus(c, "visible") }

func (s *Service) setCommentStatus(c fiber.Ctx, status string) error {
	ctx := c.Context()
	cm, err := s.commentByID(ctx, c.Params("id"))
	if errors.Is(err, pgx.ErrNoRows) {
		return notFound(c)
	}
	if err != nil {
		return internalErr(c)
	}
	if cm.Status == "deleted" {
		return writeErr(c, fiber.StatusConflict, "invalid_state", "Deleted comments cannot change state")
	}
	if _, err := s.pool.Exec(ctx,
		`update comments set status=$2, updated_at=now() where id=$1::uuid`, cm.ID, status); err != nil {
		return internalErr(c)
	}
	return c.JSON(fiber.Map{"status": status})
}

// --- likes / bookmarks / engagement state ---

func (s *Service) postEngagement(c fiber.Ctx) error {
	ctx := c.Context()
	postID, _, err := s.publishedPost(ctx, c.Params("slug"))
	if errors.Is(err, pgx.ErrNoRows) {
		return notFound(c)
	}
	if err != nil {
		return internalErr(c)
	}
	var likeCount, commentCount int64
	err = s.pool.QueryRow(ctx, `
		select (select count(*) from post_likes where post_id=$1::uuid),
		       (select count(*) from comments where post_id=$1::uuid and status='visible')`,
		postID).Scan(&likeCount, &commentCount)
	if err != nil {
		return internalErr(c)
	}
	liked, bookmarked := false, false
	if p := auth.PrincipalFrom(c); p != nil {
		_ = s.pool.QueryRow(ctx, `
			select exists(select 1 from post_likes where post_id=$1::uuid and user_id=$2::uuid),
			       exists(select 1 from bookmarks where post_id=$1::uuid and user_id=$2::uuid)`,
			postID, p.ID).Scan(&liked, &bookmarked)
	}
	return c.JSON(fiber.Map{
		"liked": liked, "bookmarked": bookmarked,
		"like_count": likeCount, "comment_count": commentCount,
	})
}

func (s *Service) likePost(c fiber.Ctx) error {
	p := requireVerified(c)
	if p == nil {
		return nil
	}
	ctx := c.Context()
	postID, postAuthorID, err := s.publishedPost(ctx, c.Params("slug"))
	if errors.Is(err, pgx.ErrNoRows) {
		return notFound(c)
	}
	if err != nil {
		return internalErr(c)
	}
	tag, err := s.pool.Exec(ctx, `
		insert into post_likes (post_id, user_id) values ($1::uuid, $2::uuid)
		on conflict do nothing`, postID, p.ID)
	if err != nil {
		return internalErr(c)
	}
	if tag.RowsAffected() > 0 && postAuthorID != p.ID {
		// Dedupe: one unread like notification per actor+post.
		var exists bool
		if err := s.pool.QueryRow(ctx, `
			select exists(select 1 from notifications where user_id=$1::uuid
			  and type='like' and actor_id=$2::uuid and post_id=$3::uuid and read_at is null)`,
			postAuthorID, p.ID, postID).Scan(&exists); err != nil {
			// Fall through and notify: a duplicate is better than a
			// silently lost notification.
			slog.Default().Error("like notification dedupe check failed",
				slog.String("recipient_id", postAuthorID),
				slog.String("actor_id", p.ID),
				slog.String("error", err.Error()))
		}
		if !exists {
			s.notify(ctx, postAuthorID, p.ID, "like", &postID, nil, nil)
		}
	}
	return s.likeState(c, postID, true)
}

func (s *Service) unlikePost(c fiber.Ctx) error {
	p := auth.PrincipalFrom(c)
	ctx := c.Context()
	postID, _, err := s.publishedPost(ctx, c.Params("slug"))
	if errors.Is(err, pgx.ErrNoRows) {
		return notFound(c)
	}
	if err != nil {
		return internalErr(c)
	}
	if _, err := s.pool.Exec(ctx,
		`delete from post_likes where post_id=$1::uuid and user_id=$2::uuid`, postID, p.ID); err != nil {
		return internalErr(c)
	}
	return s.likeState(c, postID, false)
}

func (s *Service) likeState(c fiber.Ctx, postID string, liked bool) error {
	var count int64
	if err := s.pool.QueryRow(c.Context(),
		`select count(*) from post_likes where post_id=$1::uuid`, postID).Scan(&count); err != nil {
		return internalErr(c)
	}
	return c.JSON(fiber.Map{"liked": liked, "like_count": count})
}

func (s *Service) bookmarkPost(c fiber.Ctx) error {
	p := requireVerified(c)
	if p == nil {
		return nil
	}
	ctx := c.Context()
	postID, _, err := s.publishedPost(ctx, c.Params("slug"))
	if errors.Is(err, pgx.ErrNoRows) {
		return notFound(c)
	}
	if err != nil {
		return internalErr(c)
	}
	if _, err := s.pool.Exec(ctx, `
		insert into bookmarks (post_id, user_id) values ($1::uuid, $2::uuid)
		on conflict do nothing`, postID, p.ID); err != nil {
		return internalErr(c)
	}
	return c.JSON(fiber.Map{"bookmarked": true})
}

func (s *Service) unbookmarkPost(c fiber.Ctx) error {
	p := auth.PrincipalFrom(c)
	ctx := c.Context()
	postID, _, err := s.publishedPost(ctx, c.Params("slug"))
	if errors.Is(err, pgx.ErrNoRows) {
		return notFound(c)
	}
	if err != nil {
		return internalErr(c)
	}
	if _, err := s.pool.Exec(ctx,
		`delete from bookmarks where post_id=$1::uuid and user_id=$2::uuid`, postID, p.ID); err != nil {
		return internalErr(c)
	}
	return c.JSON(fiber.Map{"bookmarked": false})
}

func (s *Service) myBookmarks(c fiber.Ctx) error {
	p := auth.PrincipalFrom(c)
	limit := clampLimit(c.Query("limit"), 20)
	rows, err := s.pool.Query(c.Context(), `
		select p.id::text, p.title, p.slug, p.excerpt, cat.name, cat.slug,
		  pr.username, pr.display_name, pr.avatar_media_id::text, pr.is_verified,
		  p.featured_media_id::text,
		  p.is_ai_generated, p.view_count, p.published_at, b.created_at,
		  (select count(*) from post_likes pl where pl.post_id = p.id),
		  (select count(*) from comments cm where cm.post_id = p.id and cm.status='visible')
		from bookmarks b
		join posts p on p.id = b.post_id and p.status='published' and p.deleted_at is null
		join categories cat on cat.id = p.category_id
		join profiles pr on pr.user_id = p.author_id
		where b.user_id = $1::uuid
		order by b.created_at desc limit $2`, p.ID, limit)
	if err != nil {
		return internalErr(c)
	}
	defer rows.Close()
	type item struct {
		ID              string     `json:"id"`
		Title           string     `json:"title"`
		Slug            string     `json:"slug"`
		Excerpt         string     `json:"excerpt"`
		Category        any        `json:"category"`
		Author          authorRef  `json:"author"`
		FeaturedMediaID *string    `json:"featured_media_id"`
		IsAIGenerated   bool       `json:"is_ai_generated"`
		ViewCount       int64      `json:"view_count"`
		PublishedAt     *time.Time `json:"published_at"`
		BookmarkedAt    time.Time  `json:"bookmarked_at"`
		LikeCount       int64      `json:"like_count"`
		CommentCount    int64      `json:"comment_count"`
	}
	out := []item{}
	for rows.Next() {
		var v item
		var catName, catSlug string
		if err := rows.Scan(&v.ID, &v.Title, &v.Slug, &v.Excerpt, &catName, &catSlug,
			&v.Author.Username, &v.Author.DisplayName, &v.Author.AvatarMediaID,
			&v.Author.IsVerified, &v.FeaturedMediaID,
			&v.IsAIGenerated, &v.ViewCount, &v.PublishedAt, &v.BookmarkedAt,
			&v.LikeCount, &v.CommentCount); err != nil {
			return internalErr(c)
		}
		v.Category = map[string]string{"name": catName, "slug": catSlug}
		out = append(out, v)
	}
	if rows.Err() != nil {
		return internalErr(c)
	}
	return c.JSON(fiber.Map{"posts": out})
}

// --- public profile + follows ---

type profileItem struct {
	Username          string    `json:"username"`
	DisplayName       string    `json:"display_name"`
	Bio               string    `json:"bio"`
	AvatarMediaID     *string   `json:"avatar_media_id"`
	TrainerStatus     string    `json:"trainer_status"`
	IsFoundingTrainer bool      `json:"is_founding_trainer"`
	IsVerified        bool      `json:"is_verified"`
	TrustLevel        string    `json:"trust_level"`
	JoinedAt          time.Time `json:"joined_at"`
	PostCount         int64     `json:"post_count"`
	FollowerCount     int64     `json:"follower_count"`
	FollowingCount    int64     `json:"following_count"`
	IsFollowing       bool      `json:"is_following"`
	IsSelf            bool      `json:"is_self"`

	userID string
}

func (s *Service) profileByUsername(ctx context.Context, username string) (*profileItem, error) {
	var v profileItem
	err := s.pool.QueryRow(ctx, `
		select u.id::text, pr.username, pr.display_name, pr.bio,
		  pr.avatar_media_id::text, pr.trainer_status, pr.is_founding_trainer,
		  pr.is_verified, pr.trust_level, u.created_at,
		  (select count(*) from posts p where p.author_id=u.id and p.status='published' and p.deleted_at is null),
		  (select count(*) from follows f where f.followee_id=u.id),
		  (select count(*) from follows f where f.follower_id=u.id)
		from profiles pr join users u on u.id = pr.user_id
		where lower(pr.username) = $1 and u.status = 'active'`,
		strings.ToLower(username)).Scan(
		&v.userID, &v.Username, &v.DisplayName, &v.Bio, &v.AvatarMediaID,
		&v.TrainerStatus, &v.IsFoundingTrainer, &v.IsVerified, &v.TrustLevel, &v.JoinedAt,
		&v.PostCount, &v.FollowerCount, &v.FollowingCount)
	if err != nil {
		return nil, err
	}
	return &v, nil
}

func (s *Service) publicProfile(c fiber.Ctx) error {
	prof, err := s.profileByUsername(c.Context(), c.Params("username"))
	if errors.Is(err, pgx.ErrNoRows) {
		return notFound(c)
	}
	if err != nil {
		return internalErr(c)
	}
	if p := auth.PrincipalFrom(c); p != nil {
		prof.IsSelf = p.ID == prof.userID
		if !prof.IsSelf {
			_ = s.pool.QueryRow(c.Context(), `
				select exists(select 1 from follows where follower_id=$1::uuid and followee_id=$2::uuid)`,
				p.ID, prof.userID).Scan(&prof.IsFollowing)
		}
	}
	return c.JSON(fiber.Map{"profile": prof})
}

// --- own profile editing (owner decision 2026-12-24, REQUIREMENT §4.4) ---

const (
	maxDisplayNameChars = 80
	maxBioChars         = 280
)

// profilePatch is a parsed PATCH /me/profile body. Pointer fields are nil
// when absent; avatarSet distinguishes "avatar_media_id absent" (leave the
// picture alone) from "avatar_media_id": null (remove the picture).
type profilePatch struct {
	displayName   *string
	bio           *string
	avatarSet     bool
	avatarMediaID *string
}

func (patch profilePatch) empty() bool {
	return patch.displayName == nil && patch.bio == nil && !patch.avatarSet
}

// hasControlChars reports whether s carries control characters other than
// the whitespace a bio may legitimately contain (newline, tab).
func hasControlChars(s string, allowNewlines bool) bool {
	for _, r := range s {
		if allowNewlines && (r == '\n' || r == '\t') {
			continue
		}
		if unicode.IsControl(r) {
			return true
		}
	}
	return false
}

// parseProfilePatch parses and validates the request body. It returns the
// patch plus an error code ("" when valid): invalid_input for malformed
// JSON / wrong types / empty patch, invalid_display_name, invalid_bio, or
// invalid_avatar. Values are trimmed; bio line endings are normalised.
func parseProfilePatch(body []byte) (profilePatch, string) {
	var patch profilePatch
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(body, &fields); err != nil || fields == nil {
		return patch, "invalid_input"
	}
	if raw, ok := fields["display_name"]; ok {
		var v *string
		if err := json.Unmarshal(raw, &v); err != nil || v == nil {
			return patch, "invalid_display_name"
		}
		name := strings.TrimSpace(*v)
		if name == "" || utf8.RuneCountInString(name) > maxDisplayNameChars ||
			hasControlChars(name, false) {
			return patch, "invalid_display_name"
		}
		patch.displayName = &name
	}
	if raw, ok := fields["bio"]; ok {
		var v *string
		if err := json.Unmarshal(raw, &v); err != nil || v == nil {
			return patch, "invalid_bio"
		}
		bio := strings.TrimSpace(strings.ReplaceAll(*v, "\r\n", "\n"))
		bio = strings.ReplaceAll(bio, "\r", "\n")
		if utf8.RuneCountInString(bio) > maxBioChars || hasControlChars(bio, true) {
			return patch, "invalid_bio"
		}
		patch.bio = &bio
	}
	if raw, ok := fields["avatar_media_id"]; ok {
		patch.avatarSet = true
		var v *string
		if err := json.Unmarshal(raw, &v); err != nil {
			return patch, "invalid_avatar"
		}
		if v != nil {
			id := strings.TrimSpace(*v)
			if !validUUID(id) {
				return patch, "invalid_avatar"
			}
			patch.avatarMediaID = &id
		}
	}
	if patch.empty() {
		return patch, "invalid_input"
	}
	return patch, ""
}

// updateMyProfile handles PATCH /api/v1/me/profile: the signed-in user
// edits only their own display name, bio, and profile picture. There is no
// user-id parameter to tamper with — the row is always the session user's.
// Like comments, posts, and media uploads, the write requires a verified
// email (§4.1). A new avatar must be media the same user uploaded with
// purpose=avatar through the backend pipeline (§8); the replaced picture is
// left for orphan cleanup, never hard-deleted inline.
func (s *Service) updateMyProfile(c fiber.Ctx) error {
	p := requireVerified(c)
	if p == nil {
		return nil
	}
	patch, code := parseProfilePatch(c.Body())
	if code != "" {
		messages := map[string]string{
			"invalid_input":        "Provide display_name, bio, and/or avatar_media_id",
			"invalid_display_name": "Display name must be 1-80 characters",
			"invalid_bio":          "Bio must be at most 280 characters",
			"invalid_avatar":       "Avatar must be an image you uploaded as a profile picture",
		}
		return writeErr(c, fiber.StatusBadRequest, code, messages[code])
	}
	ctx := c.Context()
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return internalErr(c)
	}
	defer func() { _ = tx.Rollback(ctx) }()

	if patch.avatarSet && patch.avatarMediaID != nil {
		// FOR SHARE keeps the media row alive until the profile update
		// commits, so a concurrent delete cannot break the FK mid-flight.
		var mediaID string
		err := tx.QueryRow(ctx, `
			select id::text from media
			where id = $1::uuid and uploader_id = $2::uuid and purpose = 'avatar'
			for share`, *patch.avatarMediaID, p.ID).Scan(&mediaID)
		if errors.Is(err, pgx.ErrNoRows) {
			err = nil
			mediaID = ""
		}
		if err != nil {
			return internalErr(c)
		}
		if mediaID == "" {
			return writeErr(c, fiber.StatusBadRequest, "invalid_avatar",
				"Avatar must be an image you uploaded as a profile picture")
		}
	}

	sets := []string{"updated_at = now()"}
	args := []any{p.ID}
	add := func(expr string, value any) {
		args = append(args, value)
		sets = append(sets, expr+" = $"+strconv.Itoa(len(args)))
	}
	if patch.displayName != nil {
		add("display_name", *patch.displayName)
	}
	if patch.bio != nil {
		add("bio", *patch.bio)
	}
	if patch.avatarSet {
		if patch.avatarMediaID == nil {
			sets = append(sets, "avatar_media_id = null")
		} else {
			add("avatar_media_id", *patch.avatarMediaID)
			// Cast the placeholder: pgx sends the id as text.
			sets[len(sets)-1] += "::uuid"
		}
	}
	if _, err := tx.Exec(ctx,
		`update profiles set `+strings.Join(sets, ", ")+` where user_id = $1::uuid`,
		args...); err != nil {
		return internalErr(c)
	}
	if err := tx.Commit(ctx); err != nil {
		return internalErr(c)
	}
	prof, err := s.profileByUsername(ctx, p.Username)
	if err != nil {
		return internalErr(c)
	}
	prof.IsSelf = true
	return c.JSON(fiber.Map{"profile": prof})
}

func (s *Service) followUser(c fiber.Ctx) error {
	p := requireVerified(c)
	if p == nil {
		return nil
	}
	ctx := c.Context()
	prof, err := s.profileByUsername(ctx, c.Params("username"))
	if errors.Is(err, pgx.ErrNoRows) {
		return notFound(c)
	}
	if err != nil {
		return internalErr(c)
	}
	if prof.userID == p.ID {
		return writeErr(c, fiber.StatusBadRequest, "cannot_follow_self", "You cannot follow yourself")
	}
	tag, err := s.pool.Exec(ctx, `
		insert into follows (follower_id, followee_id) values ($1::uuid, $2::uuid)
		on conflict do nothing`, p.ID, prof.userID)
	if err != nil {
		return internalErr(c)
	}
	if tag.RowsAffected() > 0 {
		s.notify(ctx, prof.userID, p.ID, "follow", nil, nil, nil)
	}
	return s.followState(c, prof.userID, true)
}

func (s *Service) unfollowUser(c fiber.Ctx) error {
	p := auth.PrincipalFrom(c)
	ctx := c.Context()
	prof, err := s.profileByUsername(ctx, c.Params("username"))
	if errors.Is(err, pgx.ErrNoRows) {
		return notFound(c)
	}
	if err != nil {
		return internalErr(c)
	}
	if _, err := s.pool.Exec(ctx,
		`delete from follows where follower_id=$1::uuid and followee_id=$2::uuid`,
		p.ID, prof.userID); err != nil {
		return internalErr(c)
	}
	return s.followState(c, prof.userID, false)
}

func (s *Service) followState(c fiber.Ctx, followeeID string, following bool) error {
	var count int64
	if err := s.pool.QueryRow(c.Context(),
		`select count(*) from follows where followee_id=$1::uuid`, followeeID).Scan(&count); err != nil {
		return internalErr(c)
	}
	return c.JSON(fiber.Map{"following": following, "follower_count": count})
}

// --- notifications ---

func (s *Service) myNotifications(c fiber.Ctx) error {
	p := auth.PrincipalFrom(c)
	ctx := c.Context()
	limit := clampLimit(c.Query("limit"), 20)
	args := []any{p.ID}
	where := `n.user_id = $1::uuid`
	if raw := c.Query("cursor"); raw != "" {
		cur, err := decodeCursor(raw)
		if err != nil {
			return writeErr(c, fiber.StatusBadRequest, "invalid_cursor", "Invalid cursor")
		}
		args = append(args, time.Unix(0, cur.Nano).UTC(), cur.ID)
		where += ` and (n.created_at, n.id) < ($2, $3::uuid)`
	}
	args = append(args, limit+1)
	rows, err := s.pool.Query(ctx, `
		select n.id::text, n.type, n.payload, n.read_at, n.created_at,
		  apr.username, apr.display_name, apr.avatar_media_id::text, apr.is_verified,
		  p.slug, p.title, n.comment_id::text
		from notifications n
		left join profiles apr on apr.user_id = n.actor_id
		left join posts p on p.id = n.post_id
		where `+where+`
		order by n.created_at desc, n.id desc limit $`+strconv.Itoa(len(args)), args...)
	if err != nil {
		return internalErr(c)
	}
	defer rows.Close()
	type item struct {
		ID        string          `json:"id"`
		Type      string          `json:"type"`
		Payload   json.RawMessage `json:"payload"`
		ReadAt    *time.Time      `json:"read_at"`
		CreatedAt time.Time       `json:"created_at"`
		Actor     *authorRef      `json:"actor"`
		PostSlug  *string         `json:"post_slug"`
		PostTitle *string         `json:"post_title"`
		CommentID *string         `json:"comment_id"`
	}
	out := []item{}
	for rows.Next() {
		var v item
		var actorUser, actorName, actorAvatar *string
		var actorVerified *bool
		if err := rows.Scan(&v.ID, &v.Type, &v.Payload, &v.ReadAt, &v.CreatedAt,
			&actorUser, &actorName, &actorAvatar, &actorVerified,
			&v.PostSlug, &v.PostTitle, &v.CommentID); err != nil {
			return internalErr(c)
		}
		if actorUser != nil {
			v.Actor = &authorRef{Username: *actorUser, DisplayName: *actorName,
				AvatarMediaID: actorAvatar, IsVerified: actorVerified != nil && *actorVerified}
		}
		out = append(out, v)
	}
	if rows.Err() != nil {
		return internalErr(c)
	}
	next := ""
	if len(out) > limit {
		last := out[limit-1]
		out = out[:limit]
		next = encodeCursor(cursor{Nano: last.CreatedAt.UnixNano(), ID: last.ID})
	}
	return c.JSON(fiber.Map{"notifications": out, "next_cursor": next})
}

func (s *Service) unreadCount(c fiber.Ctx) error {
	p := auth.PrincipalFrom(c)
	var count int64
	if err := s.pool.QueryRow(c.Context(), `
		select count(*) from notifications where user_id=$1::uuid and read_at is null`,
		p.ID).Scan(&count); err != nil {
		return internalErr(c)
	}
	return c.JSON(fiber.Map{"unread_count": count})
}

func (s *Service) markNotificationsRead(c fiber.Ctx) error {
	p := auth.PrincipalFrom(c)
	var in struct {
		IDs []string `json:"ids"`
		All bool     `json:"all"`
	}
	if !bindJSON(c, &in) || (!in.All && len(in.IDs) == 0) {
		return writeErr(c, fiber.StatusBadRequest, "invalid_input", "Provide ids or all:true")
	}
	ctx := c.Context()
	var tag interface{ RowsAffected() int64 }
	var err error
	if in.All {
		tag, err = s.pool.Exec(ctx, `
			update notifications set read_at=now()
			where user_id=$1::uuid and read_at is null`, p.ID)
	} else {
		for _, id := range in.IDs {
			if !validUUID(id) {
				return writeErr(c, fiber.StatusBadRequest, "invalid_input", "Invalid notification id")
			}
		}
		tag, err = s.pool.Exec(ctx, `
			update notifications set read_at=now()
			where user_id=$1::uuid and read_at is null and id = any($2::uuid[])`, p.ID, in.IDs)
	}
	if err != nil {
		return internalErr(c)
	}
	return c.JSON(fiber.Map{"marked_read": tag.RowsAffected()})
}

// --- reports ---

var reportReasons = map[string]bool{
	"copyright": true, "false_claim": true, "fraud": true,
	"spam": true, "harassment": true, "other": true,
}

func (s *Service) createReport(c fiber.Ctx) error {
	p := requireVerified(c)
	if p == nil {
		return nil
	}
	var in struct {
		TargetType string `json:"target_type"`
		TargetID   string `json:"target_id"`
		Reason     string `json:"reason"`
		Details    string `json:"details"`
	}
	if !bindJSON(c, &in) || !validUUID(in.TargetID) || !reportReasons[in.Reason] ||
		utf8.RuneCountInString(in.Details) > 1000 {
		return writeErr(c, fiber.StatusBadRequest, "invalid_report", "Invalid report")
	}
	ctx := c.Context()
	var postID, commentID, userID *string
	var exists bool
	switch in.TargetType {
	case "post":
		postID = &in.TargetID
		_ = s.pool.QueryRow(ctx,
			`select exists(select 1 from posts where id=$1::uuid and deleted_at is null)`,
			in.TargetID).Scan(&exists)
	case "comment":
		commentID = &in.TargetID
		_ = s.pool.QueryRow(ctx,
			`select exists(select 1 from comments where id=$1::uuid and status <> 'deleted')`,
			in.TargetID).Scan(&exists)
	case "user":
		userID = &in.TargetID
		if in.TargetID == p.ID {
			return writeErr(c, fiber.StatusBadRequest, "invalid_report", "You cannot report yourself")
		}
		_ = s.pool.QueryRow(ctx,
			`select exists(select 1 from users where id=$1::uuid and status='active')`,
			in.TargetID).Scan(&exists)
	default:
		return writeErr(c, fiber.StatusBadRequest, "invalid_report", "target_type must be post, comment, or user")
	}
	if !exists {
		return notFound(c)
	}
	var dup bool
	_ = s.pool.QueryRow(ctx, `
		select exists(select 1 from reports where reporter_id=$1::uuid
		  and status in ('open','reviewing')
		  and target_post_id is not distinct from $2::uuid
		  and target_comment_id is not distinct from $3::uuid
		  and target_user_id is not distinct from $4::uuid)`,
		p.ID, postID, commentID, userID).Scan(&dup)
	if dup {
		return writeErr(c, fiber.StatusConflict, "duplicate_report", "You already reported this")
	}
	var id string
	err := s.pool.QueryRow(ctx, `
		insert into reports (reporter_id, target_type, target_post_id, target_comment_id, target_user_id, reason, details)
		values ($1::uuid, $2, $3::uuid, $4::uuid, $5::uuid, $6, $7) returning id::text`,
		p.ID, in.TargetType, postID, commentID, userID, in.Reason, strings.TrimSpace(in.Details)).Scan(&id)
	if err != nil {
		return internalErr(c)
	}
	return c.Status(fiber.StatusCreated).JSON(fiber.Map{"report": fiber.Map{"id": id, "status": "open"}})
}

func (s *Service) listReports(c fiber.Ctx) error {
	status := c.Query("status", "open")
	if status != "open" && status != "reviewing" && status != "resolved" && status != "dismissed" {
		return writeErr(c, fiber.StatusBadRequest, "invalid_status", "Invalid status filter")
	}
	limit := clampLimit(c.Query("limit"), 50)
	rows, err := s.pool.Query(c.Context(), `
		select r.id::text, r.target_type, r.reason, r.details, r.status, r.created_at,
		  rpr.username, p.slug, p.title, left(cm.body, 200), tpr.username,
		  r.target_post_id::text, r.target_comment_id::text, r.target_user_id::text
		from reports r
		left join profiles rpr on rpr.user_id = r.reporter_id
		left join posts p on p.id = r.target_post_id
		left join comments cm on cm.id = r.target_comment_id
		left join profiles tpr on tpr.user_id = r.target_user_id
		where r.status = $1
		order by r.created_at asc limit $2`, status, limit)
	if err != nil {
		return internalErr(c)
	}
	defer rows.Close()
	type item struct {
		ID              string    `json:"id"`
		TargetType      string    `json:"target_type"`
		Reason          string    `json:"reason"`
		Details         string    `json:"details"`
		Status          string    `json:"status"`
		CreatedAt       time.Time `json:"created_at"`
		Reporter        *string   `json:"reporter_username"`
		PostSlug        *string   `json:"post_slug"`
		PostTitle       *string   `json:"post_title"`
		CommentExcerpt  *string   `json:"comment_excerpt"`
		TargetUsername  *string   `json:"target_username"`
		TargetPostID    *string   `json:"target_post_id"`
		TargetCommentID *string   `json:"target_comment_id"`
		TargetUserID    *string   `json:"target_user_id"`
	}
	out := []item{}
	for rows.Next() {
		var v item
		if err := rows.Scan(&v.ID, &v.TargetType, &v.Reason, &v.Details, &v.Status,
			&v.CreatedAt, &v.Reporter, &v.PostSlug, &v.PostTitle, &v.CommentExcerpt,
			&v.TargetUsername, &v.TargetPostID, &v.TargetCommentID, &v.TargetUserID); err != nil {
			return internalErr(c)
		}
		out = append(out, v)
	}
	if rows.Err() != nil {
		return internalErr(c)
	}
	return c.JSON(fiber.Map{"reports": out})
}

func (s *Service) resolveReport(c fiber.Ctx) error {
	p := auth.PrincipalFrom(c)
	var in struct {
		Status string `json:"status"`
		Note   string `json:"note"`
	}
	if !bindJSON(c, &in) || (in.Status != "resolved" && in.Status != "dismissed") ||
		utf8.RuneCountInString(in.Note) > 1000 || !validUUID(c.Params("id")) {
		return writeErr(c, fiber.StatusBadRequest, "invalid_input", "status must be resolved or dismissed")
	}
	tag, err := s.pool.Exec(c.Context(), `
		update reports set status=$2, resolution_note=$3, resolved_by=$4::uuid,
		  resolved_at=now(), updated_at=now()
		where id=$1::uuid and status in ('open','reviewing')`,
		c.Params("id"), in.Status, strings.TrimSpace(in.Note), p.ID)
	if err != nil {
		return internalErr(c)
	}
	if tag.RowsAffected() == 0 {
		return writeErr(c, fiber.StatusConflict, "invalid_state", "Report not found or already closed")
	}
	return c.JSON(fiber.Map{"status": in.Status})
}
