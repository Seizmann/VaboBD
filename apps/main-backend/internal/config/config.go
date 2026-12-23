// Package config loads and validates the backend configuration from the environment.
package config

import (
	"encoding/base64"
	"fmt"
	"net/url"
	"os"
	"strconv"
	"strings"
)

// Config is the validated backend configuration. Secrets added by later roadmap
// steps are deliberately not required yet (REQUIREMENT.md §15.4).
type Config struct {
	DatabaseURL    string
	Port           int
	BaseURL        string
	AllowedOrigins []string
	// AuthEncryptionKey is 32 bytes, decoded from base64 AUTH_ENCRYPTION_KEY.
	// It encrypts TOTP secrets and keys the IP hash and cookie signing.
	AuthEncryptionKey  []byte
	CookieDomain       string // optional; empty = host-only cookie
	GoogleClientID     string // optional pair with GoogleClientSecret
	GoogleClientSecret string
	TurnstileSecretKey string // optional; signup Turnstile enforced only when set
}

// Load reads the required environment variables and fails fast on missing or
// invalid values. Errors name the offending variable but never its value.
func Load() (Config, error) {
	var cfg Config
	var errs []string

	databaseURL := strings.TrimSpace(os.Getenv("DATABASE_URL"))
	if databaseURL == "" {
		errs = append(errs, "DATABASE_URL is required")
	} else if reason := validateDatabaseURL(databaseURL); reason != "" {
		errs = append(errs, "DATABASE_URL "+reason)
	}
	cfg.DatabaseURL = databaseURL

	portRaw := strings.TrimSpace(os.Getenv("PORT"))
	if portRaw == "" {
		errs = append(errs, "PORT is required")
	} else if port, err := strconv.Atoi(portRaw); err != nil || port < 1 || port > 65535 {
		errs = append(errs, "PORT must be an integer between 1 and 65535")
	} else {
		cfg.Port = port
	}

	baseURL := strings.TrimSpace(os.Getenv("BASE_URL"))
	if baseURL == "" {
		errs = append(errs, "BASE_URL is required")
	} else if normalized, ok := parseHTTPURL(baseURL); !ok {
		errs = append(errs, "BASE_URL must be an absolute http(s) URL")
	} else {
		cfg.BaseURL = normalized
	}

	originsRaw := strings.TrimSpace(os.Getenv("ALLOWED_ORIGINS"))
	if originsRaw == "" {
		errs = append(errs, "ALLOWED_ORIGINS is required")
	} else if origins, reason := parseOrigins(originsRaw); reason != "" {
		errs = append(errs, "ALLOWED_ORIGINS "+reason)
	} else {
		cfg.AllowedOrigins = origins
	}

	authKeyRaw := strings.TrimSpace(os.Getenv("AUTH_ENCRYPTION_KEY"))
	if authKeyRaw == "" {
		errs = append(errs, "AUTH_ENCRYPTION_KEY is required (base64-encoded 32 bytes; generate with: openssl rand -base64 32)")
	} else if key, err := base64.StdEncoding.DecodeString(authKeyRaw); err != nil || len(key) != 32 {
		errs = append(errs, "AUTH_ENCRYPTION_KEY must be base64-encoded 32 bytes (generate with: openssl rand -base64 32)")
	} else {
		cfg.AuthEncryptionKey = key
	}

	cfg.CookieDomain = strings.TrimSpace(os.Getenv("COOKIE_DOMAIN"))
	if cfg.CookieDomain != "" && (strings.ContainsAny(cfg.CookieDomain, "/: \t") || !strings.Contains(cfg.CookieDomain, ".")) {
		errs = append(errs, "COOKIE_DOMAIN must be a bare domain like .vabobd.top")
	}

	cfg.GoogleClientID = strings.TrimSpace(os.Getenv("GOOGLE_CLIENT_ID"))
	cfg.GoogleClientSecret = strings.TrimSpace(os.Getenv("GOOGLE_CLIENT_SECRET"))
	if (cfg.GoogleClientID == "") != (cfg.GoogleClientSecret == "") {
		errs = append(errs, "GOOGLE_CLIENT_ID and GOOGLE_CLIENT_SECRET must be set together or both left unset")
	}

	cfg.TurnstileSecretKey = strings.TrimSpace(os.Getenv("TURNSTILE_SECRET_KEY"))

	if len(errs) > 0 {
		return Config{}, fmt.Errorf("invalid configuration: %s", strings.Join(errs, "; "))
	}
	return cfg, nil
}

func validateDatabaseURL(raw string) string {
	u, err := url.Parse(raw)
	if err != nil || (u.Scheme != "postgres" && u.Scheme != "postgresql") || u.Host == "" || strings.Trim(u.Path, "/") == "" {
		return "must be a postgres:// or postgresql:// URL with a host and database name"
	}
	return ""
}

func parseHTTPURL(raw string) (string, bool) {
	u, err := url.Parse(raw)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" || u.User != nil || u.RawQuery != "" || u.Fragment != "" {
		return "", false
	}
	return strings.TrimRight(raw, "/"), true
}

func parseOrigins(raw string) ([]string, string) {
	parts := strings.Split(raw, ",")
	seen := make(map[string]struct{}, len(parts))
	origins := make([]string, 0, len(parts))
	for _, part := range parts {
		origin := strings.TrimSpace(part)
		if origin == "" {
			return nil, "contains an empty origin"
		}
		if strings.Contains(origin, "*") {
			return nil, "must not contain a wildcard"
		}
		u, err := url.Parse(origin)
		if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" || u.User != nil ||
			(u.Path != "" && u.Path != "/") || u.RawQuery != "" || u.Fragment != "" {
			return nil, "must be a comma-separated list of http(s) origins"
		}
		normalized := strings.TrimRight(origin, "/")
		if _, ok := seen[normalized]; ok {
			continue
		}
		seen[normalized] = struct{}{}
		origins = append(origins, normalized)
	}
	return origins, ""
}
