//go:build integration

package internalapi

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/gofiber/fiber/v3"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/Seizmann/VaboBD/apps/main-backend/internal/auth"
	"github.com/Seizmann/VaboBD/apps/main-backend/internal/config"
	"github.com/Seizmann/VaboBD/apps/main-backend/internal/media"
)

// Parallel-safe: unique official account per run, no truncate. Global AI
// settings are restored after the test.
func TestIntegrationInternalPublish(t *testing.T) {
	databaseURL := os.Getenv("DATABASE_URL")
	if databaseURL == "" {
		t.Fatal("DATABASE_URL must be set for integration tests")
	}
	ctx := context.Background()
	pool, err := pgxpool.New(ctx, databaseURL)
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()

	suffix := fmt.Sprintf("%d", time.Now().UnixNano()%100000000)
	username := "aiofficial" + suffix
	var userID string
	err = pool.QueryRow(ctx, `
		insert into users (email, email_verified_at, is_official)
		values ($1, now(), true) returning id::text`,
		username+"@example.com").Scan(&userID)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `
		insert into profiles (user_id, username, display_name)
		values ($1::uuid, $2, 'VaboBD Official')`, userID, username); err != nil {
		t.Fatal(err)
	}
	var mediaID string
	err = pool.QueryRow(ctx, `
		insert into media (uploader_id, provider, storage_key, width, height, byte_size, content_hash, alt_text)
		values ($1::uuid, 'r2', $2, 1200, 630, 1000, $3, 'test')
		returning id::text`, userID, "media/test/"+suffix+".webp", "hash"+suffix).Scan(&mediaID)
	if err != nil {
		t.Fatal(err)
	}

	// Restore global settings afterwards.
	defer func() {
		_, _ = pool.Exec(ctx, `update settings set value = to_jsonb(3) where key = 'ai_daily_post_limit'`)
		_, _ = pool.Exec(ctx, `update settings set value = to_jsonb(true) where key = 'mcp_publishing_enabled'`)
	}()
	if _, err := pool.Exec(ctx,
		`update settings set value = to_jsonb(1) where key = 'ai_daily_post_limit'`); err != nil {
		t.Fatal(err)
	}

	raw := make([]byte, 16)
	_, _ = rand.Read(raw)
	token := hex.EncodeToString(raw)

	cfg := config.Config{BaseURL: "https://api.vabobd.top",
		AllowedOrigins:    []string{"https://vabobd.top"},
		AuthEncryptionKey: []byte(strings.Repeat("0123456789abcdef", 2))}
	authSvc := auth.NewService(cfg, pool)
	mediaSvc := media.NewService(pool, authSvc, nil, map[string]string{})
	app := fiber.New()
	NewService(pool, token, username, mediaSvc).Register(app)

	do := func(app *fiber.App, bearer, body string) (int, map[string]any) {
		req := httptest.NewRequest("POST", "/api/v1/internal/posts", strings.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		if bearer != "" {
			req.Header.Set("Authorization", "Bearer "+bearer)
		}
		resp, err := app.Test(req, fiber.TestConfig{Timeout: 15 * time.Second, FailOnTimeout: true})
		if err != nil {
			t.Fatal(err)
		}
		defer func() { _ = resp.Body.Close() }()
		rawBody, _ := io.ReadAll(resp.Body)
		out := map[string]any{}
		_ = json.Unmarshal(rawBody, &out)
		return resp.StatusCode, out
	}
	errCode := func(body map[string]any) string {
		if e, ok := body["error"].(map[string]any); ok {
			code, _ := e["code"].(string)
			return code
		}
		return ""
	}
	payload := func(title string) string {
		return fmt.Sprintf(`{"title":%q,"category_slug":"tips-and-tricks","tags":["ai"],
			"featured_media_id":%q,
			"block_json":[{"type":"heading","text":"শিরোনাম"},{"type":"paragraph","text":"বিস্তারিত লেখা এখানে।"}]}`,
			title, mediaID)
	}
	title := "AI Test Post " + suffix

	// Wrong token -> 401; no token configured -> 503.
	if status, _ := do(app, "wrong-"+token, payload(title)); status != 401 {
		t.Fatalf("wrong token: %d", status)
	}
	disabledApp := fiber.New()
	NewService(pool, "", username, mediaSvc).Register(disabledApp)
	if status, body := do(disabledApp, token, payload(title)); status != 503 || errCode(body) != "internal_disabled" {
		t.Fatalf("disabled: %d %v", status, body)
	}

	// Publish directly, AI flag set.
	status, body := do(app, token, payload(title))
	if status != 201 {
		t.Fatalf("publish: %d %v", status, body)
	}
	post := body["post"].(map[string]any)
	if post["status"] != "published" || post["is_ai_generated"] != true {
		t.Fatalf("post shape: %v", post)
	}
	var isAI bool
	var auditCount int
	if err := pool.QueryRow(ctx,
		`select is_ai_generated from posts where id = $1::uuid`, post["id"]).Scan(&isAI); err != nil || !isAI {
		t.Fatalf("is_ai_generated in db: %v %v", isAI, err)
	}
	if err := pool.QueryRow(ctx,
		`select count(*) from audit_log where action = 'ai_post_published' and entity_id = $1`,
		post["id"]).Scan(&auditCount); err != nil || auditCount != 1 {
		t.Fatalf("audit rows: %d %v", auditCount, err)
	}

	// Duplicate title -> 409 (checked before daily limit).
	if status, body := do(app, token, payload(title)); status != 409 || errCode(body) != "duplicate_title" {
		t.Fatalf("duplicate: %d %v", status, body)
	}
	// Daily limit = 1 -> second distinct post 429.
	if status, body := do(app, token, payload(title+" Two")); status != 429 || errCode(body) != "ai_daily_limit" {
		t.Fatalf("daily limit: %d %v", status, body)
	}
	// Emergency switch off -> 403.
	if _, err := pool.Exec(ctx,
		`update settings set value = to_jsonb(false) where key = 'mcp_publishing_enabled'`); err != nil {
		t.Fatal(err)
	}
	if status, body := do(app, token, payload(title+" Three")); status != 403 || errCode(body) != "ai_publishing_disabled" {
		t.Fatalf("emergency switch: %d %v", status, body)
	}
}
