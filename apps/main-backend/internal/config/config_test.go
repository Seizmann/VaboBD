package config

import (
	"encoding/base64"
	"strings"
	"testing"
)

func setValidEnv(t *testing.T) {
	t.Helper()
	t.Setenv("DATABASE_URL", "postgres://vabobd:secret@localhost:5432/vabobd?sslmode=disable")
	t.Setenv("PORT", "8080")
	t.Setenv("BASE_URL", "https://api.vabobd.top")
	t.Setenv("ALLOWED_ORIGINS", "https://vabobd.top,https://officia.vabobd.top")
	t.Setenv("AUTH_ENCRYPTION_KEY", base64.StdEncoding.EncodeToString([]byte(strings.Repeat("0123456789abcdef", 2))))
	t.Setenv("COOKIE_DOMAIN", "")
	t.Setenv("GOOGLE_CLIENT_ID", "")
	t.Setenv("GOOGLE_CLIENT_SECRET", "")
	t.Setenv("TURNSTILE_SECRET_KEY", "")
}

func TestLoadValid(t *testing.T) {
	setValidEnv(t)

	cfg, err := Load()
	if err != nil {
		t.Fatalf("Load() error = %v", err)
	}
	if cfg.DatabaseURL != "postgres://vabobd:secret@localhost:5432/vabobd?sslmode=disable" {
		t.Errorf("DatabaseURL = %q", cfg.DatabaseURL)
	}
	if cfg.Port != 8080 {
		t.Errorf("Port = %d, want 8080", cfg.Port)
	}
	if cfg.BaseURL != "https://api.vabobd.top" {
		t.Errorf("BaseURL = %q", cfg.BaseURL)
	}
	if len(cfg.AllowedOrigins) != 2 || cfg.AllowedOrigins[0] != "https://vabobd.top" || cfg.AllowedOrigins[1] != "https://officia.vabobd.top" {
		t.Errorf("AllowedOrigins = %v", cfg.AllowedOrigins)
	}
}

func TestLoadNormalizesValues(t *testing.T) {
	setValidEnv(t)
	t.Setenv("BASE_URL", "https://api.vabobd.top/")
	t.Setenv("ALLOWED_ORIGINS", " https://vabobd.top/ , https://officia.vabobd.top , https://vabobd.top ")

	cfg, err := Load()
	if err != nil {
		t.Fatalf("Load() error = %v", err)
	}
	if cfg.BaseURL != "https://api.vabobd.top" {
		t.Errorf("BaseURL = %q, want trailing slash trimmed", cfg.BaseURL)
	}
	if len(cfg.AllowedOrigins) != 2 {
		t.Errorf("AllowedOrigins = %v, want deduplicated list of 2", cfg.AllowedOrigins)
	}
}

func TestLoadMissingRequiredVariables(t *testing.T) {
	required := []string{"DATABASE_URL", "PORT", "BASE_URL", "ALLOWED_ORIGINS", "AUTH_ENCRYPTION_KEY"}
	for _, name := range required {
		t.Run(name, func(t *testing.T) {
			setValidEnv(t)
			t.Setenv(name, "")

			_, err := Load()
			if err == nil {
				t.Fatal("Load() error = nil, want missing variable error")
			}
			if !strings.Contains(err.Error(), name) {
				t.Errorf("error %q does not name %s", err, name)
			}
		})
	}
}

