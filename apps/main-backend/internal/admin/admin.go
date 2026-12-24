// Package admin implements the staff API behind the admin panel
// (REQUIREMENT.md §13, roadmap step 10): dashboard stats, user management,
// Trainer applications, an admin post list, settings, audit log, and the
// email outbox. Post approve/reject/hide/feature stay on the existing
// /api/v1/moderation/* endpoints (posts package) and reports on
// engagement's /api/v1/moderation/reports; this package does not duplicate
// them.
//
// Authorization: every route requires a session, a staff role
// (moderator|admin), and — §5/§13 mandatory 2FA — a confirmed TOTP secret.
// Staff without TOTP get 403 totp_setup_required on all /admin/* routes so
// the panel can route them into TOTP setup. Moderators are read-only here,
// with one owner-decided exception (2026-12-24): granting/revoking the
// verified badge, which both admins and moderators may do. Every other
// mutation is admin-only. Every admin mutation writes an audit_log
// row in the same transaction as the change (plus a moderation_actions row
// where that table's action enum has a matching value).
package admin

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"regexp"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/gofiber/fiber/v3"
	"github.com/gofiber/fiber/v3/middleware/requestid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/Seizmann/VaboBD/apps/main-backend/internal/auth"
)

// Service holds admin dependencies. Auth provides session + CSRF middleware.
type Service struct {
	pool *pgxpool.Pool
	auth *auth.Service
	now  func() time.Time
}

func NewService(pool *pgxpool.Pool, authSvc *auth.Service) *Service {
	return &Service{pool: pool, auth: authSvc, now: time.Now}
}

// Register mounts /api/v1/admin routes. CSRF Origin check covers the whole
// group (it only rejects state-changing methods with a foreign Origin).
func (s *Service) Register(app *fiber.App) {
	// User-facing Trainer application (trainer_apply.go): any verified
	// user, not staff. Mounted here because this package owns
	// trainer_applications.
	me := app.Group("/api/v1/me", s.auth.CSRFOriginCheck, s.auth.RequireAuth)
	me.Post("/trainer-application", s.applyTrainer)
	me.Get("/trainer-application", s.myTrainerApplicationStatus)

	g := app.Group("/api/v1/admin", s.auth.CSRFOriginCheck, s.auth.RequireAuth, s.requireStaff)

	g.Get("/stats", s.stats)

	g.Get("/users", s.listUsers)
	g.Get("/users/:id", s.getUser)
	g.Patch("/users/:id/role", s.requireAdmin, s.patchUserRole)
	g.Patch("/users/:id/status", s.requireAdmin, s.patchUserStatus)
	g.Patch("/users/:id/trust-level", s.requireAdmin, s.patchUserTrustLevel)
	g.Post("/users/:id/trainer-badge", s.requireAdmin, s.grantTrainerBadge)
	g.Delete("/users/:id/trainer-badge", s.requireAdmin, s.revokeTrainerBadge)
	// Verified badge: staff (admin OR moderator) — no requireAdmin here;
	// requireStaff above already gates role + TOTP. See users.go.
	g.Post("/users/:id/verified-badge", s.grantVerifiedBadge)
	g.Delete("/users/:id/verified-badge", s.revokeVerifiedBadge)

	g.Get("/trainer-applications", s.listTrainerApplications)
	g.Post("/trainer-applications/:id/approve", s.requireAdmin, s.approveTrainerApplication)
	g.Post("/trainer-applications/:id/reject", s.requireAdmin, s.rejectTrainerApplication)

	g.Get("/posts", s.listPosts)

	g.Get("/settings", s.listSettings)
	g.Patch("/settings/:key", s.requireAdmin, s.patchSetting)

	g.Get("/search/zero-results", s.listZeroResults)
	g.Get("/search/synonyms", s.listSynonyms)
	g.Post("/search/synonyms", s.requireAdmin, s.createSynonym)
	g.Delete("/search/synonyms/:id", s.requireAdmin, s.deleteSynonym)

	g.Get("/audit-log", s.requireAdmin, s.listAuditLog)
	g.Get("/email-outbox", s.requireAdmin, s.listEmailOutbox)
}

// staffGate is the pure authorization decision for /admin/*, split out for
// unit tests. Returns (0, "") when access is allowed. Role is checked
// before TOTP so regular users see forbidden, while staff who have not
// finished 2FA setup see totp_setup_required.
func staffGate(role string, totpEnabled bool) (int, string) {
	if role != "moderator" && role != "admin" {
		return fiber.StatusForbidden, "forbidden"
	}
	if !totpEnabled {
		return fiber.StatusForbidden, "totp_setup_required"
	}
	return 0, ""
}

