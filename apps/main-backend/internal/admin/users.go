package admin

import (
	"context"
	"errors"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/gofiber/fiber/v3"
	"github.com/jackc/pgx/v5"

	"github.com/Seizmann/VaboBD/apps/main-backend/internal/auth"
	"github.com/Seizmann/VaboBD/apps/main-backend/internal/email"
	"github.com/Seizmann/VaboBD/apps/main-backend/internal/notify"
)

// Role, trust level, Trainer status, and verified status are four
// independent axes (REQUIREMENT.md §4.1); each has its own endpoint below.
// Moderators can read users; every mutation here is admin-only except the
// verified badge, which admins and moderators both grant/revoke (owner
// decision 2026-12-24, see Register).

var (
	userRoles       = map[string]bool{"user": true, "moderator": true, "admin": true}
	userStatuses    = map[string]bool{"active": true, "suspended": true, "banned": true}
	trustLevels     = map[string]bool{"new": true, "trusted": true}
	trainerStatuses = map[string]bool{"none": true, "pending": true, "approved": true, "revoked": true}
)

// Note: users.status also allows 'deleted' in the schema, but deletion is a
// user/account-lifecycle action, not an admin toggle, so PATCH status only
// accepts active|suspended|banned.

type adminUser struct {
	ID                string     `json:"id"`
	Email             string     `json:"email"`
	EmailVerified     bool       `json:"email_verified"`
	EmailVerifiedAt   *time.Time `json:"email_verified_at"`
	Username          string     `json:"username"`
	DisplayName       string     `json:"display_name"`
	Bio               string     `json:"bio"`
	Role              string     `json:"role"`
	Status            string     `json:"status"`
	TrustLevel        string     `json:"trust_level"`
	TrainerStatus     string     `json:"trainer_status"`
	IsFoundingTrainer bool       `json:"is_founding_trainer"`
	IsVerified        bool       `json:"is_verified"`
	VerifiedAt        *time.Time `json:"verified_at"`
	IsOfficial        bool       `json:"is_official"`
	TOTPEnabled       bool       `json:"totp_enabled"`
	ApprovedPostCount int        `json:"approved_post_count"`
	LastLoginAt       *time.Time `json:"last_login_at"`
	CreatedAt         time.Time  `json:"created_at"`
	UpdatedAt         time.Time  `json:"updated_at"`

	totpEnc *string // never serialized; TOTPEnabled is derived from it
}

const adminUserSelect = `
select u.id::text, u.email, u.email_verified_at, u.role, u.status,
  u.is_official, u.totp_secret_encrypted, u.last_login_at, u.created_at, u.updated_at,
  p.username, p.display_name, p.bio, p.trainer_status, p.is_founding_trainer,
  p.is_verified, p.verified_at, p.trust_level, p.approved_post_count
from users u join profiles p on p.user_id = u.id `

func (s *Service) scanAdminUser(row pgx.Row) (*adminUser, error) {
	var v adminUser
	err := row.Scan(&v.ID, &v.Email, &v.EmailVerifiedAt, &v.Role, &v.Status,
		&v.IsOfficial, &v.totpEnc, &v.LastLoginAt, &v.CreatedAt, &v.UpdatedAt,
		&v.Username, &v.DisplayName, &v.Bio, &v.TrainerStatus, &v.IsFoundingTrainer,
		&v.IsVerified, &v.VerifiedAt, &v.TrustLevel, &v.ApprovedPostCount)
	if err != nil {
		return nil, err
	}
	v.EmailVerified = v.EmailVerifiedAt != nil
	// Accurate active-vs-pending check via auth (presence of an encrypted
	// secret alone would also match an unconfirmed setup).
	v.TOTPEnabled = s.auth.TOTPEnabled(v.totpEnc)
	return &v, nil
}

func (s *Service) userByID(ctx context.Context, id string) (*adminUser, error) {
	return s.scanAdminUser(s.pool.QueryRow(ctx, adminUserSelect+`where u.id = $1::uuid`, id))
}

