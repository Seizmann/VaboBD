//go:build integration

package admin

import (
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha1"
	"encoding/base32"
	"encoding/binary"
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
)

// Integration tests run against real PostgreSQL with all migrations applied
// (CI). Parallel-safe: unique runSuffix identities, no truncate, every
// query/assertion scoped to this run's own users/rows (the one global
// surface, settings, uses a run-unique key that is deleted afterwards).
// All credentials are runtime-generated; no secret literals.

type client struct {
	t       *testing.T
	app     *fiber.App
	cookies map[string]string
}

func (c *client) do(method, path, body string) (int, map[string]any, string) {
	return c.doH(method, path, body, nil)
}

func (c *client) doH(method, path, body string, headers map[string]string) (int, map[string]any, string) {
	c.t.Helper()
	var reader io.Reader
	if body != "" {
		reader = strings.NewReader(body)
	}
	req := httptest.NewRequest(method, path, reader)
	if body != "" {
		req.Header.Set("Content-Type", "application/json")
	}
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	var parts []string
	for n, v := range c.cookies {
		parts = append(parts, n+"="+v)
	}
	if len(parts) > 0 {
		req.Header.Set("Cookie", strings.Join(parts, "; "))
	}
	resp, err := c.app.Test(req, fiber.TestConfig{Timeout: 15 * time.Second, FailOnTimeout: true})
	if err != nil {
		c.t.Fatalf("%s %s: %v", method, path, err)
	}
	defer func() { _ = resp.Body.Close() }()
	if c.cookies == nil {
		c.cookies = map[string]string{}
	}
	for _, cookie := range resp.Cookies() {
		c.cookies[cookie.Name] = cookie.Value
	}
	raw, _ := io.ReadAll(resp.Body)
	out := map[string]any{}
	_ = json.Unmarshal(raw, &out)
	return resp.StatusCode, out, string(raw)
}

func errCode(body map[string]any) string {
	if e, ok := body["error"].(map[string]any); ok {
		code, _ := e["code"].(string)
		return code
	}
	return ""
}

func randHex(t *testing.T, n int) string {
	t.Helper()
	buf := make([]byte, n)
	if _, err := rand.Read(buf); err != nil {
		t.Fatal(err)
	}
	return hex.EncodeToString(buf)
}

var runSuffix = fmt.Sprintf("%d", time.Now().UnixNano()%100000000)

func setup(t *testing.T) (*pgxpool.Pool, *fiber.App, string) {
	t.Helper()
	databaseURL := os.Getenv("DATABASE_URL")
	if databaseURL == "" {
		t.Fatal("DATABASE_URL must be set for integration tests")
	}
	pool, err := pgxpool.New(context.Background(), databaseURL)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	key := make([]byte, 32)
	if _, err := rand.Read(key); err != nil {
		t.Fatal(err)
	}
	cfg := config.Config{
		BaseURL:           "https://api.vabobd.top",
		AllowedOrigins:    []string{"https://vabobd.top", "https://officia.vabobd.top"},
		AuthEncryptionKey: key,
	}
	authSvc := auth.NewService(cfg, pool)
	app := fiber.New()
	authSvc.Register(app)
	NewService(pool, authSvc).Register(app)
	return pool, app, "Pw" + randHex(t, 12)
}

func signupVerified(t *testing.T, pool *pgxpool.Pool, app *fiber.App, name, password string) (*client, string, string) {
	t.Helper()
	c := &client{t: t, app: app}
	username := name + runSuffix
	email := username + "@example.com"
	status, body, _ := c.do("POST", "/api/v1/auth/signup", fmt.Sprintf(
		`{"email":%q,"username":%q,"display_name":%q,"password":%q}`,
		email, username, name, password))
	if status != 201 {
		t.Fatalf("signup %s: %d %v", name, status, body)
	}
	var userID string
	err := pool.QueryRow(context.Background(),
		`update users set email_verified_at = now() where email = $1 returning id::text`,
		email).Scan(&userID)
	if err != nil {
		t.Fatal(err)
	}
	return c, userID, username
}

