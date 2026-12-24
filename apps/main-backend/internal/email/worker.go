package email

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/Seizmann/VaboBD/apps/main-backend/internal/config"
)

const (
	// MaxAttempts bounds retries: backoff 1m,2m,4m,... capped at 6h, so a
	// row gives up (status failed) after roughly a day of provider outage.
	MaxAttempts   = 8
	pollInterval  = 15 * time.Second
	batchSize     = 20
	stuckSending  = 10 * time.Minute
	brevoEndpoint = "https://api.brevo.com/v3/smtp/email"
)

// Worker drains email_outbox through Brevo. Single instance in production;
// FOR UPDATE SKIP LOCKED keeps claiming safe if that ever changes.
type Worker struct {
	pool     *pgxpool.Pool
	cfg      config.Config
	logger   *slog.Logger
	client   *http.Client
	endpoint string
	now      func() time.Time
}

func NewWorker(pool *pgxpool.Pool, cfg config.Config, logger *slog.Logger) *Worker {
	return &Worker{
		pool:     pool,
		cfg:      cfg,
		logger:   logger,
		client:   &http.Client{Timeout: 20 * time.Second},
		endpoint: brevoEndpoint,
		now:      time.Now,
	}
}

func (w *Worker) webOrigin() string {
	if len(w.cfg.AllowedOrigins) > 0 {
		return w.cfg.AllowedOrigins[0]
	}
	return w.cfg.BaseURL
}

// Run polls until ctx is cancelled. Without an API key it logs once and
// returns; queued mail waits for a configured deploy.
func (w *Worker) Run(ctx context.Context) {
	if w.cfg.BrevoAPIKey == "" {
		w.logger.Warn("email worker disabled: BREVO_API_KEY not set, outbox will stay queued")
		return
	}
	w.logger.Info("email worker started", slog.String("from", w.cfg.EmailFrom))
	ticker := time.NewTicker(pollInterval)
	defer ticker.Stop()
	for {
		if err := w.ProcessOnce(ctx); err != nil && ctx.Err() == nil {
			w.logger.Error("email worker cycle failed", slog.String("error", err.Error()))
		}
		select {
		case <-ctx.Done():
			w.logger.Info("email worker stopped")
			return
		case <-ticker.C:
		}
	}
}

type outboxRow struct {
	ID       string
	ToEmail  string
	Template string
	Payload  []byte
	Attempts int
}

// ProcessOnce recovers stuck rows and sends one batch. Exported for tests.
func (w *Worker) ProcessOnce(ctx context.Context) error {
	if _, err := w.pool.Exec(ctx, `
		update email_outbox set status = 'queued', next_attempt_at = now(), updated_at = now()
		where status = 'sending' and updated_at < $1`, w.now().Add(-stuckSending)); err != nil {
		return err
	}
	rows, err := w.claim(ctx)
	if err != nil {
		return err
	}
	for _, row := range rows {
		w.sendOne(ctx, row)
	}
	return nil
}

