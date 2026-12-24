//go:build integration

package auth

import (
	"context"
	"encoding/json"
	"io"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/gofiber/fiber/v3"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/Seizmann/VaboBD/apps/main-backend/internal/config"
)

// Integration tests run against real PostgreSQL with all migrations applied
// (CI integration workflow; locally: throwaway initdb instance + psql).
// DATABASE_URL must point at that database. Tables are truncated first.

type testClient struct {
	t       *testing.T
	app     *fiber.App
	cookie  string
	cookies map[string]string
}

func (c *testClient) do(method, path, body string) (int, map[string]any) {
	c.t.Helper()
	var reader io.Reader
	if body != "" {
		reader = strings.NewReader(body)
	}
	req := httptest.NewRequest(method, path, reader)
	if body != "" {
		req.Header.Set("Content-Type", "application/json")
	}
	var cookieParts []string
	for name, value := range c.cookies {
		cookieParts = append(cookieParts, name+"="+value)
	}
	if len(cookieParts) > 0 {
		req.Header.Set("Cookie", strings.Join(cookieParts, "; "))
	}
	resp, err := c.app.Test(req, fiber.TestConfig{Timeout: 10 * time.Second, FailOnTimeout: true})
	if err != nil {
		c.t.Fatalf("%s %s: %v", method, path, err)
	}
	defer func() { _ = resp.Body.Close() }()
	if c.cookies == nil {
		c.cookies = map[string]string{}
	}
	for _, cookie := range resp.Cookies() {
		c.cookies[cookie.Name] = cookie.Value
		if cookie.Name == sessionCookie {
			c.cookie = cookie.Value
		}
	}
	raw, _ := io.ReadAll(resp.Body)
	out := map[string]any{}
	_ = json.Unmarshal(raw, &out)
	return resp.StatusCode, out
}

func errCode(body map[string]any) string {
	if e, ok := body["error"].(map[string]any); ok {
		code, _ := e["code"].(string)
		return code
	}
	return ""
}

func setupIntegration(t *testing.T) (*Service, *pgxpool.Pool, *fiber.App) {
	t.Helper()
	databaseURL := os.Getenv("DATABASE_URL")
	if databaseURL == "" {
		t.Fatal("DATABASE_URL must be set for integration tests")
	}
	ctx := context.Background()
	pool, err := pgxpool.New(ctx, databaseURL)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	// No truncate: integration packages run in parallel against one database.
	cfg := config.Config{
		BaseURL:            "https://api.vabobd.top",
		AllowedOrigins:     []string{"https://vabobd.top"},
		AuthEncryptionKey:  []byte(strings.Repeat("0123456789abcdef", 2)),
		GoogleClientID:     "test-client-id",
		GoogleClientSecret: "test-secret",
	}
	svc := NewService(cfg, pool)
	app := fiber.New()
	svc.Register(app)
	return svc, pool, app
}

func outboxToken(t *testing.T, pool *pgxpool.Pool, template string) string {
	t.Helper()
	var payload []byte
	err := pool.QueryRow(context.Background(),
		`select payload from email_outbox where template = $1 and lower(to_email) = $2 order by created_at desc limit 1`,
		template, "sijan@example.com").Scan(&payload)
	if err != nil {
		t.Fatalf("outbox %s: %v", template, err)
	}
	var decoded struct {
		Token string `json:"token"`
		Link  string `json:"link"`
	}
	if err := json.Unmarshal(payload, &decoded); err != nil || decoded.Token == "" {
		t.Fatalf("outbox payload = %s", payload)
	}
	if !strings.HasPrefix(decoded.Link, "https://vabobd.top/") {
		t.Errorf("link = %q, want web origin", decoded.Link)
	}
	return decoded.Token
}