func (s *Service) requireStaff(c fiber.Ctx) error {
	p := auth.PrincipalFrom(c)
	if p == nil {
		return writeErr(c, fiber.StatusUnauthorized, "unauthorized", "Login required")
	}
	if status, code := staffGate(p.Role, p.TOTPEnabled); status != 0 {
		message := "Staff access required"
		if code == "totp_setup_required" {
			message = "Set up 2FA (TOTP) before using the admin panel"
		}
		return writeErr(c, status, code, message)
	}
	return c.Next()
}

// requireAdmin gates mutations (and system reads) to admins; moderators are
// read-only in this package except the verified badge. Runs after
// requireStaff, so TOTP is settled.
func (s *Service) requireAdmin(c fiber.Ctx) error {
	p := auth.PrincipalFrom(c)
	if p == nil || p.Role != "admin" {
		return writeErr(c, fiber.StatusForbidden, "forbidden", "Admin access required")
	}
	return c.Next()
}

// --- shared helpers (same shapes as posts/engagement) ---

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
// Lists order by created_at desc, id desc.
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

// pageParams parses limit/cursor query params. ok=false means the error
// response was already written.
func pageParams(c fiber.Ctx) (limit int, cur *cursor, ok bool) {
	limit = clampLimit(c.Query("limit"), 20)
	if raw := c.Query("cursor"); raw != "" {
		decoded, err := decodeCursor(raw)
		if err != nil {
			_ = writeErr(c, fiber.StatusBadRequest, "invalid_cursor", "Invalid cursor")
			return 0, nil, false
		}
		cur = &decoded
	}
	return limit, cur, true
}

// queryBuilder accumulates WHERE conditions with positional placeholders,
// the same pattern as posts.listPosts. Conditions use "?" for the value.
type queryBuilder struct {
	where []string
	args  []any
}

func (q *queryBuilder) add(cond string, val any) {
	q.args = append(q.args, val)
	q.where = append(q.where, strings.Replace(cond, "?", "$"+strconv.Itoa(len(q.args)), 1))
}

// addCursor appends the keyset condition for (created_at, id) desc order.
// createdAtCol is a trusted column expression from our own SQL, never input.
func (q *queryBuilder) addCursor(createdAtCol, idCol string, cur *cursor) {
	if cur == nil {
		return
	}
	q.args = append(q.args, time.Unix(0, cur.Nano).UTC(), cur.ID)
	n := len(q.args)
	q.where = append(q.where,
		"("+createdAtCol+", "+idCol+") < ($"+strconv.Itoa(n-1)+", $"+strconv.Itoa(n)+"::uuid)")
}

func (q *queryBuilder) whereClause() string {
	if len(q.where) == 0 {
		return ""
	}
	return "where " + strings.Join(q.where, " and ") + " "
}

// limitArg appends limit+1 (to detect a next page) and returns its SQL.
func (q *queryBuilder) limitArg(limit int) string {
	q.args = append(q.args, limit+1)
	return " limit $" + strconv.Itoa(len(q.args))
}

var likeEscaper = strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`)

// likePattern builds a contains-pattern with LIKE wildcards escaped; pair
// with `ilike $n escape '\'` in SQL.
func likePattern(search string) string {
	return "%" + likeEscaper.Replace(search) + "%"
}

// auditTx appends an audit_log row inside tx so the trail commits or rolls
// back with the change it describes. ip_hash stays null: auth hashes IPs
// with the encryption key, which this package does not hold, and a plain
// hash of an IPv4 address is reversible.
func auditTx(ctx context.Context, tx pgx.Tx, actorID, action, entityType, entityID string, metadata map[string]any) error {
	raw, err := json.Marshal(metadata)
	if err != nil {
		return err
	}
	_, err = tx.Exec(ctx, `
		insert into audit_log (actor_id, action, entity_type, entity_id, metadata)
		values ($1::uuid, $2, $3, $4, $5::jsonb)`,
		actorID, action, entityType, entityID, string(raw))
	return err
}

// moderationTx appends a moderation_actions row for the actions that
// table's enum covers (trainer/user status decisions).
func moderationTx(ctx context.Context, tx pgx.Tx, moderatorID, action, targetUserID, reason string) error {
	_, err := tx.Exec(ctx, `
		insert into moderation_actions (moderator_id, action, target_user_id, reason)
		values ($1::uuid, $2, $3::uuid, $4)`,
		moderatorID, action, targetUserID, reason)
	return err
}