func (w *Worker) claim(ctx context.Context) ([]outboxRow, error) {
	rows, err := w.pool.Query(ctx, `
		update email_outbox set status = 'sending', updated_at = now()
		where id in (
			select id from email_outbox
			where status = 'queued' and next_attempt_at <= now()
			order by next_attempt_at, created_at
			limit $1
			for update skip locked
		)
		returning id::text, to_email, template, payload, attempts`, batchSize)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []outboxRow
	for rows.Next() {
		var r outboxRow
		if err := rows.Scan(&r.ID, &r.ToEmail, &r.Template, &r.Payload, &r.Attempts); err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

func (w *Worker) sendOne(ctx context.Context, row outboxRow) {
	var payload map[string]any
	if err := json.Unmarshal(row.Payload, &payload); err != nil {
		payload = map[string]any{}
	}
	msg, err := render(row.Template, payload, w.webOrigin())
	if err != nil {
		w.markFailed(ctx, row, err)
		return
	}
	messageID, err := w.sendBrevo(ctx, row.ToEmail, msg)
	if err != nil {
		if errors.Is(err, ErrPermanent) || row.Attempts+1 >= MaxAttempts {
			w.markFailed(ctx, row, err)
		} else {
			w.markRetry(ctx, row, err)
		}
		return
	}
	// Purge credential material from the stored payload after a successful
	// send; the rest stays for admin inspection.
	if _, err := w.pool.Exec(ctx, `
		update email_outbox
		set status = 'sent', sent_at = now(), provider_message_id = $2,
		    last_error = null, payload = payload - 'token' - 'link', updated_at = now()
		where id = $1::uuid`, row.ID, messageID); err != nil {
		w.logger.Error("email sent but outbox update failed",
			slog.String("id", row.ID), slog.String("error", err.Error()))
	}
}

func backoff(attempts int) time.Duration {
	d := time.Minute << attempts // 1m, 2m, 4m, ...
	if d > 6*time.Hour {
		d = 6 * time.Hour
	}
	return d
}

func (w *Worker) markRetry(ctx context.Context, row outboxRow, cause error) {
	next := w.now().Add(backoff(row.Attempts))
	_, err := w.pool.Exec(ctx, `
		update email_outbox
		set status = 'queued', attempts = attempts + 1, next_attempt_at = $2,
		    last_error = $3, updated_at = now()
		where id = $1::uuid`, row.ID, next, truncate(cause.Error(), 500))
	if err != nil {
		w.logger.Error("email retry update failed", slog.String("id", row.ID), slog.String("error", err.Error()))
	}
}

func (w *Worker) markFailed(ctx context.Context, row outboxRow, cause error) {
	_, err := w.pool.Exec(ctx, `
		update email_outbox
		set status = 'failed', attempts = attempts + 1, last_error = $2, updated_at = now()
		where id = $1::uuid`, row.ID, truncate(cause.Error(), 500))
	if err != nil {
		w.logger.Error("email failed update failed", slog.String("id", row.ID), slog.String("error", err.Error()))
	}
	w.logger.Warn("email permanently failed",
		slog.String("id", row.ID), slog.String("template", row.Template),
		slog.String("error", truncate(cause.Error(), 200)))
}

func truncate(s string, n int) string {
	if len(s) > n {
		return s[:n]
	}
	return s
}

// sendBrevo posts one transactional email. 4xx (except 408/429) is
// permanent; 5xx and network errors retry. Error text never contains the
// API key.
func (w *Worker) sendBrevo(ctx context.Context, to string, msg rendered) (string, error) {
	body, err := json.Marshal(map[string]any{
		"sender":      map[string]string{"name": w.cfg.EmailFromName, "email": w.cfg.EmailFrom},
		"to":          []map[string]string{{"email": to}},
		"subject":     msg.Subject,
		"textContent": msg.Text,
		"htmlContent": msg.HTML,
	})
	if err != nil {
		return "", fmt.Errorf("%w: marshal: %v", ErrPermanent, err)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, w.endpoint, bytes.NewReader(body))
	if err != nil {
		return "", fmt.Errorf("%w: %v", ErrPermanent, err)
	}
	req.Header.Set("api-key", w.cfg.BrevoAPIKey)
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json")

	resp, err := w.client.Do(req)
	if err != nil {
		return "", fmt.Errorf("brevo request: %w", err)
	}
	defer func() { _ = resp.Body.Close() }()
	respBody, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))

	if resp.StatusCode >= 200 && resp.StatusCode < 300 {
		var out struct {
			MessageID string `json:"messageId"`
		}
		_ = json.Unmarshal(respBody, &out)
		return out.MessageID, nil
	}
	detail := truncate(string(respBody), 300)
	if resp.StatusCode >= 400 && resp.StatusCode < 500 &&
		resp.StatusCode != http.StatusRequestTimeout && resp.StatusCode != http.StatusTooManyRequests {
		return "", fmt.Errorf("%w: brevo %d: %s", ErrPermanent, resp.StatusCode, detail)
	}
	return "", fmt.Errorf("brevo %d: %s", resp.StatusCode, detail)
}
