//go:build integration

package db_test

import (
	"context"
	"errors"
	"os"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5"

	"github.com/Seizmann/VaboBD/apps/main-backend/internal/db"
	sqlc "github.com/Seizmann/VaboBD/apps/main-backend/internal/db/sqlc"
)

func TestIntegrationPoolAndFoundationQueries(t *testing.T) {
	databaseURL := os.Getenv("DATABASE_URL")
	if databaseURL == "" {
		t.Fatal("DATABASE_URL must be set for integration tests")
	}

	ctx := context.Background()
	pool, err := db.Open(ctx, databaseURL)
	if err != nil {
		t.Fatalf("db.Open() error = %v", err)
	}
	defer pool.Close()

	if err := pool.Ping(ctx); err != nil {
		t.Fatalf("pool.Ping() error = %v", err)
	}

	queries := sqlc.New(pool)

	categories, err := queries.ListCategories(ctx)
	if err != nil {
		t.Fatalf("ListCategories() error = %v", err)
	}
	if len(categories) != 12 {
		t.Fatalf("ListCategories() returned %d rows, want 12 seeded categories", len(categories))
	}
	if categories[0].Slug != "ai-and-technology" || categories[0].DisplayOrder != 1 {
		t.Errorf("first category = %+v, want slug ai-and-technology at order 1", categories[0])
	}
	if categories[11].Slug != "other" {
		t.Errorf("last category slug = %q, want other", categories[11].Slug)
	}

	setting, err := queries.GetSettingByKey(ctx, "earning_vabna_per_1000_valid_views")
	if err != nil {
		t.Fatalf("GetSettingByKey() error = %v", err)
	}
	if got := strings.TrimSpace(string(setting.Value)); got != "50" {
		t.Errorf("earning_vabna_per_1000_valid_views = %q, want 50", got)
	}

	if _, err := queries.GetSettingByKey(ctx, "missing_setting_key"); !errors.Is(err, pgx.ErrNoRows) {
		t.Errorf("GetSettingByKey(missing) error = %v, want pgx.ErrNoRows", err)
	}
}