// foundingFlag parses the optional founding-trainer flag from a request
// body. "founding" is the documented field; the two longer spellings are
// accepted as aliases. An empty body means false.
func foundingFlag(c fiber.Ctx) bool {
	var in struct {
		Founding          *bool `json:"founding"`
		FoundingTrainer   *bool `json:"founding_trainer"`
		IsFoundingTrainer *bool `json:"is_founding_trainer"`
	}
	if len(c.Body()) == 0 || !bindJSON(c, &in) {
		return false
	}
	for _, v := range []*bool{in.Founding, in.FoundingTrainer, in.IsFoundingTrainer} {
		if v != nil && *v {
			return true
		}
	}
	return false
}

// reasonField parses a required {reason} body, trimmed and length-capped.
// ok=false means the error response was already written.
func reasonField(c fiber.Ctx) (string, bool) {
	var in struct {
		Reason string `json:"reason"`
	}
	_ = bindJSON(c, &in)
	reason := strings.TrimSpace(in.Reason)
	if reason == "" {
		_ = writeErr(c, fiber.StatusBadRequest, "reason_required", "A reason is required")
		return "", false
	}
	if utf8.RuneCountInString(reason) > 1000 {
		_ = writeErr(c, fiber.StatusBadRequest, "invalid_input", "Reason is too long")
		return "", false
	}
	return reason, true
}

// --- stats ---

func zeroFilled(counts map[string]int64, keys ...string) map[string]int64 {
	if counts == nil {
		counts = map[string]int64{}
	}
	for _, k := range keys {
		if _, ok := counts[k]; !ok {
			counts[k] = 0
		}
	}
	return counts
}

func (s *Service) stats(c fiber.Ctx) error {
	var (
		usersTotal, trainersTotal, foundingTotal           int64
		pendingPosts, openReports, commentsTotal           int64
		pendingTrainerApps, usersToday, postsToday, views  int64
		usersByStatusRaw, usersByRoleRaw, postsByStatusRaw []byte
		reportsByStatusRaw, commentsByStatusRaw            []byte
	)
	// open_reports is the actionable queue: open + reviewing. The exact
	// split is in reports_by_status.
	err := s.pool.QueryRow(c.Context(), `
		select
		  (select count(*) from users),
		  coalesce((select jsonb_object_agg(status, n) from
		    (select status, count(*) as n from users group by status) t), '{}'::jsonb),
		  coalesce((select jsonb_object_agg(role, n) from
		    (select role, count(*) as n from users group by role) t), '{}'::jsonb),
		  (select count(*) from profiles where trainer_status = 'approved'),
		  (select count(*) from profiles where is_founding_trainer),
		  coalesce((select jsonb_object_agg(status, n) from
		    (select status, count(*) as n from posts where deleted_at is null group by status) t), '{}'::jsonb),
		  (select count(*) from posts where status = 'pending' and deleted_at is null),
		  coalesce((select jsonb_object_agg(status, n) from
		    (select status, count(*) as n from reports group by status) t), '{}'::jsonb),
		  (select count(*) from reports where status in ('open', 'reviewing')),
		  (select count(*) from comments),
		  coalesce((select jsonb_object_agg(status, n) from
		    (select status, count(*) as n from comments group by status) t), '{}'::jsonb),
		  (select count(*) from trainer_applications where status = 'pending'),
		  (select count(*) from users where created_at >= date_trunc('day', now())),
		  (select count(*) from posts where created_at >= date_trunc('day', now()) and deleted_at is null),
		  coalesce((select sum(view_count) from posts where deleted_at is null), 0)`).
		Scan(&usersTotal, &usersByStatusRaw, &usersByRoleRaw, &trainersTotal, &foundingTotal,
			&postsByStatusRaw, &pendingPosts, &reportsByStatusRaw, &openReports,
			&commentsTotal, &commentsByStatusRaw, &pendingTrainerApps,
			&usersToday, &postsToday, &views)
	if err != nil {
		return internalErr(c)
	}
	decode := func(raw []byte) map[string]int64 {
		out := map[string]int64{}
		_ = json.Unmarshal(raw, &out)
		return out
	}
	postsByStatus := zeroFilled(decode(postsByStatusRaw),
		"draft", "pending", "published", "rejected", "hidden")
	var postsTotal int64
	for _, n := range postsByStatus {
		postsTotal += n
	}
	return c.JSON(fiber.Map{
		"users_total":                  usersTotal,
		"users_by_status":              zeroFilled(decode(usersByStatusRaw), "active", "suspended", "banned", "deleted"),
		"users_by_role":                zeroFilled(decode(usersByRoleRaw), "user", "moderator", "admin"),
		"trainers_total":               trainersTotal,
		"founding_trainers_total":      foundingTotal,
		"posts_total":                  postsTotal,
		"posts_by_status":              postsByStatus,
		"pending_posts":                pendingPosts,
		"reports_by_status":            zeroFilled(decode(reportsByStatusRaw), "open", "reviewing", "resolved", "dismissed"),
		"open_reports":                 openReports,
		"comments_total":               commentsTotal,
		"comments_by_status":           zeroFilled(decode(commentsByStatusRaw), "visible", "hidden", "deleted"),
		"pending_trainer_applications": pendingTrainerApps,
		"users_today":                  usersToday,
		"posts_today":                  postsToday,
		"total_views":                  views,
	})
}