// totpCodeAt computes an RFC 6238 code for the secret returned by
// /auth/totp/setup (the auth package's helper is unexported).
func totpCodeAt(t *testing.T, secret string, at time.Time) string {
	t.Helper()
	key, err := base32.StdEncoding.WithPadding(base32.NoPadding).
		DecodeString(strings.ToUpper(strings.TrimSpace(secret)))
	if err != nil {
		t.Fatalf("decode totp secret: %v", err)
	}
	var counter [8]byte
	binary.BigEndian.PutUint64(counter[:], uint64(at.Unix()/30))
	mac := hmac.New(sha1.New, key)
	mac.Write(counter[:])
	sum := mac.Sum(nil)
	offset := sum[len(sum)-1] & 0x0f
	value := (uint32(sum[offset])&0x7f)<<24 | uint32(sum[offset+1])<<16 |
		uint32(sum[offset+2])<<8 | uint32(sum[offset+3])
	return fmt.Sprintf("%06d", value%1000000)
}

func enableTOTP(t *testing.T, c *client) {
	t.Helper()
	status, body, _ := c.do("POST", "/api/v1/auth/totp/setup", "")
	if status != 200 {
		t.Fatalf("totp setup: %d %v", status, body)
	}
	secret, _ := body["secret"].(string)
	if secret == "" {
		t.Fatalf("totp setup returned no secret: %v", body)
	}
	code := totpCodeAt(t, secret, time.Now())
	status, body, _ = c.do("POST", "/api/v1/auth/totp/confirm",
		fmt.Sprintf(`{"code":%q}`, code))
	if status != 200 {
		t.Fatalf("totp confirm: %d %v", status, body)
	}
}

func setRole(t *testing.T, pool *pgxpool.Pool, userID, role string) {
	t.Helper()
	if _, err := pool.Exec(context.Background(),
		`update users set role = $2 where id = $1::uuid`, userID, role); err != nil {
		t.Fatal(err)
	}
}

