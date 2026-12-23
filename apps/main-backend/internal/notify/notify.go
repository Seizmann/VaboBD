// Package notify inserts user notifications. Kept separate so both posts
// (moderation approve/reject) and engagement can use it without a cycle.
package notify

import (
	"context"
	"encoding/json"

	"github.com/jackc/pgx/v5/pgxpool"
)

// Notify inserts a notification unless actor == recipient. Best-effort:
// failures are ignored so the triggering write never fails on notify.
func Notify(ctx context.Context, pool *pgxpool.Pool, recipientID, actorID, typ string, postID, commentID *string, payload map[string]any) {
	if recipientID == "" || recipientID == actorID {
		return
	}
	if payload == nil {
		payload = map[string]any{}
	}
	raw, _ := json.Marshal(payload)
	_, _ = pool.Exec(ctx, `
		insert into notifications (user_id, type, actor_id, post_id, comment_id, payload)
		values ($1::uuid, $2, nullif($3,'')::uuid, $4::uuid, $5::uuid, $6)`,
		recipientID, typ, actorID, postID, commentID, raw)
}
