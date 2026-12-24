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
	// Email (REQUIREMENT.md §11): BrevoAPIKey optional; absent disables the
	// outbox worker and mail stays queued. From/name have defaults.
	BrevoAPIKey   string
	EmailFrom     string
	EmailFromName string
	// Storage groups are optional all-or-nothing (REQUIREMENT.md §8).
	// Uploads use R2 when configured, else B2, else 503.
	R2AccountID       string
	R2AccessKeyID     string
	R2SecretAccessKey string
	R2Bucket          string
	R2PublicBaseURL   string
	B2KeyID           string
	B2ApplicationKey  string
	B2Bucket          string
	B2Endpoint        string // e.g. s3.us-west-004.backblazeb2.com
	B2Region          string // e.g. us-west-004
	B2PublicBaseURL   string // optional
	// InternalAPIToken authenticates MCP -> backend internal API (step 15).
	// Optional; absent disables /api/v1/internal/* with 503.
	InternalAPIToken string
	// OfficialAIUsername optionally pins which is_official account MCP
	// publishes as; empty = the (single) is_official user.
	OfficialAIUsername string
	// PayoutEncryptionKey is 32 bytes, decoded from base64
	// PAYOUT_ENCRYPTION_KEY (REQUIREMENT.md §9.2/§15.4). Optional: when
	// unset, existing payout methods stay readable but creating or
	// updating one returns 503 payout_not_configured — new account
	// details are never stored unencrypted.
	PayoutEncryptionKey []byte
}

// R2Configured reports whether the full R2 group is set.
func (c Config) R2Configured() bool { return c.R2Bucket != "" }

// B2Configured reports whether the full B2 group is set.
func (c Config) B2Configured() bool { return c.B2Bucket != "" }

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

	if payoutKeyRaw := strings.TrimSpace(os.Getenv("PAYOUT_ENCRYPTION_KEY")); payoutKeyRaw != "" {
		if key, err := base64.StdEncoding.DecodeString(payoutKeyRaw); err != nil || len(key) != 32 {
			errs = append(errs, "PAYOUT_ENCRYPTION_KEY must be base64-encoded 32 bytes (generate with: openssl rand -base64 32)")
		} else {
			cfg.PayoutEncryptionKey = key
		}
	}

	cfg.InternalAPIToken = strings.TrimSpace(os.Getenv("INTERNAL_API_TOKEN"))
	cfg.OfficialAIUsername = strings.TrimSpace(os.Getenv("OFFICIAL_AI_USERNAME"))
	cfg.BrevoAPIKey = strings.TrimSpace(os.Getenv("BREVO_API_KEY"))
	cfg.EmailFrom = strings.TrimSpace(os.Getenv("EMAIL_FROM"))
	if cfg.EmailFrom == "" {
		cfg.EmailFrom = "no-reply@vabobd.top"
	} else if !strings.Contains(cfg.EmailFrom, "@") || strings.ContainsAny(cfg.EmailFrom, " \t<>") {
		errs = append(errs, "EMAIL_FROM must be a bare email address")
	}
	cfg.EmailFromName = strings.TrimSpace(os.Getenv("EMAIL_FROM_NAME"))
	if cfg.EmailFromName == "" {
		cfg.EmailFromName = "VaboBD.top"
	}

	cfg.R2AccountID = strings.TrimSpace(os.Getenv("R2_ACCOUNT_ID"))
	cfg.R2AccessKeyID = strings.TrimSpace(os.Getenv("R2_ACCESS_KEY_ID"))
	cfg.R2SecretAccessKey = strings.TrimSpace(os.Getenv("R2_SECRET_ACCESS_KEY"))
	cfg.R2Bucket = strings.TrimSpace(os.Getenv("R2_BUCKET"))
	cfg.R2PublicBaseURL = strings.TrimRight(strings.TrimSpace(os.Getenv("R2_PUBLIC_BASE_URL")), "/")
	r2Set := countSet(cfg.R2AccountID, cfg.R2AccessKeyID, cfg.R2SecretAccessKey, cfg.R2Bucket, cfg.R2PublicBaseURL)
	if r2Set != 0 && r2Set != 5 {
		errs = append(errs, "R2_ACCOUNT_ID, R2_ACCESS_KEY_ID, R2_SECRET_ACCESS_KEY, R2_BUCKET and R2_PUBLIC_BASE_URL must be set together or all left unset")
	} else if r2Set == 5 {
		if _, ok := parseHTTPURL(cfg.R2PublicBaseURL); !ok {
			errs = append(errs, "R2_PUBLIC_BASE_URL must be an absolute http(s) URL")
		}
	}

	cfg.B2KeyID = strings.TrimSpace(os.Getenv("B2_KEY_ID"))
	cfg.B2ApplicationKey = strings.TrimSpace(os.Getenv("B2_APPLICATION_KEY"))
	cfg.B2Bucket = strings.TrimSpace(os.Getenv("B2_BUCKET"))
	cfg.B2Endpoint = strings.TrimSpace(os.Getenv("B2_ENDPOINT"))
	cfg.B2Region = strings.TrimSpace(os.Getenv("B2_REGION"))
	cfg.B2PublicBaseURL = strings.TrimRight(strings.TrimSpace(os.Getenv("B2_PUBLIC_BASE_URL")), "/")
	b2Set := countSet(cfg.B2KeyID, cfg.B2ApplicationKey, cfg.B2Bucket, cfg.B2Endpoint, cfg.B2Region)
	if b2Set != 0 && b2Set != 5 {
		errs = append(errs, "B2_KEY_ID, B2_APPLICATION_KEY, B2_BUCKET, B2_ENDPOINT and B2_REGION must be set together or all left unset")
	}
	if cfg.B2PublicBaseURL != "" {
		if _, ok := parseHTTPURL(cfg.B2PublicBaseURL); !ok {
			errs = append(errs, "B2_PUBLIC_BASE_URL must be an absolute http(s) URL")
		}
	}

	if len(errs) > 0 {
		return Config{}, fmt.Errorf("invalid configuration: %s", strings.Join(errs, "; "))
	}
	return cfg, nil
}

func countSet(values ...string) int {
	n := 0
	for _, v := range values {
		if v != "" {
			n++
		}
	}
	return n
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