func TestIntegrationAdminFlow(t *testing.T) {
	pool, app, password := setup(t)
	ctx := context.Background()

	adminC, adminID, _ := signupVerified(t, pool, app, "aadm", password)
	modC, modID, _ := signupVerified(t, pool, app, "amod", password)
	userC, _, _ := signupVerified(t, pool, app, "auser", password)
	targetC, targetID, targetName := signupVerified(t, pool, app, "atgt", password)
	applicantC, applicantID, _ := signupVerified(t, pool, app, "aapp", password)
	_ = applicantC
	rejecteeC, rejecteeID, _ := signupVerified(t, pool, app, "arej", password)
	_ = rejecteeC
	setRole(t, pool, adminID, "admin")
	setRole(t, pool, modID, "moderator")

	// Guest: 401. Regular user: 403 forbidden. Staff without TOTP: 403
	// totp_setup_required on reads and mutations alike (§13 mandatory 2FA).
	guest := &client{t: t, app: app}
	if status, _, _ := guest.do("GET", "/api/v1/admin/stats", ""); status != 401 {
		t.Errorf("guest stats = %d, want 401", status)
	}
	if status, body, _ := userC.do("GET", "/api/v1/admin/stats", ""); status != 403 || errCode(body) != "forbidden" {
		t.Errorf("user stats = %d %v, want 403 forbidden", status, body)
	}
	if status, body, _ := adminC.do("GET", "/api/v1/admin/stats", ""); status != 403 || errCode(body) != "totp_setup_required" {
		t.Errorf("admin without TOTP stats = %d %v, want 403 totp_setup_required", status, body)
	}
	if status, body, _ := modC.do("PATCH", "/api/v1/admin/users/"+targetID+"/role", `{"role":"moderator"}`); status != 403 || errCode(body) != "totp_setup_required" {
		t.Errorf("mod without TOTP mutation = %d %v, want 403 totp_setup_required", status, body)
	}

	enableTOTP(t, adminC)
	enableTOTP(t, modC)

	// Stats shape (global counts: assert presence/type, not exact values).
	status, body, _ := adminC.do("GET", "/api/v1/admin/stats", "")
	if status != 200 {
		t.Fatalf("stats = %d %v", status, body)
	}
	for _, key := range []string{"users_total", "users_by_status", "users_by_role",
		"posts_total", "posts_by_status", "pending_posts", "open_reports",
		"comments_total", "pending_trainer_applications"} {
		if _, ok := body[key]; !ok {
			t.Errorf("stats missing %q: %v", key, body)
		}
	}
	if _, ok := body["posts_by_status"].(map[string]any)["pending"]; !ok {
		t.Errorf("posts_by_status missing pending: %v", body["posts_by_status"])
	}

	// Users list scoped by run suffix + cursor pagination.
	status, body, _ = modC.do("GET", "/api/v1/admin/users?search="+runSuffix+"&limit=2", "")
	if status != 200 {
		t.Fatalf("mod list users = %d %v", status, body)
	}
	page1 := body["users"].([]any)
	next, _ := body["next_cursor"].(string)
	if len(page1) != 2 || next == "" {
		t.Fatalf("users page1 = %d next=%q", len(page1), next)
	}
	status, body, _ = modC.do("GET", "/api/v1/admin/users?search="+runSuffix+"&limit=2&cursor="+next, "")
	if status != 200 || len(body["users"].([]any)) == 0 {
		t.Fatalf("users page2 = %d %v", status, body)
	}
	for _, u := range body["users"].([]any) {
		for _, first := range page1 {
			if u.(map[string]any)["id"] == first.(map[string]any)["id"] {
				t.Errorf("cursor pagination repeated user %v", u)
			}
		}
	}
	if status, body, _ := adminC.do("GET", "/api/v1/admin/users?cursor=bad!!", ""); status != 400 || errCode(body) != "invalid_cursor" {
		t.Errorf("bad cursor = %d %v", status, body)
	}
	if status, _, _ := adminC.do("GET", "/api/v1/admin/users?role=bogus", ""); status != 400 {
		t.Errorf("bad role filter = %d, want 400", status)
	}

	// User detail.
	status, body, _ = adminC.do("GET", "/api/v1/admin/users/"+targetID, "")
	if status != 200 || body["user"].(map[string]any)["username"] != targetName {
		t.Fatalf("user detail = %d %v", status, body)
	}
	if _, ok := body["counts"].(map[string]any)["posts"]; !ok {
		t.Errorf("user detail counts missing posts: %v", body)
	}
	if status, _, _ := adminC.do("GET", "/api/v1/admin/users/11111111-1111-1111-1111-111111111111", ""); status != 404 {
		t.Errorf("missing user = %d, want 404", status)
	}

	// Moderator is read-only; CSRF Origin check on mutations.
	if status, body, _ := modC.do("PATCH", "/api/v1/admin/users/"+targetID+"/role", `{"role":"moderator"}`); status != 403 || errCode(body) != "forbidden" {
		t.Errorf("mod patch role = %d %v, want 403 forbidden", status, body)
	}
	if status, body, _ := adminC.doH("PATCH", "/api/v1/admin/users/"+targetID+"/trust-level",
		`{"trust_level":"trusted"}`, map[string]string{"Origin": "https://evil.example.com"}); status != 403 || errCode(body) != "csrf_origin_mismatch" {
		t.Errorf("csrf origin = %d %v, want 403 csrf_origin_mismatch", status, body)
	}

	// Role changes: invalid, self-demote, promote (new mod gated by TOTP),
	// demote back.
	if status, _, _ := adminC.do("PATCH", "/api/v1/admin/users/"+targetID+"/role", `{"role":"superuser"}`); status != 400 {
		t.Errorf("invalid role = %d, want 400", status)
	}
	if status, body, _ := adminC.do("PATCH", "/api/v1/admin/users/"+adminID+"/role", `{"role":"user"}`); status != 403 || errCode(body) != "cannot_demote_self" {
		t.Errorf("self demote = %d %v, want 403 cannot_demote_self", status, body)
	}
	status, body, _ = adminC.do("PATCH", "/api/v1/admin/users/"+targetID+"/role", `{"role":"moderator"}`)
	if status != 200 || body["user"].(map[string]any)["role"] != "moderator" {
		t.Fatalf("promote target = %d %v", status, body)
	}
	if status, body, _ := targetC.do("GET", "/api/v1/admin/stats", ""); status != 403 || errCode(body) != "totp_setup_required" {
		t.Errorf("new moderator without TOTP = %d %v", status, body)
	}
	if status, _, _ := adminC.do("PATCH", "/api/v1/admin/users/"+targetID+"/role", `{"role":"user"}`); status != 200 {
		t.Errorf("demote target back = %d", status)
	}

	// Trust level.
	status, body, _ = adminC.doH("PATCH", "/api/v1/admin/users/"+targetID+"/trust-level",
		`{"trust_level":"trusted"}`, map[string]string{"Origin": "https://officia.vabobd.top"})
	if status != 200 || body["user"].(map[string]any)["trust_level"] != "trusted" {
		t.Fatalf("trust level = %d %v", status, body)
	}
	if status, _, _ := adminC.do("PATCH", "/api/v1/admin/users/"+targetID+"/trust-level", `{"trust_level":"vip"}`); status != 400 {
		t.Errorf("invalid trust level = %d, want 400", status)
	}

	// Status: suspend cuts the target's session; reactivate + fresh login.
	if status, body, _ := adminC.do("PATCH", "/api/v1/admin/users/"+adminID+"/status", `{"status":"banned"}`); status != 403 || errCode(body) != "cannot_change_own_status" {
		t.Errorf("self ban = %d %v", status, body)
	}
	if status, _, _ := adminC.do("PATCH", "/api/v1/admin/users/"+targetID+"/status", `{"status":"deleted"}`); status != 400 {
		t.Errorf("deleted status via admin = %d, want 400", status)
	}
	if status, _, _ := adminC.do("PATCH", "/api/v1/admin/users/"+targetID+"/status", `{"status":"suspended"}`); status != 200 {
		t.Fatalf("suspend target = %d", status)
	}
	// Sessions are revoked on suspend, so /me is 401 (session gone).
	if status, _, _ := targetC.do("GET", "/api/v1/auth/me", ""); status != 401 {
		t.Errorf("suspended target /me = %d, want 401", status)
	}
	if status, _, _ := adminC.do("PATCH", "/api/v1/admin/users/"+targetID+"/status", `{"status":"active"}`); status != 200 {
		t.Fatalf("reactivate target = %d", status)
	}
	targetEmail := targetName + "@example.com"
	if status, _, _ := targetC.do("POST", "/api/v1/auth/login",
		fmt.Sprintf(`{"email":%q,"password":%q}`, targetEmail, password)); status != 200 {
		t.Errorf("reactivated target login = %d, want 200", status)
	}

	// Trainer badge grant/revoke; founding badge is permanent.
	status, body, _ = adminC.do("POST", "/api/v1/admin/users/"+targetID+"/trainer-badge", `{"founding":true}`)
	user := body["user"].(map[string]any)
	if status != 200 || user["trainer_status"] != "approved" || user["is_founding_trainer"] != true {
		t.Fatalf("grant badge = %d %v", status, body)
	}
	status, body, _ = adminC.do("DELETE", "/api/v1/admin/users/"+targetID+"/trainer-badge", "")
	user = body["user"].(map[string]any)
	if status != 200 || user["trainer_status"] != "revoked" || user["is_founding_trainer"] != true {
		t.Fatalf("revoke badge = %d %v (founding must be preserved)", status, body)
	}
	status, body, _ = adminC.do("POST", "/api/v1/admin/users/"+targetID+"/trainer-badge", "")
	user = body["user"].(map[string]any)
	if status != 200 || user["trainer_status"] != "approved" || user["is_founding_trainer"] != true {
		t.Fatalf("re-grant badge = %d %v", status, body)
	}

	// Trainer applications (inserted directly: no user-facing apply
	// endpoint exists yet).
	insertApplication := func(userID string) string {
		var id string
		err := pool.QueryRow(ctx, `
			insert into trainer_applications (user_id, message) values ($1::uuid, $2)
			returning id::text`, userID, "application "+runSuffix).Scan(&id)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := pool.Exec(ctx,
			`update profiles set trainer_status = 'pending' where user_id = $1::uuid`, userID); err != nil {
			t.Fatal(err)
		}
		return id
	}
	approveID := insertApplication(applicantID)
	rejectID := insertApplication(rejecteeID)

	status, body, _ = modC.do("GET", "/api/v1/admin/trainer-applications?search="+runSuffix, "")
	if status != 200 || len(body["applications"].([]any)) != 2 {
		t.Fatalf("list applications = %d %v", status, body)
	}
	if status, _, _ := modC.do("POST", "/api/v1/admin/trainer-applications/"+approveID+"/approve", ""); status != 403 {
		t.Errorf("mod approve application = %d, want 403 (admin-only)", status)
	}
	status, body, _ = adminC.do("POST", "/api/v1/admin/trainer-applications/"+approveID+"/approve", `{"founding":true}`)
	appBody := body["application"].(map[string]any)
	if status != 200 || appBody["status"] != "approved" ||
		appBody["user"].(map[string]any)["trainer_status"] != "approved" ||
		appBody["user"].(map[string]any)["is_founding_trainer"] != true {
		t.Fatalf("approve application = %d %v", status, body)
	}
	if status, body, _ := adminC.do("POST", "/api/v1/admin/trainer-applications/"+approveID+"/approve", ""); status != 409 || errCode(body) != "invalid_state" {
		t.Errorf("re-approve = %d %v, want 409 invalid_state", status, body)
	}
	if status, body, _ := adminC.do("POST", "/api/v1/admin/trainer-applications/"+rejectID+"/reject", `{}`); status != 400 || errCode(body) != "reason_required" {
		t.Errorf("reject without reason = %d %v", status, body)
	}
	status, body, _ = adminC.do("POST", "/api/v1/admin/trainer-applications/"+rejectID+"/reject",
		`{"reason":"Not enough published posts yet"}`)
	appBody = body["application"].(map[string]any)
	if status != 200 || appBody["status"] != "rejected" ||
		appBody["user"].(map[string]any)["trainer_status"] != "none" {
		t.Fatalf("reject application = %d %v", status, body)
	}
	// Notifications landed for both applicants.
	for userID, typ := range map[string]string{
		applicantID: "trainer_approved", rejecteeID: "trainer_rejected",
	} {
		var n int
		err := pool.QueryRow(ctx,
			`select count(*) from notifications where user_id = $1::uuid and type = $2`,
			userID, typ).Scan(&n)
		if err != nil || n != 1 {
			t.Errorf("notifications %s for %s = %d err=%v, want 1", typ, userID, n, err)
		}
	}

	// Admin post list scoped by unique title.
	// Reuse a seeded category: inserting one would break other packages'
	// seeded-category assertions on the shared integration database.
	var categoryID string
	err := pool.QueryRow(ctx,
		`select id::text from categories where slug = 'other'`).Scan(&categoryID)
	if err != nil {
		t.Fatal(err)
	}
	title := "Admin pending post " + runSuffix
	if _, err := pool.Exec(ctx, `
		insert into posts (author_id, category_id, title, slug, status)
		values ($1::uuid, $2::uuid, $3, $4, 'pending')`,
		targetID, categoryID, title, "admin-pending-"+runSuffix); err != nil {
		t.Fatal(err)
	}
	status, body, _ = modC.do("GET", "/api/v1/admin/posts?status=pending&search="+runSuffix, "")
	if status != 200 || len(body["posts"].([]any)) != 1 ||
		body["posts"].([]any)[0].(map[string]any)["title"] != title {
		t.Fatalf("admin posts = %d %v", status, body)
	}
	if status, _, _ := adminC.do("GET", "/api/v1/admin/posts?status=bogus", ""); status != 400 {
		t.Errorf("bad post status = %d, want 400", status)
	}

	// Settings: list seeded, patch a run-unique key with type validation.
	status, body, _ = modC.do("GET", "/api/v1/admin/settings", "")
	if status != 200 {
		t.Fatalf("mod list settings = %d %v", status, body)
	}
	foundSeed := false
	for _, item := range body["settings"].([]any) {
		if item.(map[string]any)["key"] == "mcp_publishing_enabled" {
			foundSeed = true
		}
	}
	if !foundSeed {
		t.Errorf("settings missing seeded mcp_publishing_enabled: %v", body)
	}
	settingKey := "test_admin_" + runSuffix
	if _, err := pool.Exec(ctx,
		`insert into settings (key, value, description) values ($1, to_jsonb(7), 'integration test')`,
		settingKey); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_, _ = pool.Exec(context.Background(), `delete from settings where key = $1`, settingKey)
	})
	if status, _, _ := modC.do("PATCH", "/api/v1/admin/settings/"+settingKey, `{"value":9}`); status != 403 {
		t.Errorf("mod patch setting = %d, want 403", status)
	}
	status, body, _ = adminC.do("PATCH", "/api/v1/admin/settings/"+settingKey, `{"value":9}`)
	if status != 200 || body["setting"].(map[string]any)["value"].(float64) != 9 {
		t.Fatalf("patch setting = %d %v", status, body)
	}
	for _, bad := range []string{`{"value":"9"}`, `{"value":1.5}`, `{"value":-1}`, `{"value":true}`, `{}`} {
		if status, body, _ := adminC.do("PATCH", "/api/v1/admin/settings/"+settingKey, bad); status != 400 {
			t.Errorf("patch setting %s = %d %v, want 400", bad, status, body)
		}
	}
	if status, _, _ := adminC.do("PATCH", "/api/v1/admin/settings/no_such_key_"+runSuffix, `{"value":1}`); status != 404 {
		t.Errorf("patch unknown setting = %d, want 404", status)
	}

	// Email outbox: own row, payload token/link must never be returned.
	outboxToken := randHex(t, 24)
	outboxEmail := "outbox" + runSuffix + "@example.com"
	payload := fmt.Sprintf(`{"token":%q,"link":"https://vabobd.top/verify-email?token=%s","name":"x"}`,
		outboxToken, outboxToken)
	var outboxID string
	err = pool.QueryRow(ctx, `
		insert into email_outbox (to_email, template, payload)
		values ($1, 'email_verification', $2::jsonb) returning id::text`,
		outboxEmail, payload).Scan(&outboxID)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_, _ = pool.Exec(context.Background(), `delete from email_outbox where id = $1::uuid`, outboxID)
	})
	if status, _, _ := modC.do("GET", "/api/v1/admin/email-outbox", ""); status != 403 {
		t.Errorf("mod email outbox = %d, want 403 (admin-only)", status)
	}
	status, body, raw := adminC.do("GET", "/api/v1/admin/email-outbox?status=queued&search="+outboxEmail, "")
	if status != 200 || len(body["emails"].([]any)) != 1 {
		t.Fatalf("email outbox = %d %v", status, body)
	}
	if strings.Contains(raw, outboxToken) {
		t.Errorf("email outbox leaked raw token: %s", raw)
	}
	gotPayload := body["emails"].([]any)[0].(map[string]any)["payload"].(map[string]any)
	if gotPayload["token"] != "[redacted]" || gotPayload["link"] != "[redacted]" || gotPayload["name"] != "x" {
		t.Errorf("outbox payload redaction = %v", gotPayload)
	}
	if status, _, _ := adminC.do("GET", "/api/v1/admin/email-outbox?status=bogus", ""); status != 400 {
		t.Errorf("bad outbox status = %d, want 400", status)
	}

	// Audit log: admin-only, scoped to this run's actor, contains the
	// mutations above.
	if status, _, _ := modC.do("GET", "/api/v1/admin/audit-log", ""); status != 403 {
		t.Errorf("mod audit log = %d, want 403 (admin-only)", status)
	}
	status, body, _ = adminC.do("GET", "/api/v1/admin/audit-log?actor_id="+adminID+"&limit=50", "")
	if status != 200 {
		t.Fatalf("audit log = %d %v", status, body)
	}
	actions := map[string]bool{}
	for _, entry := range body["entries"].([]any) {
		actions[entry.(map[string]any)["action"].(string)] = true
	}
	for _, want := range []string{"user.role_changed", "user.status_changed",
		"user.trust_level_changed", "user.trainer_badge_granted",
		"user.trainer_badge_revoked", "trainer_application.approved",
		"trainer_application.rejected", "setting.updated"} {
		if !actions[want] {
			t.Errorf("audit log missing %q (have %v)", want, actions)
		}
	}
}

