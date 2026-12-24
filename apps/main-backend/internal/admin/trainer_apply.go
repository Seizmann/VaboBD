package admin

// User-facing Trainer application (step 17 hardening): the apply side of
// the queue the admin endpoints in trainer.go review. Lives in this
// package because it owns trainer_applications; the routes are
// /api/v1/me/* (any verified user), NOT staff routes.
//
// Rules: verified email required; message 20-2000 chars; optional
// sample_post_id must be the applicant's own post; one pending
// application at a time (also a partial unique index); an already
// approved Trainer cannot re-apply. Applying sets
// profiles.trainer_status='pending' (from 'none' or 'revoked') and
// notifies every active admin in-app, in the same transaction.

import (
	"encoding/json"
	"errors"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/gofiber/fiber/v3"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/Seizmann/VaboBD/apps/main-backend/internal/auth"
)

const (
	trainerMessageMinRunes = 20
	trainerMessageMaxRunes = 2000
)

// myTrainerApplication is the applicant's own view of an application.
type myTrainerApplication struct {
	ID           string     `json:"id"`
	Status       string     `json:"status"`
	Message      string     `json:"message"`
	SamplePostID *string    `json:"sample_post_id"`
	ReviewReason *string    `json:"review_reason"`
	ReviewedAt   *time.Time `json:"reviewed_at"`
	CreatedAt    time.Time  `json:"created_at"`
	UpdatedAt    time.Time  `json:"updated_at"`
}

const myTrainerApplicationSelect = `
select id::text, status, message, sample_post_id::text,
  review_reason, reviewed_at, created_at, updated_at
from trainer_applications `

func scanMyTrainerApplication(row pgx.Row) (*myTrainerApplication, error) {
	var v myTrainerApplication
	err := row.Scan(&v.ID, &v.Status, &v.Message, &v.SamplePostID,
		&v.ReviewReason, &v.ReviewedAt, &v.CreatedAt, &v.UpdatedAt)
	if err != nil {
		return nil, err
	}
	return &v, nil
}

