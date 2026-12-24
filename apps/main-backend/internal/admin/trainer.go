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

// Trainer applications: admin review side. Users apply through
// POST /api/v1/me/trainer-application (trainer_apply.go), which creates
// the pending row and sets profiles.trainer_status='pending'. Approving
// sets trainer_status='approved'; rejecting returns a pending profile to
// 'none' (an already-approved Trainer is never stripped by rejecting a
// stray application).

var applicationStatuses = map[string]bool{"pending": true, "approved": true, "rejected": true}

type trainerApplication struct {
	ID           string  `json:"id"`
	UserID       string  `json:"user_id"`
	Status       string  `json:"status"`
	Message      string  `json:"message"`
	SamplePostID *string `json:"sample_post_id"`
	// Sample post summary for the reviewer (null when no sample or the
	// post was deleted).
	SamplePostSlug   *string    `json:"sample_post_slug"`
	SamplePostTitle  *string    `json:"sample_post_title"`
	SamplePostStatus *string    `json:"sample_post_status"`
	ReviewedBy       *string    `json:"reviewed_by"`
	ReviewReason     *string    `json:"review_reason"`
	ReviewedAt       *time.Time `json:"reviewed_at"`
	CreatedAt        time.Time  `json:"created_at"`
	UpdatedAt        time.Time  `json:"updated_at"`
	User             struct {
		Username          string `json:"username"`
		DisplayName       string `json:"display_name"`
		Email             string `json:"email"`
		TrainerStatus     string `json:"trainer_status"`
		IsFoundingTrainer bool   `json:"is_founding_trainer"`
	} `json:"user"`
}

const trainerApplicationSelect = `
select ta.id::text, ta.user_id::text, ta.status, ta.message,
  ta.sample_post_id::text, sp.slug, sp.title, sp.status,
  ta.reviewed_by::text, ta.review_reason, ta.reviewed_at, ta.created_at, ta.updated_at,
  p.username, p.display_name, u.email, p.trainer_status, p.is_founding_trainer
from trainer_applications ta
join users u on u.id = ta.user_id
join profiles p on p.user_id = ta.user_id
left join posts sp on sp.id = ta.sample_post_id `

func scanTrainerApplication(row pgx.Row) (*trainerApplication, error) {
	var v trainerApplication
	err := row.Scan(&v.ID, &v.UserID, &v.Status, &v.Message,
		&v.SamplePostID, &v.SamplePostSlug, &v.SamplePostTitle, &v.SamplePostStatus,
		&v.ReviewedBy, &v.ReviewReason, &v.ReviewedAt, &v.CreatedAt, &v.UpdatedAt,
		&v.User.Username, &v.User.DisplayName, &v.User.Email,
		&v.User.TrainerStatus, &v.User.IsFoundingTrainer)
	if err != nil {
		return nil, err
	}
	return &v, nil
}

func (s *Service) applicationByID(ctx context.Context, id string) (*trainerApplication, error) {
	return scanTrainerApplication(s.pool.QueryRow(ctx,
		trainerApplicationSelect+`where ta.id = $1::uuid`, id))
}