func TestLoadInvalidValuesNameVariableWithoutLeakingValue(t *testing.T) {
	tests := []struct {
		name    string
		env     string
		value   string
		wantVar string
		secret  string
	}{
		{"database url missing scheme", "DATABASE_URL", "not-a-url-supersecret", "DATABASE_URL", "supersecret"},
		{"database url missing database", "DATABASE_URL", "postgres://user:supersecret@localhost:5432", "DATABASE_URL", "supersecret"},
		{"port not a number", "PORT", "abc", "PORT", "abc"},
		{"port out of range", "PORT", "70000", "PORT", "70000"},
		{"base url wrong scheme", "BASE_URL", "ftp://api.vabobd.top", "BASE_URL", "ftp://"},
		{"base url relative", "BASE_URL", "/api-supersecret", "BASE_URL", "supersecret"},
		{"origins wildcard", "ALLOWED_ORIGINS", "*", "ALLOWED_ORIGINS", "*"},
		{"origins wildcard among list", "ALLOWED_ORIGINS", "https://vabobd.top,*", "ALLOWED_ORIGINS", "*"},
		{"origins missing scheme", "ALLOWED_ORIGINS", "vabobd.top", "ALLOWED_ORIGINS", "vabobd.top"},
		{"origins with path", "ALLOWED_ORIGINS", "https://vabobd.top/path", "ALLOWED_ORIGINS", "/path"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			setValidEnv(t)
			t.Setenv(tt.env, tt.value)

			_, err := Load()
			if err == nil {
				t.Fatal("Load() error = nil, want validation error")
			}
			msg := err.Error()
			if !strings.Contains(msg, tt.wantVar) {
				t.Errorf("error %q does not name %s", msg, tt.wantVar)
			}
			if strings.Contains(msg, tt.secret) {
				t.Errorf("error %q leaks the value %q", msg, tt.secret)
			}
		})
	}
}

func TestStorageGroups(t *testing.T) {
	setValidEnv(t)
	for _, k := range []string{"R2_ACCOUNT_ID", "R2_ACCESS_KEY_ID", "R2_SECRET_ACCESS_KEY", "R2_BUCKET", "R2_PUBLIC_BASE_URL",
		"B2_KEY_ID", "B2_APPLICATION_KEY", "B2_BUCKET", "B2_ENDPOINT", "B2_REGION", "B2_PUBLIC_BASE_URL"} {
		t.Setenv(k, "")
	}
	if _, err := Load(); err != nil {
		t.Fatalf("no storage should load: %v", err)
	}
	t.Setenv("R2_BUCKET", "only-bucket")
	if _, err := Load(); err == nil {
		t.Error("partial R2 group accepted")
	}
	t.Setenv("R2_ACCOUNT_ID", "acct")
	t.Setenv("R2_ACCESS_KEY_ID", "ak")
	t.Setenv("R2_SECRET_ACCESS_KEY", "sk")
	t.Setenv("R2_PUBLIC_BASE_URL", "https://media.vabobd.top")
	cfg, err := Load()
	if err != nil || !cfg.R2Configured() {
		t.Errorf("full R2 = %+v err=%v", cfg.R2Bucket, err)
	}
	t.Setenv("B2_BUCKET", "only-bucket")
	if _, err := Load(); err == nil {
		t.Error("partial B2 group accepted")
	}
}

func TestLoadPayoutEncryptionKey(t *testing.T) {
	setValidEnv(t)
	// Optional: unset loads with a nil key.
	t.Setenv("PAYOUT_ENCRYPTION_KEY", "")
	cfg, err := Load()
	if err != nil {
		t.Fatalf("unset PAYOUT_ENCRYPTION_KEY should load: %v", err)
	}
	if cfg.PayoutEncryptionKey != nil {
		t.Errorf("PayoutEncryptionKey = %v, want nil when unset", cfg.PayoutEncryptionKey)
	}
	// Valid base64 32 bytes loads.
	t.Setenv("PAYOUT_ENCRYPTION_KEY",
		base64.StdEncoding.EncodeToString([]byte(strings.Repeat("0123456789abcdef", 2))))
	cfg, err = Load()
	if err != nil || len(cfg.PayoutEncryptionKey) != 32 {
		t.Fatalf("valid PAYOUT_ENCRYPTION_KEY: len=%d err=%v", len(cfg.PayoutEncryptionKey), err)
	}
	// Invalid values are config errors naming the variable, never the value.
	for _, bad := range []string{"not-base64!!", base64.StdEncoding.EncodeToString([]byte("short"))} {
		t.Setenv("PAYOUT_ENCRYPTION_KEY", bad)
		_, err := Load()
		if err == nil || !strings.Contains(err.Error(), "PAYOUT_ENCRYPTION_KEY") {
			t.Errorf("invalid PAYOUT_ENCRYPTION_KEY %q: err=%v", bad, err)
		}
		if err != nil && strings.Contains(err.Error(), bad) {
			t.Errorf("config error leaks the key value: %v", err)
		}
	}
}