// applyTrainer: POST /api/v1/me/trainer-application
// {message, sample_post_id?} -> 201 {application}.
func (s *Service) applyTrainer(c fiber.Ctx) error {
	p := auth.PrincipalFrom(c)
	if !p.EmailVerified {
		return writeErr(c, fiber.StatusForbidden, "email_not_verified",
			"Verify your email before applying to become a Trainer")
	}
	var in struct {
		Message      string  `json:"message"`
		SamplePostID *string `json:"sample_post_id"`
	}
	if !bindJSON(c, &in) {
		return writeErr(c, fiber.StatusBadRequest, "invalid_input", "Invalid JSON body")
	}
	message := strings.TrimSpace(in.Message)
	if n := utf8.RuneCountInString(message); n < trainerMessageMinRunes || n > trainerMessageMaxRunes {
		return writeErr(c, fiber.StatusBadRequest, "invalid_input",
			"message must be 20-2000 characters")
	}
	samplePostID := ""
	if in.SamplePostID != nil && strings.TrimSpace(*in.SamplePostID) != "" {
		samplePostID = strings.TrimSpace(*in.SamplePostID)
		if !validUUID(samplePostID) {
			return writeErr(c, fiber.StatusBadRequest, "invalid_sample_post",
				"sample_post_id must be one of your own posts")
		}
	}

	ctx := c.Context()
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return internalErr(c)
	}
	defer func() { _ = tx.Rollback(ctx) }()

	// Lock the profile row: serializes concurrent applications and the
	// trainer_status transition.
	var trainerStatus string
	err = tx.QueryRow(ctx, `
		select trainer_status from profiles where user_id = $1::uuid for update`,
		p.ID).Scan(&trainerStatus)
	if errors.Is(err, pgx.ErrNoRows) {
		return internalErr(c)
	}
	if err != nil {
		return internalErr(c)
	}
	if trainerStatus == "approved" {
		return writeErr(c, fiber.StatusConflict, "already_trainer",
			"You are already a Trainer")
	}

	var pendingID string
	err = tx.QueryRow(ctx, `
		select id::text from trainer_applications
		where user_id = $1::uuid and status = 'pending' limit 1`, p.ID).Scan(&pendingID)
	if err == nil {
		return writeErr(c, fiber.StatusConflict, "application_pending",
			"You already have a pending Trainer application")
	}
	if !errors.Is(err, pgx.ErrNoRows) {
		return internalErr(c)
	}

	if samplePostID != "" {
		var own bool
		err := tx.QueryRow(ctx, `
			select exists(
			  select 1 from posts
			  where id = $1::uuid and author_id = $2::uuid)`,
			samplePostID, p.ID).Scan(&own)
		if err != nil {
			return internalErr(c)
		}
		if !own {
			return writeErr(c, fiber.StatusBadRequest, "invalid_sample_post",
				"sample_post_id must be one of your own posts")
		}
	}

	var applicationID string
	err = tx.QueryRow(ctx, `
		insert into trainer_applications (user_id, message, sample_post_id)
		values ($1::uuid, $2, nullif($3, '')::uuid)
		returning id::text`, p.ID, message, samplePostID).Scan(&applicationID)
	if isUniqueViolation(err) {
		// Lost a race against the one-pending partial unique index.
		return writeErr(c, fiber.StatusConflict, "application_pending",
			"You already have a pending Trainer application")
	}
	if err != nil {
		return internalErr(c)
	}
	if _, err := tx.Exec(ctx, `
		update profiles set trainer_status = 'pending', updated_at = now()
		where user_id = $1::uuid and trainer_status in ('none', 'revoked', 'pending')`,
		p.ID); err != nil {
		return internalErr(c)
	}
	if err := auditTx(ctx, tx, p.ID, "trainer_application.submitted",
		"trainer_application", applicationID,
		map[string]any{"sample_post_id": samplePostID}); err != nil {
		return internalErr(c)
	}
	// Notify every active admin (except the applicant) in the same
	// transaction, so a committed application is never unannounced.
	payload, err := json.Marshal(map[string]any{
		"application_id": applicationID,
		"username":       p.Username,
	})
	if err != nil {
		return internalErr(c)
	}
	if _, err := tx.Exec(ctx, `
		insert into notifications (user_id, type, actor_id, payload)
		select id, 'trainer_application_submitted', $1::uuid, $2::jsonb
		from users
		where role = 'admin' and status = 'active' and deleted_at is null
		  and id <> $1::uuid`, p.ID, string(payload)); err != nil {
		return internalErr(c)
	}

	application, err := scanMyTrainerApplication(tx.QueryRow(ctx,
		myTrainerApplicationSelect+`where id = $1::uuid`, applicationID))
	if err != nil {
		return internalErr(c)
	}
	if err := tx.Commit(ctx); err != nil {
		return internalErr(c)
	}
	return c.Status(fiber.StatusCreated).JSON(fiber.Map{"application": application})
}

// myTrainerApplicationStatus: GET /api/v1/me/trainer-application ->
// {application: {...latest...}} or {application: null} when the user
// has never applied (a normal state for the apply page, not an error).
func (s *Service) myTrainerApplicationStatus(c fiber.Ctx) error {
	p := auth.PrincipalFrom(c)
	application, err := scanMyTrainerApplication(s.pool.QueryRow(c.Context(),
		myTrainerApplicationSelect+`
		where user_id = $1::uuid
		order by created_at desc, id desc limit 1`, p.ID))
	if errors.Is(err, pgx.ErrNoRows) {
		return c.JSON(fiber.Map{"application": nil})
	}
	if err != nil {
		return internalErr(c)
	}
	return c.JSON(fiber.Map{"application": application})
}

func isUniqueViolation(err error) bool {
	var pgErr *pgconn.PgError
	return errors.As(err, &pgErr) && pgErr.Code == "23505"
}
