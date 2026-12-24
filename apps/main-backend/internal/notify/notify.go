// Package notify inserts user notifications. Kept separate so both posts
// (moderation approve/reject) and engagement can use it without a cycle.
package notify

import (
	"context"
	"encoding/json"
	"log/slog"

	"github.com/jackc/pgx/v5/pgxpool"
)

// Notify inserts a notification unless actor == recipient. The payload
// is sent as text with an explicit ::jsonb cast (the pattern used by
// email/audit inserts): the production pool runs the simple query
// protocol for the Supabase transaction pooler, where a []byte argument
// is encoded as a bytea hex literal and jsonb rejects it
// ("invalid input syntax for type json") — that silently dropped every
// notification in production while extended-protocol tests passed.
// Best-effort:
// failures are logged (never silently swallowed) but do not fail the
// triggering write, so a comment/like/follow still succeeds even if the
// notification insert breaks.
func Notify(ctx context.Context, pool *pgxpool.Pool, recipientID, actorID, typ string, postID, commentID *string, payload map[string]any) {
	if recipientID == "" || recipientID == actorID {
		return
	}
	if payload == nil {
		payload = map[string]any{}
	}
	raw, err := json.Marshal(payload)
	if err != nil {
		slog.Default().Error("notification payload marshal failed",
			slog.String("type", typ),
			slog.String("recipient_id", recipientID),
			slog.String("actor_id", actorID),
			slog.String("error", err.Error()))
		return
	}
	if _, err := pool.Exec(ctx, `
		insert into notifications (user_id, type, actor_id, post_id, comment_id, payload)
		values ($1::uuid, $2, nullif($3,'')::uuid, $4::uuid, $5::uuid, $6::jsonb)`,
		recipientID, typ, actorID, postID, commentID, string(raw)); err != nil {
		slog.Default().Error("notification insert failed",
			slog.String("type", typ),
			slog.String("recipient_id", recipientID),
			slog.String("actor_id", actorID),
			slog.String("error", err.Error()))
	}
}
