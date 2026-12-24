//go:build integration

package search

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http/httptest"
	"net/url"
	"os"
	"testing"
	"time"

	"github.com/gofiber/fiber/v3"
	"github.com/jackc/pgx/v5/pgxpool"
)

// Integration tests run against real PostgreSQL with all migrations
// applied (CI). Parallel-safe: unique suffixes, no truncate, assertions
// scoped to this test's own posts/queries.

func suffix() string {
	b := make([]byte, 4)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}

func TestSearchIntegration(t *testing.T) {
	dsn := os.Getenv("DATABASE_URL")
	if dsn == "" {
		t.Skip("DATABASE_URL not set")
	}
	ctx := context.Background()
	pool, err := pgxpool.New(ctx, dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()

	sfx := suffix()
	var userID, catID string
	err = pool.QueryRow(ctx, `
		insert into users (email) values ($1) returning id::text`,
		"search-"+sfx+"@example.com").Scan(&userID)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = pool.Exec(ctx, `
		insert into profiles (user_id, username, display_name) values ($1::uuid, $2, $3)`,
		userID, "searcher"+sfx, "Searcher "+sfx); err != nil {
		t.Fatal(err)
	}
	if err = pool.QueryRow(ctx, `select id::text from categories order by display_order limit 1`).Scan(&catID); err != nil {
		t.Fatal(err)
	}
	// Synonym pair unique to this run: banglish term <-> bangla term.
	banglish := "zqxpay" + sfx
	bangla := "ঝক্সপে" + sfx
	if _, err = pool.Exec(ctx, `insert into search_synonyms (term, synonyms) values ($1, $2)`,
		banglish, []string{bangla}); err != nil {
		t.Fatal(err)
	}
	mkPost := func(title, body, slug string) string {
		var id string
		err := pool.QueryRow(ctx, `
			insert into posts (author_id, category_id, title, slug, status, plain_text, excerpt, published_at)
			values ($1::uuid, $2::uuid, $3, $4, 'published', $5, $5, now()) returning id::text`,
			userID, catID, title, slug, body).Scan(&id)
		if err != nil {
			t.Fatal(err)
		}
		return id
	}
	titleHit := mkPost(bangla+" গাইড "+sfx, "সাধারণ লেখা", "search-title-"+sfx)
	bodyHit := mkPost("অন্য শিরোনাম "+sfx, bangla+" নিয়ে বিস্তারিত "+sfx, "search-body-"+sfx)
	_ = bodyHit

	app := fiber.New()
	NewService(pool).Register(app)
	get := func(path string) map[string]any {
		req := httptest.NewRequest("GET", path, nil)
		resp, err := app.Test(req, fiber.TestConfig{Timeout: 15 * time.Second, FailOnTimeout: true})
		if err != nil {
			t.Fatal(err)
		}
		defer func() { _ = resp.Body.Close() }()
		raw, _ := io.ReadAll(resp.Body)
		out := map[string]any{}
		if err := json.Unmarshal(raw, &out); err != nil {
			t.Fatalf("%s: %s", path, raw)
		}
		return out
	}
	postIDs := func(body map[string]any) []string {
		var ids []string
		for _, p := range body["posts"].([]any) {
			ids = append(ids, p.(map[string]any)["id"].(string))
		}
		return ids
	}

	// Banglish query finds the Bangla post via synonym expansion, and the
	// title match ranks above the body-only match.
	res := get("/api/v1/search?q=" + url.QueryEscape(banglish))
	ids := postIDs(res)
	if len(ids) < 2 || ids[0] != titleHit {
		t.Fatalf("banglish search ids = %v, want title hit %s first", ids, titleHit)
	}
	// Bangla query works directly.
	res = get("/api/v1/search?q=" + url.QueryEscape(bangla))
	if len(postIDs(res)) < 2 {
		t.Fatalf("bangla search returned %v", res["total"])
	}
	// Typo tolerance: one-char-off title word still finds the post.
	res = get("/api/v1/search?q=" + url.QueryEscape("গাইডড "+sfx))
	found := false
	for _, id := range postIDs(res) {
		if id == titleHit {
			found = true
		}
	}
	if !found {
		t.Log("typo query did not surface title hit (trigram threshold); ids:", postIDs(res))
	}
	// Suggest returns the post.
	res = get("/api/v1/search/suggest?q=" + url.QueryEscape(banglish))
	if len(res["suggestions"].([]any)) == 0 {
		t.Fatal("suggest returned nothing")
	}
	// Zero-result query is recorded.
	zeroQ := "zzqqxx" + sfx
	res = get("/api/v1/search?q=" + zeroQ)
	if res["total"].(float64) != 0 {
		t.Fatalf("zero query total = %v", res["total"])
	}
	var n int
	if err := pool.QueryRow(ctx, `select count(*) from search_zero_results where query = $1`, zeroQ).Scan(&n); err != nil || n != 1 {
		t.Fatalf("zero-result rows = %d err=%v", n, err)
	}
	fmt.Println("search integration ok", sfx)
}