// Verified badge (owner decision 2026-12-24): admins AND moderators grant
// and revoke; regular users cannot; grant/revoke are idempotent with one
// audit row + one notification per actual change.
func TestIntegrationVerifiedBadge(t *testing.T) {
	pool, app, password := setup(t)
	ctx := context.Background()

	adminC, adminID, _ := signupVerified(t, pool, app, "vadm", password)
	modC, modID, _ := signupVerified(t, pool, app, "vmod", password)
	userC, _, _ := signupVerified(t, pool, app, "vuser", password)
	_, targetID, _ := signupVerified(t, pool, app, "vtgt", password)
	setRole(t, pool, adminID, "admin")
	setRole(t, pool, modID, "moderator")
	enableTOTP(t, adminC)
	enableTOTP(t, modC)

	grant := "/api/v1/admin/users/" + targetID + "/verified-badge"
	guest := &client{t: t, app: app}
	if status, _, _ := guest.do("POST", grant, ""); status != 401 {
		t.Errorf("guest grant = %d, want 401", status)
	}
	if status, body, _ := userC.do("POST", grant, ""); status != 403 || errCode(body) != "forbidden" {
		t.Errorf("regular user grant = %d %v, want 403 forbidden", status, body)
	}

	// Moderator grants (the owner-decided exception to read-only mods).
	status, body, _ := modC.do("POST", grant, "")
	user := body["user"].(map[string]any)
	if status != 200 || user["is_verified"] != true || user["verified_at"] == nil {
		t.Fatalf("mod grant = %d %v", status, body)
	}
	// Repeat grant is a no-op: still 200, no second audit/notification.
	if status, body, _ := adminC.do("POST", grant, ""); status != 200 ||
		body["user"].(map[string]any)["is_verified"] != true {
		t.Fatalf("repeat grant = %d %v", status, body)
	}

	// Admin revokes; repeat revoke is also a no-op.
	status, body, _ = adminC.do("DELETE", grant, "")
	user = body["user"].(map[string]any)
	if status != 200 || user["is_verified"] != false || user["verified_at"] != nil {
		t.Fatalf("admin revoke = %d %v", status, body)
	}
	if status, _, _ := modC.do("DELETE", grant, ""); status != 200 {
		t.Fatalf("repeat revoke = %d", status)
	}

	// Exactly one audit row and one notification per actual change.
	for action, want := range map[string]int{
		"user.verified_badge_granted": 1,
		"user.verified_badge_revoked": 1,
	} {
		var n int
		err := pool.QueryRow(ctx,
			`select count(*) from audit_log where entity_id = $1 and action = $2`,
			targetID, action).Scan(&n)
		if err != nil || n != want {
			t.Errorf("audit %s = %d err=%v, want %d", action, n, err, want)
		}
	}
	for typ, want := range map[string]int{
		"account_verified":     1,
		"verification_removed": 1,
	} {
		var n int
		err := pool.QueryRow(ctx,
			`select count(*) from notifications where user_id = $1::uuid and type = $2`,
			targetID, typ).Scan(&n)
		if err != nil || n != want {
			t.Errorf("notification %s = %d err=%v, want %d", typ, n, err, want)
		}
	}

	// verified_by records the granting moderator; clearing on revoke.
	if status, _, _ := modC.do("POST", grant, ""); status != 200 {
		t.Fatalf("mod re-grant = %d", status)
	}
	var verifiedBy *string
	if err := pool.QueryRow(ctx,
		`select verified_by::text from profiles where user_id = $1::uuid`,
		targetID).Scan(&verifiedBy); err != nil || verifiedBy == nil || *verifiedBy != modID {
		t.Errorf("verified_by = %v err=%v, want moderator %s", verifiedBy, err, modID)
	}
}