// --- admin post list (actions stay on /moderation/*) ---

var postStatuses = map[string]bool{
	"draft": true, "pending": true, "published": true, "rejected": true, "hidden": true,
}

type adminPost struct {
	ID              string     `json:"id"`
	Title           string     `json:"title"`
	Slug            string     `json:"slug"`
	Excerpt         string     `json:"excerpt"`
	Status          string     `json:"status"`
	IsFeatured      bool       `json:"is_featured"`
	IsAIGenerated   bool       `json:"is_ai_generated"`
	ViewCount       int64      `json:"view_count"`
	LikeCount       int64      `json:"like_count"`
	CommentCount    int64      `json:"comment_count"`
	RejectionReason *string    `json:"rejection_reason"`
	PublishedAt     *time.Time `json:"published_at"`
	CreatedAt       time.Time  `json:"created_at"`
	UpdatedAt       time.Time  `json:"updated_at"`
	Author          struct {
		ID          string `json:"id"`
		Username    string `json:"username"`
		DisplayName string `json:"display_name"`
		Email       string `json:"email"`
	} `json:"author"`
	Category struct {
		Name string `json:"name"`
		Slug string `json:"slug"`
	} `json:"category"`
}

func (s *Service) listPosts(c fiber.Ctx) error {
	limit, cur, ok := pageParams(c)
	if !ok {
		return nil
	}
	q := &queryBuilder{}
	q.where = append(q.where, "p.deleted_at is null")
	if status := c.Query("status"); status != "" {
		if !postStatuses[status] {
			return writeErr(c, fiber.StatusBadRequest, "invalid_status",
				"status must be draft, pending, published, rejected, or hidden")
		}
		q.add("p.status = ?", status)
	}
	if search := strings.TrimSpace(c.Query("search")); search != "" {
		if utf8.RuneCountInString(search) > 200 {
			return writeErr(c, fiber.StatusBadRequest, "invalid_input", "Search is too long")
		}
		q.add(`p.title ilike ? escape '\'`, likePattern(search))
	}
	q.addCursor("p.created_at", "p.id", cur)
	rows, err := s.pool.Query(c.Context(), `
		select p.id::text, p.title, p.slug, p.excerpt, p.status,
		  p.is_featured, p.is_ai_generated, p.view_count,
		  (select count(*) from post_likes pl where pl.post_id = p.id),
		  (select count(*) from comments cm where cm.post_id = p.id and cm.status = 'visible'),
		  p.rejection_reason, p.published_at, p.created_at, p.updated_at,
		  p.author_id::text, pr.username, pr.display_name, u.email,
		  cat.name, cat.slug
		from posts p
		join users u on u.id = p.author_id
		join profiles pr on pr.user_id = p.author_id
		join categories cat on cat.id = p.category_id `+
		q.whereClause()+`order by p.created_at desc, p.id desc`+q.limitArg(limit), q.args...)
	if err != nil {
		return internalErr(c)
	}
	defer rows.Close()
	items := []adminPost{}
	for rows.Next() {
		var v adminPost
		if err := rows.Scan(&v.ID, &v.Title, &v.Slug, &v.Excerpt, &v.Status,
			&v.IsFeatured, &v.IsAIGenerated, &v.ViewCount, &v.LikeCount, &v.CommentCount,
			&v.RejectionReason, &v.PublishedAt, &v.CreatedAt, &v.UpdatedAt,
			&v.Author.ID, &v.Author.Username, &v.Author.DisplayName, &v.Author.Email,
			&v.Category.Name, &v.Category.Slug); err != nil {
			return internalErr(c)
		}
		items = append(items, v)
	}
	if rows.Err() != nil {
		return internalErr(c)
	}
	next := ""
	if len(items) > limit {
		last := items[limit-1]
		items = items[:limit]
		next = encodeCursor(cursor{Nano: last.CreatedAt.UnixNano(), ID: last.ID})
	}
	return c.JSON(fiber.Map{"posts": items, "next_cursor": next})
}
