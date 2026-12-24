//go:build integration

package email

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
)

// Parallel-safe: unique recipient per run, rows scoped by own id, deleted
// afterwards. sendOne is driven directly instead of ProcessOnce so this
// package never claims other packages' queued rows (auth token emails).
func TestSendOneMarksSentAndPurgesToken(t *testing.T) {
	pool := testPool(t)
	ctx := context.Background()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusCreated)
		_, _ = w.Write([]byte(`{"messageId":"<int-1@brevo>"}`))
	}))
	defer srv.Close()
	w := testWorker(t, srv.URL)
	w.pool = pool

	id := insertRow(t, pool, "email_verification",
		`{"token":"sekret-token","link":"https://vabobd.top/verify-email?token=sekret-token"}`)
	w.sendOne(ctx, outboxRow{ID: id, ToEmail: "x@example.com", Template: "email_verification",
		Payload: []byte(`{"token":"sekret-token","link":"https://vabobd.top/verify-email?token=sekret-token"}`)})

	var status, payload string
	var msgID *string
	if err := pool.QueryRow(ctx,
		`select status, payload::text, provider_message_id from email_outbox where id=$1::uuid`, id).
		Scan(&status, &payload, &msgID); err != nil {
		t.Fatal(err)
	}
	if status != "sent" || msgID == nil || *msgID != "<int-1@brevo>" {
		t.Fatalf("status=%s msgID=%v", status, msgID)
	}
	if payload != "{}" {
		t.Fatalf("token/link not purged: %s", payload)
	}
}

func TestSendOneRetryAndGiveUp(t *testing.T) {
	pool := testPool(t)
	ctx := context.Background()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusServiceUnavailable)
	}))
	defer srv.Close()
	w := testWorker(t, srv.URL)
	w.pool = pool

	// Retryable failure -> queued with attempts+1 and future next_attempt_at.
	id := insertRow(t, pool, "post_approved", `{"title":"t","slug":"s"}`)
	w.sendOne(ctx, outboxRow{ID: id, ToEmail: "x@example.com", Template: "post_approved",
		Payload: []byte(`{"title":"t","slug":"s"}`), Attempts: 0})
	var status string
	var attempts int
	var next time.Time
	if err := pool.QueryRow(ctx,
		`select status, attempts, next_attempt_at from email_outbox where id=$1::uuid`, id).
		Scan(&status, &attempts, &next); err != nil {
		t.Fatal(err)
	}
	if status != "queued" || attempts != 1 || !next.After(time.Now()) {
		t.Fatalf("retry state: %s attempts=%d next=%v", status, attempts, next)
	}

	// Last attempt -> failed. Unknown template -> failed immediately.
	id2 := insertRow(t, pool, "post_approved", `{"title":"t","slug":"s"}`)
	w.sendOne(ctx, outboxRow{ID: id2, ToEmail: "x@example.com", Template: "post_approved",
		Payload: []byte(`{"title":"t","slug":"s"}`), Attempts: MaxAttempts - 1})
	id3 := insertRow(t, pool, "unknown_template", `{}`)
	w.sendOne(ctx, outboxRow{ID: id3, ToEmail: "x@example.com", Template: "unknown_template",
		Payload: []byte(`{}`)})
	for _, rowID := range []string{id2, id3} {
		if err := pool.QueryRow(ctx,
			`select status from email_outbox where id=$1::uuid`, rowID).Scan(&status); err != nil {
			t.Fatal(err)
		}
		if status != "failed" {
			t.Fatalf("row %s status=%s want failed", rowID, status)
		}
	}
}

func testPool(t *testing.T) *pgxpool.Pool {
	t.Helper()
	url := os.Getenv("DATABASE_URL")
	if url == "" {
		t.Fatal("DATABASE_URL must be set for integration tests")
	}
	pool, err := pgxpool.New(context.Background(), url)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	return pool
}

func insertRow(t *testing.T, pool *pgxpool.Pool, template, payload string) string {
	t.Helper()
	buf := make([]byte, 6)
	_, _ = rand.Read(buf)
	addr := fmt.Sprintf("email-test-%s@example.com", hex.EncodeToString(buf))
	var id string
	if err := pool.QueryRow(context.Background(), `
		insert into email_outbox (to_email, template, payload, status)
		values ($1, $2, $3::jsonb, 'sending') returning id::text`,
		addr, template, payload).Scan(&id); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_, _ = pool.Exec(context.Background(), `delete from email_outbox where id=$1::uuid`, id)
	})
	return id
}