// targetUser validates the :id param and loads the user. ok=false means the
// error response was already written.
func (s *Service) targetUser(c fiber.Ctx) (*adminUser, bool) {
	id := c.Params("id")
	if !validUUID(id) {
		_ = notFound(c)
		return nil, false
	}
	user, err := s.userByID(c.Context(), id)
	if errors.Is(err, pgx.ErrNoRows) {
		_ = notFound(c)
		return nil, false
	}
	if err != nil {
		_ = internalErr(c)
		return nil, false
	}
	return user, true
}

func (s *Service) listUsers(c fiber.Ctx) error {
	limit, cur, ok := pageParams(c)
	if !ok {
		return nil
	}
	q := &queryBuilder{}
	if search := strings.TrimSpace(c.Query("search")); search != "" {
		if utf8.RuneCountInString(search) > 200 {
			return writeErr(c, fiber.StatusBadRequest, "invalid_input", "Search is too long")
		}
		pattern := likePattern(search)
		// One placeholder reused for the three columns.
		q.args = append(q.args, pattern)
		n := "$" + strconv.Itoa(len(q.args))
		q.where = append(q.where, `(p.username ilike `+n+` escape '\'
			or u.email ilike `+n+` escape '\'
			or p.display_name ilike `+n+` escape '\')`)
	}
	for _, filter := range []struct {
		param, column string
		allowed       map[string]bool
	}{
		{"role", "u.role", userRoles},
		{"status", "u.status", map[string]bool{"active": true, "suspended": true, "banned": true, "deleted": true}},
		{"trust_level", "p.trust_level", trustLevels},
		{"trainer_status", "p.trainer_status", trainerStatuses},
	} {
		if v := c.Query(filter.param); v != "" {
			if !filter.allowed[v] {
				return writeErr(c, fiber.StatusBadRequest, "invalid_"+filter.param,
					"Unknown "+filter.param+" filter")
			}
			q.add(filter.column+" = ?", v)
		}
	}
	q.addCursor("u.created_at", "u.id", cur)
	rows, err := s.pool.Query(c.Context(),
		adminUserSelect+q.whereClause()+`order by u.created_at desc, u.id desc`+q.limitArg(limit),
		q.args...)
	if err != nil {
		return internalErr(c)
	}
	defer rows.Close()
	items := []adminUser{}
	for rows.Next() {
		user, err := s.scanAdminUser(rows)
		if err != nil {
			return internalErr(c)
		}
		items = append(items, *user)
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
	return c.JSON(fiber.Map{"users": items, "next_cursor": next})
}

func (s *Service) getUser(c fiber.Ctx) error {
	user, ok := s.targetUser(c)
	if !ok {
		return nil
	}
	var posts, publishedPosts, comments, reportsReceived int64
	err := s.pool.QueryRow(c.Context(), `
		select
		  (select count(*) from posts where author_id = $1::uuid and deleted_at is null),
		  (select count(*) from posts where author_id = $1::uuid and status = 'published' and deleted_at is null),
		  (select count(*) from comments where author_id = $1::uuid),
		  (select count(*) from reports where target_user_id = $1::uuid)`, user.ID).
		Scan(&posts, &publishedPosts, &comments, &reportsReceived)
	if err != nil {
		return internalErr(c)
	}
	return c.JSON(fiber.Map{
		"user": user,
		"counts": fiber.Map{
			"posts":            posts,
			"published_posts":  publishedPosts,
			"comments":         comments,
			"reports_received": reportsReceived,
		},
	})
}

// roleChangeError is the pure guard for PATCH role. Returns (0, "") when
// allowed. An admin cannot demote themselves, and the last remaining admin
// cannot be demoted (defense in depth: with a different actor there is
// always at least the actor, but the check also covers races — the handler
// locks all admin rows before counting).
func roleChangeError(actorID, targetID, currentRole, newRole string, adminCount int64) (int, string) {
	if currentRole == "admin" && newRole != "admin" {
		if actorID == targetID {
			return fiber.StatusForbidden, "cannot_demote_self"
		}
		if adminCount <= 1 {
			return fiber.StatusConflict, "last_admin"
		}
	}
	return 0, ""
}

func (s *Service) patchUserRole(c fiber.Ctx) error {
	actor := auth.PrincipalFrom(c)
	var in struct {
		Role string `json:"role"`
	}
	if !bindJSON(c, &in) || !userRoles[in.Role] {
		return writeErr(c, fiber.StatusBadRequest, "invalid_role",
			"role must be user, moderator, or admin")
	}
	target, ok := s.targetUser(c)
	if !ok {
		return nil
	}
	ctx := c.Context()
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return internalErr(c)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	// Lock the target, and — when demoting an admin — every admin row, so
	// two concurrent demotions cannot both pass the last-admin check.
	var currentRole string
	if err := tx.QueryRow(ctx,
		`select role from users where id = $1::uuid for update`, target.ID).Scan(&currentRole); err != nil {
		return internalErr(c)
	}
	var adminCount int64 = 2 // only consulted when demoting an admin
	if currentRole == "admin" && in.Role != "admin" {
		rows, err := tx.Query(ctx, `select id from users where role = 'admin' for update`)
		if err != nil {
			return internalErr(c)
		}
		adminCount = 0
		for rows.Next() {
			adminCount++
		}
		rows.Close()
		if rows.Err() != nil {
			return internalErr(c)
		}
	}
	if status, code := roleChangeError(actor.ID, target.ID, currentRole, in.Role, adminCount); status != 0 {
		message := "Cannot demote the last admin"
		if code == "cannot_demote_self" {
			message = "You cannot demote yourself"
		}
		return writeErr(c, status, code, message)
	}
	if _, err := tx.Exec(ctx,
		`update users set role = $2, updated_at = now() where id = $1::uuid`,
		target.ID, in.Role); err != nil {
		return internalErr(c)
	}
	if err := auditTx(ctx, tx, actor.ID, "user.role_changed", "user", target.ID,
		map[string]any{"from": currentRole, "to": in.Role, "username": target.Username}); err != nil {
		return internalErr(c)
	}
	if err := tx.Commit(ctx); err != nil {
		return internalErr(c)
	}
	updated, err := s.userByID(ctx, target.ID)
	if err != nil {
		return internalErr(c)
	}
	return c.JSON(fiber.Map{"user": updated})
}

// statusChangeError guards PATCH status: an admin cannot suspend/ban
// themselves (instant lockout; another admin can still act on them).
func statusChangeError(actorID, targetID, newStatus string) (int, string) {
	if actorID == targetID && newStatus != "active" {
		return fiber.StatusForbidden, "cannot_change_own_status"
	}
	return 0, ""
}

func (s *Service) patchUserStatus(c fiber.Ctx) error {
	actor := auth.PrincipalFrom(c)
	var in struct {
		Status string `json:"status"`
	}
	if !bindJSON(c, &in) || !userStatuses[in.Status] {
		return writeErr(c, fiber.StatusBadRequest, "invalid_status",
			"status must be active, suspended, or banned")
	}
	target, ok := s.targetUser(c)
	if !ok {
		return nil
	}
	if status, code := statusChangeError(actor.ID, target.ID, in.Status); status != 0 {
		return writeErr(c, status, code, "You cannot suspend or ban yourself")
	}
	ctx := c.Context()
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return internalErr(c)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	var currentStatus string
	if err := tx.QueryRow(ctx,
		`select status from users where id = $1::uuid for update`, target.ID).Scan(&currentStatus); err != nil {
		return internalErr(c)
	}
	if _, err := tx.Exec(ctx,
		`update users set status = $2, updated_at = now() where id = $1::uuid`,
		target.ID, in.Status); err != nil {
		return internalErr(c)
	}
	if in.Status != "active" {
		// Cut live sessions immediately; requireAuth also rejects
		// non-active accounts, this makes revocation explicit/permanent
		// even if the account is later reactivated.
		if _, err := tx.Exec(ctx,
			`update sessions set revoked_at = now() where user_id = $1::uuid and revoked_at is null`,
			target.ID); err != nil {
			return internalErr(c)
		}
	}
	action := ""
	switch {
	case in.Status == "suspended":
		action = "user_suspended"
	case in.Status == "banned":
		action = "user_banned"
	case in.Status == "active" && currentStatus != "active":
		action = "user_unbanned"
	}
	if action != "" {
		if err := moderationTx(ctx, tx, actor.ID, action, target.ID, ""); err != nil {
			return internalErr(c)
		}
	}
	if err := auditTx(ctx, tx, actor.ID, "user.status_changed", "user", target.ID,
		map[string]any{"from": currentStatus, "to": in.Status, "username": target.Username}); err != nil {
		return internalErr(c)
	}
	if err := tx.Commit(ctx); err != nil {
		return internalErr(c)
	}
	updated, err := s.userByID(ctx, target.ID)
	if err != nil {
		return internalErr(c)
	}
	return c.JSON(fiber.Map{"user": updated})
}

func (s *Service) patchUserTrustLevel(c fiber.Ctx) error {
	actor := auth.PrincipalFrom(c)
	var in struct {
		TrustLevel string `json:"trust_level"`
	}
	if !bindJSON(c, &in) || !trustLevels[in.TrustLevel] {
		return writeErr(c, fiber.StatusBadRequest, "invalid_trust_level",
			"trust_level must be new or trusted")
	}
	target, ok := s.targetUser(c)
	if !ok {
		return nil
	}
	ctx := c.Context()
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return internalErr(c)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	var current string
	if err := tx.QueryRow(ctx,
		`select trust_level from profiles where user_id = $1::uuid for update`, target.ID).Scan(&current); err != nil {
		return internalErr(c)
	}
	if _, err := tx.Exec(ctx,
		`update profiles set trust_level = $2, updated_at = now() where user_id = $1::uuid`,
		target.ID, in.TrustLevel); err != nil {
		return internalErr(c)
	}
	if err := auditTx(ctx, tx, actor.ID, "user.trust_level_changed", "user", target.ID,
		map[string]any{"from": current, "to": in.TrustLevel, "username": target.Username}); err != nil {
		return internalErr(c)
	}
	if err := tx.Commit(ctx); err != nil {
		return internalErr(c)
	}
	updated, err := s.userByID(ctx, target.ID)
	if err != nil {
		return internalErr(c)
	}
	return c.JSON(fiber.Map{"user": updated})
}

// grantTrainerBadge sets trainer_status=approved directly (outside the
// application queue). Body: {"founding": true} also sets the permanent
// Founding Trainer badge (§4.3). founding=false/absent never clears an
// existing founding badge. A pending application for the user is closed as
// approved so the queue stays consistent.
func (s *Service) grantTrainerBadge(c fiber.Ctx) error {
	actor := auth.PrincipalFrom(c)
	target, ok := s.targetUser(c)
	if !ok {
		return nil
	}
	founding := foundingFlag(c)
	ctx := c.Context()
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return internalErr(c)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	var currentStatus string
	var currentFounding bool
	if err := tx.QueryRow(ctx,
		`select trainer_status, is_founding_trainer from profiles where user_id = $1::uuid for update`,
		target.ID).Scan(&currentStatus, &currentFounding); err != nil {
		return internalErr(c)
	}
	if _, err := tx.Exec(ctx, `
		update profiles set trainer_status = 'approved',
		  is_founding_trainer = is_founding_trainer or $2, updated_at = now()
		where user_id = $1::uuid`, target.ID, founding); err != nil {
		return internalErr(c)
	}
	if _, err := tx.Exec(ctx, `
		update trainer_applications
		set status = 'approved', reviewed_by = $2::uuid, reviewed_at = now(), updated_at = now()
		where user_id = $1::uuid and status = 'pending'`, target.ID, actor.ID); err != nil {
		return internalErr(c)
	}
	if err := moderationTx(ctx, tx, actor.ID, "trainer_approved", target.ID, ""); err != nil {
		return internalErr(c)
	}
	if err := auditTx(ctx, tx, actor.ID, "user.trainer_badge_granted", "user", target.ID,
		map[string]any{
			"from": currentStatus, "to": "approved",
			"founding": currentFounding || founding, "username": target.Username,
		}); err != nil {
		return internalErr(c)
	}
	if err := tx.Commit(ctx); err != nil {
		return internalErr(c)
	}
	notify.Notify(ctx, s.pool, target.ID, actor.ID, "trainer_approved", nil, nil,
		map[string]any{"founding": currentFounding || founding})
	email.Enqueue(ctx, s.pool, target.ID, "trainer_approved",
		map[string]any{"founding": currentFounding || founding})
	updated, err := s.userByID(ctx, target.ID)
	if err != nil {
		return internalErr(c)
	}
	return c.JSON(fiber.Map{"user": updated})
}

// revokeTrainerBadge sets trainer_status=revoked. is_founding_trainer is
// preserved: the founding badge is permanent (§4.3) and re-granting the
// Trainer badge restores it; display should require approved status.
func (s *Service) revokeTrainerBadge(c fiber.Ctx) error {
	actor := auth.PrincipalFrom(c)
	target, ok := s.targetUser(c)
	if !ok {
		return nil
	}
	ctx := c.Context()
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return internalErr(c)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	var currentStatus string
	if err := tx.QueryRow(ctx,
		`select trainer_status from profiles where user_id = $1::uuid for update`,
		target.ID).Scan(&currentStatus); err != nil {
		return internalErr(c)
	}
	if _, err := tx.Exec(ctx,
		`update profiles set trainer_status = 'revoked', updated_at = now() where user_id = $1::uuid`,
		target.ID); err != nil {
		return internalErr(c)
	}
	if err := moderationTx(ctx, tx, actor.ID, "trainer_revoked", target.ID, ""); err != nil {
		return internalErr(c)
	}
	if err := auditTx(ctx, tx, actor.ID, "user.trainer_badge_revoked", "user", target.ID,
		map[string]any{"from": currentStatus, "to": "revoked", "username": target.Username}); err != nil {
		return internalErr(c)
	}
	if err := tx.Commit(ctx); err != nil {
		return internalErr(c)
	}
	notify.Notify(ctx, s.pool, target.ID, actor.ID, "trainer_revoked", nil, nil, nil)
	updated, err := s.userByID(ctx, target.ID)
	if err != nil {
		return internalErr(c)
	}
	return c.JSON(fiber.Map{"user": updated})
}

// grantVerifiedBadge / revokeVerifiedBadge manage the green verified badge
// (REQUIREMENT §4.1/§4.4, owner decision 2026-12-24). Unlike every other
// user mutation here, both admins AND moderators may perform them — the
// staff gate (role + mandatory TOTP) in Register is the authorization.
// The badge is recognition only and grants no privilege. Grant/revoke are
// idempotent: repeating the current state returns the user unchanged with
// no duplicate audit row or notification, and a repeat grant keeps the
// original verified_by/verified_at accountability record.
func (s *Service) grantVerifiedBadge(c fiber.Ctx) error {
	return s.setVerifiedBadge(c, true)
}

func (s *Service) revokeVerifiedBadge(c fiber.Ctx) error {
	return s.setVerifiedBadge(c, false)
}

func (s *Service) setVerifiedBadge(c fiber.Ctx, grant bool) error {
	actor := auth.PrincipalFrom(c)
	target, ok := s.targetUser(c)
	if !ok {
		return nil
	}
	ctx := c.Context()
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return internalErr(c)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	var current bool
	if err := tx.QueryRow(ctx,
		`select is_verified from profiles where user_id = $1::uuid for update`,
		target.ID).Scan(&current); err != nil {
		return internalErr(c)
	}
	changed := current != grant
	if changed {
		if grant {
			_, err = tx.Exec(ctx, `
				update profiles
				set is_verified = true, verified_at = now(), verified_by = $2::uuid,
				    updated_at = now()
				where user_id = $1::uuid`, target.ID, actor.ID)
		} else {
			_, err = tx.Exec(ctx, `
				update profiles
				set is_verified = false, verified_at = null, verified_by = null,
				    updated_at = now()
				where user_id = $1::uuid`, target.ID)
		}
		if err != nil {
			return internalErr(c)
		}
		action := "user.verified_badge_revoked"
		if grant {
			action = "user.verified_badge_granted"
		}
		if err := auditTx(ctx, tx, actor.ID, action, "user", target.ID,
			map[string]any{"from": current, "to": grant, "username": target.Username}); err != nil {
			return internalErr(c)
		}
	}
	if err := tx.Commit(ctx); err != nil {
		return internalErr(c)
	}
	if changed {
		typ := "verification_removed"
		if grant {
			typ = "account_verified"
		}
		notify.Notify(ctx, s.pool, target.ID, actor.ID, typ, nil, nil, nil)
	}
	updated, err := s.userByID(ctx, target.ID)
	if err != nil {
		return internalErr(c)
	}
	return c.JSON(fiber.Map{"user": updated})
}