func (s *Service) listTrainerApplications(c fiber.Ctx) error {
	limit, cur, ok := pageParams(c)
	if !ok {
		return nil
	}
	status := c.Query("status", "pending")
	if !applicationStatuses[status] {
		return writeErr(c, fiber.StatusBadRequest, "invalid_status",
			"status must be pending, approved, or rejected")
	}
	q := &queryBuilder{}
	q.add("ta.status = ?", status)
	if search := strings.TrimSpace(c.Query("search")); search != "" {
		if utf8.RuneCountInString(search) > 200 {
			return writeErr(c, fiber.StatusBadRequest, "invalid_input", "Search is too long")
		}
		q.args = append(q.args, likePattern(search))
		n := "$" + strconv.Itoa(len(q.args))
		q.where = append(q.where, `(p.username ilike `+n+` escape '\'
			or u.email ilike `+n+` escape '\')`)
	}
	q.addCursor("ta.created_at", "ta.id", cur)
	rows, err := s.pool.Query(c.Context(),
		trainerApplicationSelect+q.whereClause()+
			`order by ta.created_at desc, ta.id desc`+q.limitArg(limit), q.args...)
	if err != nil {
		return internalErr(c)
	}
	defer rows.Close()
	items := []trainerApplication{}
	for rows.Next() {
		app, err := scanTrainerApplication(rows)
		if err != nil {
			return internalErr(c)
		}
		items = append(items, *app)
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
	return c.JSON(fiber.Map{"applications": items, "next_cursor": next})
}

// pendingApplication locks the application row inside tx and verifies it is
// still pending. Returns the applicant's user ID; ok=false means the error
// response was already written.
func (s *Service) pendingApplication(c fiber.Ctx, tx pgx.Tx) (userID string, ok bool) {
	id := c.Params("id")
	if !validUUID(id) {
		_ = notFound(c)
		return "", false
	}
	var status string
	err := tx.QueryRow(c.Context(),
		`select user_id::text, status from trainer_applications where id = $1::uuid for update`,
		id).Scan(&userID, &status)
	if errors.Is(err, pgx.ErrNoRows) {
		_ = notFound(c)
		return "", false
	}
	if err != nil {
		_ = internalErr(c)
		return "", false
	}
	if status != "pending" {
		_ = writeErr(c, fiber.StatusConflict, "invalid_state",
			"Only pending applications can be reviewed")
		return "", false
	}
	return userID, true
}

// approveTrainerApplication approves a pending application. Body may carry
// {"founding": true} to also grant the permanent Founding Trainer badge.
func (s *Service) approveTrainerApplication(c fiber.Ctx) error {
	actor := auth.PrincipalFrom(c)
	founding := foundingFlag(c)
	ctx := c.Context()
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return internalErr(c)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	applicantID, ok := s.pendingApplication(c, tx)
	if !ok {
		return nil
	}
	appID := c.Params("id")
	if _, err := tx.Exec(ctx, `
		update trainer_applications
		set status = 'approved', reviewed_by = $2::uuid, review_reason = null,
		  reviewed_at = now(), updated_at = now()
		where id = $1::uuid`, appID, actor.ID); err != nil {
		return internalErr(c)
	}
	var currentFounding bool
	if err := tx.QueryRow(ctx, `
		update profiles set trainer_status = 'approved',
		  is_founding_trainer = is_founding_trainer or $2, updated_at = now()
		where user_id = $1::uuid
		returning is_founding_trainer`, applicantID, founding).Scan(&currentFounding); err != nil {
		return internalErr(c)
	}
	if err := moderationTx(ctx, tx, actor.ID, "trainer_approved", applicantID, ""); err != nil {
		return internalErr(c)
	}
	if err := auditTx(ctx, tx, actor.ID, "trainer_application.approved",
		"trainer_application", appID,
		map[string]any{"user_id": applicantID, "founding": currentFounding}); err != nil {
		return internalErr(c)
	}
	if err := tx.Commit(ctx); err != nil {
		return internalErr(c)
	}
	notify.Notify(ctx, s.pool, applicantID, actor.ID, "trainer_approved", nil, nil,
		map[string]any{"founding": currentFounding})
	email.Enqueue(ctx, s.pool, applicantID, "trainer_approved",
		map[string]any{"founding": currentFounding})
	updated, err := s.applicationByID(ctx, appID)
	if err != nil {
		return internalErr(c)
	}
	return c.JSON(fiber.Map{"application": updated})
}

// rejectTrainerApplication rejects a pending application with a required
// {reason}, shown to the applicant via notification.
func (s *Service) rejectTrainerApplication(c fiber.Ctx) error {
	actor := auth.PrincipalFrom(c)
	reason, ok := reasonField(c)
	if !ok {
		return nil
	}
	ctx := c.Context()
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return internalErr(c)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	applicantID, ok := s.pendingApplication(c, tx)
	if !ok {
		return nil
	}
	appID := c.Params("id")
	if _, err := tx.Exec(ctx, `
		update trainer_applications
		set status = 'rejected', reviewed_by = $2::uuid, review_reason = $3,
		  reviewed_at = now(), updated_at = now()
		where id = $1::uuid`, appID, actor.ID, reason); err != nil {
		return internalErr(c)
	}
	// Pending profile goes back to none; approved/revoked stay untouched.
	if _, err := tx.Exec(ctx, `
		update profiles set trainer_status = 'none', updated_at = now()
		where user_id = $1::uuid and trainer_status = 'pending'`, applicantID); err != nil {
		return internalErr(c)
	}
	if err := moderationTx(ctx, tx, actor.ID, "trainer_rejected", applicantID, reason); err != nil {
		return internalErr(c)
	}
	if err := auditTx(ctx, tx, actor.ID, "trainer_application.rejected",
		"trainer_application", appID,
		map[string]any{"user_id": applicantID, "reason": reason}); err != nil {
		return internalErr(c)
	}
	if err := tx.Commit(ctx); err != nil {
		return internalErr(c)
	}
	notify.Notify(ctx, s.pool, applicantID, actor.ID, "trainer_rejected", nil, nil,
		map[string]any{"reason": reason})
	email.Enqueue(ctx, s.pool, applicantID, "trainer_rejected",
		map[string]any{"reason": reason})
	updated, err := s.applicationByID(ctx, appID)
	if err != nil {
		return internalErr(c)
	}
	return c.JSON(fiber.Map{"application": updated})
}
