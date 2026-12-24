//go:build integration

package oauth

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http/httptest"
	"net/url"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/gofiber/fiber/v3"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/Seizmann/VaboBD/apps/main-backend/internal/auth"
	"github.com/Seizmann/VaboBD/apps/main-backend/internal/config"
)

// Parallel-safe: unique users/client per run, no truncate, no literals
// for secrets (runtime-generated).
func TestIntegrationOAuthFlow(t *testing.T) {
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
	mkUser := func(role string) (string, string) {
		username := "oauth" + role + suffix
		var id string
		err := pool.QueryRow(ctx, `
			insert into users (email, email_verified_at, role)
			values ($1, now(), $2) returning id::text`,
			username+"@example.com", role).Scan(&id)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := pool.Exec(ctx, `
			insert into profiles (user_id, username, display_name)
			values ($1::uuid, $2, 'OAuth Test')`, id, username); err != nil {
			t.Fatal(err)
		}
		raw := make([]byte, 32)
		_, _ = rand.Read(raw)
		session := base64.RawURLEncoding.EncodeToString(raw)
		sum := sha256.Sum256([]byte(session))
		if _, err := pool.Exec(ctx, `
			insert into sessions (user_id, token_hash, expires_at)
			values ($1::uuid, $2, now() + interval '1 day')`,
			id, base64.RawURLEncoding.EncodeToString(sum[:])); err != nil {
			t.Fatal(err)
		}
		return id, session
	}
	_, adminSession := mkUser("admin")
	_, userSession := mkUser("user")

	raw := make([]byte, 16)
	_, _ = rand.Read(raw)
	internal := hex.EncodeToString(raw)

	cfg := config.Config{BaseURL: "https://api.vabobd.top",
		AllowedOrigins:    []string{"https://vabobd.top"},
		AuthEncryptionKey: []byte(strings.Repeat("0123456789abcdef", 2))}
	authSvc := auth.NewService(cfg, pool)
	svc := NewService(pool, authSvc, cfg.BaseURL, "https://vabobd.top", internal)
	app := fiber.New()
	svc.Register(app)

	do := func(method, path, body, cookie, contentType string) (int, map[string]any, string) {
		var rdr io.Reader
		if body != "" {
			rdr = strings.NewReader(body)
		}
		req := httptest.NewRequest(method, path, rdr)
		if contentType != "" {
			req.Header.Set("Content-Type", contentType)
		}
		if cookie != "" {
			req.Header.Set("Cookie", "vabobd_session="+cookie)
		}
		req.Header.Set("Origin", "https://vabobd.top")
		resp, err := app.Test(req)
		if err != nil {
			t.Fatal(err)
		}
		defer func() { _ = resp.Body.Close() }()
		data, _ := io.ReadAll(resp.Body)
		var out map[string]any
		_ = json.Unmarshal(data, &out)
		return resp.StatusCode, out, resp.Header.Get("Location")
	}

	// DCR rejects non-loopback http redirect.
	if code, _, _ := do("POST", "/oauth/register",
		`{"client_name":"Bad","redirect_uris":["http://evil.example.com/cb"]}`,
		"", "application/json"); code != 400 {
		t.Fatalf("bad redirect register = %d", code)
	}
	code, reg, _ := do("POST", "/oauth/register",
		`{"client_name":"Test Client","redirect_uris":["https://client.example.com/cb"]}`,
		"", "application/json")
	if code != 201 {
		t.Fatalf("register = %d %v", code, reg)
	}
	clientID := reg["client_id"].(string)

	verifierBytes := make([]byte, 32)
	_, _ = rand.Read(verifierBytes)
	verifier := base64.RawURLEncoding.EncodeToString(verifierBytes)
	vsum := sha256.Sum256([]byte(verifier))
	challenge := base64.RawURLEncoding.EncodeToString(vsum[:])

	authorizeURL := func() string {
		q := url.Values{
			"client_id": {clientID}, "redirect_uri": {"https://client.example.com/cb"},
			"response_type": {"code"}, "scope": {"mcp:read mcp:write"},
			"code_challenge": {challenge}, "code_challenge_method": {"S256"},
			"state": {"xyz"},
		}
		return "/oauth/authorize?" + q.Encode()
	}

	// No session -> login redirect with next.
	if code, _, loc := do("GET", authorizeURL(), "", "", ""); code != 302 ||
		!strings.HasPrefix(loc, "https://vabobd.top/login?next=") {
		t.Fatalf("no-session authorize = %d %s", code, loc)
	}
	// Redirect mismatch -> direct 400, never redirected.
	bad := strings.Replace(authorizeURL(), "client.example.com", "evil.example.com", 1)
	if code, _, _ := do("GET", bad, "", adminSession, ""); code != 400 {
		t.Fatalf("redirect mismatch = %d", code)
	}

	// Admin session -> consent redirect; approve -> code.
	_, _, loc := do("GET", authorizeURL(), "", adminSession, "")
	consent, err := url.Parse(loc)
	if err != nil || consent.Host != "vabobd.top" {
		t.Fatalf("consent redirect = %s", loc)
	}
	requestID := consent.Query().Get("request_id")
	code, reqInfo, _ := do("GET", "/api/v1/oauth/requests/"+requestID, "", adminSession, "")
	if code != 200 || reqInfo["can_approve"] != true {
		t.Fatalf("get request = %d %v", code, reqInfo)
	}
	code, approved, _ := do("POST", "/api/v1/oauth/requests/"+requestID+"/approve",
		"", adminSession, "")
	if code != 200 {
		t.Fatalf("approve = %d %v", code, approved)
	}
	cb, _ := url.Parse(approved["redirect_url"].(string))
	authCode := cb.Query().Get("code")
	if authCode == "" || cb.Query().Get("state") != "xyz" {
		t.Fatalf("callback = %s", cb)
	}

	exchange := func(codeValue, verifierValue string) (int, map[string]any) {
		form := url.Values{
			"grant_type": {"authorization_code"}, "client_id": {clientID},
			"code": {codeValue}, "code_verifier": {verifierValue},
			"redirect_uri": {"https://client.example.com/cb"},
		}
		c, out, _ := do("POST", "/oauth/token", form.Encode(), "",
			"application/x-www-form-urlencoded")
		return c, out
	}
	// Wrong PKCE verifier fails and burns the code.
	if code, _ := exchange(authCode, verifier+"x"); code != 400 {
		t.Fatalf("wrong verifier = %d", code)
	}
	if code, _ := exchange(authCode, verifier); code != 400 {
		t.Fatalf("code reuse after failure = %d", code)
	}

	// Fresh flow for the happy path.
	_, _, loc = do("GET", authorizeURL(), "", adminSession, "")
	consent, _ = url.Parse(loc)
	requestID = consent.Query().Get("request_id")
	_, approved, _ = do("POST", "/api/v1/oauth/requests/"+requestID+"/approve", "", adminSession, "")
	cb, _ = url.Parse(approved["redirect_url"].(string))
	code, tokens := exchange(cb.Query().Get("code"), verifier)
	if code != 200 || tokens["access_token"] == nil || tokens["refresh_token"] == nil {
		t.Fatalf("exchange = %d %v", code, tokens)
	}
	access := tokens["access_token"].(string)
	refresh := tokens["refresh_token"].(string)

	// Internal validation.
	req := httptest.NewRequest("POST", "/api/v1/internal/oauth/validate",
		strings.NewReader(`{"token":"`+access+`"}`))
	req.Header.Set("Authorization", "Bearer "+internal)
	req.Header.Set("Content-Type", "application/json")
	resp, err := app.Test(req)
	if err != nil {
		t.Fatal(err)
	}
	data, _ := io.ReadAll(resp.Body)
	_ = resp.Body.Close()
	var valid map[string]any
	_ = json.Unmarshal(data, &valid)
	if valid["active"] != true || valid["role"] != "admin" {
		t.Fatalf("validate = %s", data)
	}

	// Refresh rotation, then reuse revokes the family.
	refreshForm := func(tok string) (int, map[string]any) {
		form := url.Values{"grant_type": {"refresh_token"},
			"client_id": {clientID}, "refresh_token": {tok}}
		c, out, _ := do("POST", "/oauth/token", form.Encode(), "",
			"application/x-www-form-urlencoded")
		return c, out
	}
	code, rotated := refreshForm(refresh)
	if code != 200 {
		t.Fatalf("refresh = %d %v", code, rotated)
	}
	if code, _ := refreshForm(refresh); code != 400 {
		t.Fatalf("refresh reuse = %d", code)
	}
	if code, _ := refreshForm(rotated["refresh_token"].(string)); code != 400 {
		t.Fatalf("family should be revoked, got %d", code)
	}

	// Non-admin cannot approve.
	_, _, loc = do("GET", authorizeURL(), "", userSession, "")
	consent, _ = url.Parse(loc)
	requestID = consent.Query().Get("request_id")
	if code, _, _ := do("POST", "/api/v1/oauth/requests/"+requestID+"/approve",
		"", userSession, ""); code != 403 {
		t.Fatalf("non-admin approve = %d", code)
	}
	// Deny returns access_denied.
	code, denied, _ := do("POST", "/api/v1/oauth/requests/"+requestID+"/deny",
		"", userSession, "")
	if code != 200 || !strings.Contains(denied["redirect_url"].(string), "error=access_denied") {
		t.Fatalf("deny = %d %v", code, denied)
	}
}