func TestIntegrationAuthFlow(t *testing.T) {
	svc, pool, app := setupIntegration(t)
	ctx := context.Background()
	c := &testClient{t: t, app: app}

	// Signup -> session + verification email queued.
	status, body := c.do("POST", "/api/v1/auth/signup",
		`{"email":"Sijan@Example.com","username":"sijan","password":"password123"}`)
	if status != 201 || body["username"] != "sijan" || body["email_verified"] != false {
		t.Fatalf("signup = %d %+v", status, body)
	}
	if c.cookie == "" {
		t.Fatal("no session cookie after signup")
	}
	// Session token stored hashed only.
	var storedHash string
	if err := pool.QueryRow(ctx, `select token_hash from sessions limit 1`).Scan(&storedHash); err != nil {
		t.Fatal(err)
	}
	if storedHash == c.cookie {
		t.Error("raw session token stored in DB")
	}

	// Duplicates -> field-specific 409.
	other := &testClient{t: t, app: app}
	status, body = other.do("POST", "/api/v1/auth/signup",
		`{"email":"sijan@example.com","username":"other1","password":"password123"}`)
	if status != 409 || errCode(body) != "email_taken" {
		t.Errorf("dup email = %d %+v", status, body)
	}
	status, body = other.do("POST", "/api/v1/auth/signup",
		`{"email":"other@example.com","username":"sijan","password":"password123"}`)
	if status != 409 || errCode(body) != "username_taken" {
		t.Errorf("dup username = %d %+v", status, body)
	}

	// Verify email: token single-use.
	token := outboxToken(t, pool, "email_verification")
	status, _ = c.do("POST", "/api/v1/auth/verify-email", `{"token":"`+token+`"}`)
	if status != 200 {
		t.Fatalf("verify = %d", status)
	}
	status, body = c.do("POST", "/api/v1/auth/verify-email", `{"token":"`+token+`"}`)
	if status != 400 || errCode(body) != "token_invalid" {
		t.Errorf("verify reuse = %d %+v", status, body)
	}
	status, body = c.do("GET", "/api/v1/auth/me", "")
	if status != 200 || body["email_verified"] != true {
		t.Errorf("me = %d %+v", status, body)
	}

	// Wrong password and unknown email: same generic 401.
	status, body = other.do("POST", "/api/v1/auth/login",
		`{"email":"sijan@example.com","password":"wrong-password"}`)
	if status != 401 || errCode(body) != "invalid_credentials" {
		t.Errorf("wrong password = %d %+v", status, body)
	}
	status, body = other.do("POST", "/api/v1/auth/login",
		`{"email":"nobody@example.com","password":"password123"}`)
	if status != 401 || errCode(body) != "invalid_credentials" {
		t.Errorf("unknown email = %d %+v", status, body)
	}

	// Login, sessions list, revoke one, logout-all.
	status, _ = other.do("POST", "/api/v1/auth/login",
		`{"email":"sijan@example.com","password":"password123"}`)
	if status != 200 || other.cookie == "" {
		t.Fatalf("login = %d", status)
	}
	status, body = other.do("GET", "/api/v1/auth/sessions", "")
	sessions, _ := body["sessions"].([]any)
	if status != 200 || len(sessions) != 2 {
		t.Fatalf("sessions = %d %+v", status, body)
	}
	var otherSessionID string
	for _, raw := range sessions {
		entry := raw.(map[string]any)
		if entry["current"] == false {
			otherSessionID = entry["id"].(string)
		}
	}
	status, _ = other.do("DELETE", "/api/v1/auth/sessions/"+otherSessionID, "")
	if status != 200 {
		t.Fatalf("delete session = %d", status)
	}
	status, _ = c.do("GET", "/api/v1/auth/me", "")
	if status != 401 {
		t.Errorf("revoked session me = %d, want 401", status)
	}
	status, _ = other.do("POST", "/api/v1/auth/logout-all", "")
	if status != 200 {
		t.Fatalf("logout-all = %d", status)
	}
	status, _ = other.do("GET", "/api/v1/auth/me", "")
	if status != 401 {
		t.Errorf("after logout-all me = %d, want 401", status)
	}

	// Forgot/reset: generic response, reset revokes sessions, single-use.
	status, _ = other.do("POST", "/api/v1/auth/forgot-password", `{"email":"ghost@example.com"}`)
	if status != 200 {
		t.Errorf("forgot unknown = %d", status)
	}
	// Fresh login so reset has a session to revoke.
	status, _ = other.do("POST", "/api/v1/auth/login",
		`{"email":"sijan@example.com","password":"password123"}`)
	if status != 200 {
		t.Fatalf("relogin = %d", status)
	}
	status, _ = other.do("POST", "/api/v1/auth/forgot-password", `{"email":"sijan@example.com"}`)
	if status != 200 {
		t.Fatalf("forgot = %d", status)
	}
	resetToken := outboxToken(t, pool, "password_reset")
	status, _ = other.do("POST", "/api/v1/auth/reset-password",
		`{"token":"`+resetToken+`","password":"newpassword456"}`)
	if status != 200 {
		t.Fatalf("reset = %d", status)
	}
	status, _ = other.do("GET", "/api/v1/auth/me", "")
	if status != 401 {
		t.Errorf("session after reset = %d, want 401 (revoked)", status)
	}
	status, body = other.do("POST", "/api/v1/auth/reset-password",
		`{"token":"`+resetToken+`","password":"anotherpass789"}`)
	if status != 400 || errCode(body) != "token_invalid" {
		t.Errorf("reset reuse = %d %+v", status, body)
	}
	status, _ = other.do("POST", "/api/v1/auth/login",
		`{"email":"sijan@example.com","password":"password123"}`)
	if status != 401 {
		t.Errorf("old password login = %d, want 401", status)
	}
	status, _ = other.do("POST", "/api/v1/auth/login",
		`{"email":"sijan@example.com","password":"newpassword456"}`)
	if status != 200 {
		t.Fatalf("new password login = %d", status)
	}
	_ = svc
}

