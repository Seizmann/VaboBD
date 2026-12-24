// Package email is the transactional email outbox worker (REQUIREMENT.md
// §11): producers enqueue rows into email_outbox, the worker renders Bangla
// templates and sends through Brevo. Provider downtime never loses mail —
// rows retry with backoff. Without BREVO_API_KEY the worker is disabled and
// mail simply stays queued.
package email

import (
	"context"
	"encoding/json"

	"github.com/jackc/pgx/v5/pgxpool"
)

// EnqueueTo queues one email to an explicit address. Best-effort callers may
// ignore the error; auth token emails enqueue inside their transaction
// instead (see auth.queueAuthEmail).
func EnqueueTo(ctx context.Context, pool *pgxpool.Pool, toEmail, template string, payload map[string]any) error {
	if payload == nil {
		payload = map[string]any{}
	}
	raw, err := json.Marshal(payload)
	if err != nil {
		return err
	}
	_, err = pool.Exec(ctx,
		`insert into email_outbox (to_email, template, payload) values ($1, $2, $3::jsonb)`,
		toEmail, template, string(raw))
	return err
}

// Enqueue queues one email to a user by ID, resolving their address.
// Best-effort: failures are ignored so the triggering write never fails.
func Enqueue(ctx context.Context, pool *pgxpool.Pool, userID, template string, payload map[string]any) {
	var addr string
	if err := pool.QueryRow(ctx,
		`select email from users where id = $1::uuid and deleted_at is null`, userID).Scan(&addr); err != nil {
		return
	}
	_ = EnqueueTo(ctx, pool, addr, template, payload)
}
