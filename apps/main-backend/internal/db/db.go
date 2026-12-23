// Package db manages the backend's PostgreSQL connection pool.
package db

import (
	"context"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

const (
	maxConns           = 10
	connectTimeout     = 5 * time.Second
	startupPingTimeout = 5 * time.Second
)

// Open creates a pgx pool from DATABASE_URL and verifies connectivity.
//
// Pool limits and timeouts are kept modest for Supabase's connection pooler
// (REQUIREMENT.md §7, §15.1). The simple query protocol avoids server-side
// prepared statements, which transaction-mode poolers do not support.
func Open(ctx context.Context, databaseURL string) (*pgxpool.Pool, error) {
	cfg, err := pgxpool.ParseConfig(databaseURL)
	if err != nil {
		// Do not wrap: the parse error can contain the URL.
		return nil, errors.New("invalid DATABASE_URL")
	}
	cfg.MaxConns = maxConns
	cfg.MinConns = 1
	cfg.MaxConnLifetime = 30 * time.Minute
	cfg.MaxConnIdleTime = 5 * time.Minute
	cfg.HealthCheckPeriod = time.Minute
	cfg.ConnConfig.ConnectTimeout = connectTimeout
	cfg.ConnConfig.DefaultQueryExecMode = pgx.QueryExecModeSimpleProtocol

	pool, err := pgxpool.NewWithConfig(ctx, cfg)
	if err != nil {
		// Do not wrap: driver errors can include connection details.
		return nil, errors.New("database pool creation failed")
	}

	pingCtx, cancel := context.WithTimeout(ctx, startupPingTimeout)
	defer cancel()
	if err := pool.Ping(pingCtx); err != nil {
		pool.Close()
		// Do not wrap: pgx connection errors can include host/user details.
		return nil, errors.New("database unreachable")
	}
	return pool, nil
}