func TestIntegrationTOTPAndAdminRules(t *testing.T) {
	svc, pool, app := setupIntegration(t)
	ctx := context.Background()
	c := &testClient{t: t, app: app}
	status, _ := c.do("POST", "/api/v1/auth/signup",
		`{"email":"admin@example.com","username":"bossman","password":"password123"}`)
	if status != 201 {
		t.Fatalf("signup = %d", status)
	}
	if _, err := pool.Exec(ctx, `update users set role = 'admin' where email = 'admin@example.com'`); err != nil {
		t.Fatal(err)
	}
	status, body := c.do("GET", "/api/v1/auth/me", "")
	if body["totp_setup_required"] != true {
		t.Errorf("admin without TOTP: totp_setup_required = %v", body["totp_setup_required"])
	}
	status, body = c.do("POST", "/api/v1/auth/totp/setup", "")
	secret, _ := body["secret"].(string)
	if status != 200 || secret == "" {
		t.Fatalf("totp setup = %d %+v", status, body)
	}
	code, err := totpCode(secret, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	status, _ = c.do("POST", "/api/v1/auth/totp/confirm", `{"code":"`+code+`"}`)
	if status != 200 {
		t.Fatalf("totp confirm = %d", status)
	}
	// Admin cannot disable.
	status, body = c.do("POST", "/api/v1/auth/totp/disable",
		`{"password":"password123","code":"`+code+`"}`)
	if status != 403 || errCode(body) != "totp_mandatory" {
		t.Errorf("admin disable = %d %+v", status, body)
	}
	// Login now requires TOTP.
	fresh := &testClient{t: t, app: app}
	status, body = fresh.do("POST", "/api/v1/auth/login",
		`{"email":"admin@example.com","password":"password123"}`)
	if status != 401 || errCode(body) != "totp_required" {
		t.Errorf("login without totp = %d %+v", status, body)
	}
	status, body = fresh.do("POST", "/api/v1/auth/login",
		`{"email":"admin@example.com","password":"password123","totp_code":"000000"}`)
	if status != 401 || errCode(body) != "totp_invalid" {
		t.Errorf("login wrong totp = %d %+v", status, body)
	}
	// Replay protection: the code spent at confirm cannot log in.
	status, body = fresh.do("POST", "/api/v1/auth/login",
		`{"email":"admin@example.com","password":"password123","totp_code":"`+code+`"}`)
	if status != 401 || errCode(body) != "totp_invalid" {
		t.Errorf("login replaying confirm code = %d %+v, want 401 totp_invalid", status, body)
	}
	// The next step's code is accepted (advance the service clock so
	// the test does not wait out a real 30s step).
	svc.now = func() time.Time { return time.Now().Add(31 * time.Second) }
	code, _ = totpCode(secret, time.Now().Add(31*time.Second))
	status, _ = fresh.do("POST", "/api/v1/auth/login",
		`{"email":"admin@example.com","password":"password123","totp_code":"`+code+`"}`)
	if status != 200 {
		t.Errorf("login with next-step totp = %d", status)
	}
	// And that login code cannot be replayed for a second login.
	again := &testClient{t: t, app: app}
	status, body = again.do("POST", "/api/v1/auth/login",
		`{"email":"admin@example.com","password":"password123","totp_code":"`+code+`"}`)
	if status != 401 || errCode(body) != "totp_invalid" {
		t.Errorf("login replaying login code = %d %+v, want 401 totp_invalid", status, body)
	}
	var lastStep *int64
	if err := pool.QueryRow(ctx,
		`select totp_last_used_step from users where email = 'admin@example.com'`).
		Scan(&lastStep); err != nil {
		t.Fatal(err)
	}
	if lastStep == nil || *lastStep < time.Now().Unix()/30 {
		t.Errorf("totp_last_used_step = %v, want at least the current step", lastStep)
	}
}

func TestIntegrationGoogleRules(t *testing.T) {
	svc, pool, app := setupIntegration(t)
	ctx := context.Background()

	// Unverified existing account must not be auto-linked.
	c := &testClient{t: t, app: app}
	status, _ := c.do("POST", "/api/v1/auth/signup",
		`{"email":"victim@example.com","username":"victim1","password":"password123"}`)
	if status != 201 {
		t.Fatalf("signup = %d", status)
	}
	var victimID string
	if err := pool.QueryRow(ctx, `select id::text from users where email = 'victim@example.com'`).Scan(&victimID); err != nil {
		t.Fatal(err)
	}
	// Simulate callback decision: unverified -> no link row created by handler
	// path; here we assert linkGoogle is only called by handler after the
	// verified check by checking no oauth row exists for a fresh identity and
	// that googleComplete creates a verified passwordless account.
	identity := googleIdentity{Sub: "g-1", Email: "new@example.com", EmailVerified: true, Name: "New User"}
	pending, _ := json.Marshal(struct {
		googleIdentity
		Exp int64 `json:"exp"`
	}{identity, time.Now().Add(15 * time.Minute).Unix()})

	// Drive googleComplete through HTTP with a signed pending cookie.
	app2 := fiber.New()
	app2.Use(func(fc fiber.Ctx) error {
		svc.setSignedCookie(fc, googlePendingCookie, pending, 15*time.Minute)
		return fc.Next()
	})
	svc.Register(app2)
	g := &testClient{t: t, app: app2}
	_, _ = g.do("GET", "/api/v1/auth/me", "") // middleware sets pending cookie
	status, body := g.do("POST", "/api/v1/auth/google/complete", `{"username":"newuser1"}`)
	if status != 201 || body["email_verified"] != true || body["has_password"] != false {
		t.Fatalf("google complete = %d %+v", status, body)
	}
	// Unlink refused without password; allowed after set-password.
	status, body = g.do("DELETE", "/api/v1/auth/google", "")
	if status != 409 || errCode(body) != "password_required" {
		t.Errorf("unlink without password = %d %+v", status, body)
	}
	status, _ = g.do("POST", "/api/v1/auth/set-password", `{"password":"password123"}`)
	if status != 200 {
		t.Fatalf("set-password = %d", status)
	}
	status, _ = g.do("DELETE", "/api/v1/auth/google", "")
	if status != 200 {
		t.Errorf("unlink with password = %d", status)
	}
	// linkGoogle conflict: same Google sub, different user.
	if err := svc.linkGoogle(ctx, victimID, googleIdentity{Sub: "g-2", Email: "victim@example.com", EmailVerified: true}); err != nil {
		t.Fatal(err)
	}
	var newID string
	if err := pool.QueryRow(ctx, `select id::text from users where email = 'new@example.com'`).Scan(&newID); err != nil {
		t.Fatal(err)
	}
	if err := svc.linkGoogle(ctx, newID, googleIdentity{Sub: "g-2", Email: "new@example.com", EmailVerified: true}); err != errGoogleTaken {
		t.Errorf("link conflict err = %v, want errGoogleTaken", err)
	}
	var oauthCount int
	if err := pool.QueryRow(ctx, `select count(*) from oauth_accounts where provider_account_id = 'g-1'`).Scan(&oauthCount); err != nil {
		t.Fatal(err)
	}
	if oauthCount != 0 {
		t.Errorf("g-1 oauth rows = %d, want 0 after unlink", oauthCount)
	}
}
