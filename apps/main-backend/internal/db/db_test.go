package db_test

import (
	"context"
	"errors"
	"net"
	"strings"
	"testing"

	"github.com/Seizmann/VaboBD/apps/main-backend/internal/db"
)

func TestOpenDoesNotLeakConnectionDetails(t *testing.T) {
	// Reserve and immediately close a loopback port so dialing fails fast
	// without touching any external host or database.
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("net.Listen() error = %v", err)
	}
	addr := ln.Addr().String()
	_, port, err := net.SplitHostPort(addr)
	if err != nil {
		_ = ln.Close()
		t.Fatalf("net.SplitHostPort(%q) error = %v", addr, err)
	}
	if err := ln.Close(); err != nil {
		t.Fatalf("ln.Close() error = %v", err)
	}

	const (
		user     = "leak_check_user"
		password = "leak_check_password"
		dbName   = "leak_check_db"
	)
	dsn := "postgres://" + user + ":" + password + "@" + addr + "/" + dbName + "?sslmode=disable"

	pool, err := db.Open(context.Background(), dsn)
	if pool != nil {
		pool.Close()
	}
	if err == nil {
		t.Fatal("db.Open() error = nil, want generic database unreachable error")
	}
	if got := err.Error(); got != "database unreachable" {
		t.Errorf("db.Open() error = %q, want %q", got, "database unreachable")
	}
	if unwrapped := errors.Unwrap(err); unwrapped != nil {
		t.Errorf("errors.Unwrap(err) = %v, want nil", unwrapped)
	}
	for _, secret := range []string{user, password, dbName, "127.0.0.1", port} {
		if strings.Contains(err.Error(), secret) {
			t.Errorf("db.Open() error %q leaked %q", err.Error(), secret)
		}
	}
}
