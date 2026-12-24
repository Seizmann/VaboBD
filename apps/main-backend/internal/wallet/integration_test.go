//go:build integration

package wallet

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
	"sync"
	"testing"
	"time"

	"github.com/gofiber/fiber/v3"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/Seizmann/VaboBD/apps/main-backend/internal/auth"
	"github.com/Seizmann/VaboBD/apps/main-backend/internal/config"
)

// Integration tests run against real PostgreSQL with all migrations
// applied (CI / local throwaway). Parallel-safe: unique runSuffix
// identities, no truncate, assertions scoped to own users/posts. The
// earning job is global by design; it is idempotent, so processing
// other packages' rows is harmless.

var runSuffix = fmt.Sprintf("%d", time.Now().UnixNano()%100000000)

type client struct {
	t       *testing.T
	app     *fiber.App
	cookies map[string]string
	ua      string
}

func (c *client) do(method, path, body string) (int, map[string]any) {
	c.t.Helper()
	var reader io.Reader
	if body != "" {
		reader = strings.NewReader(body)
	}
	req := httptest.NewRequest(method, path, reader)
	if body != "" {
		req.Header.Set("Content-Type", "application/json")
	}
	ua := c.ua
	if ua == "" {
		ua = "Mozilla/5.0 (Linux; Android 14) AppleWebKit/537.36 Chrome/120 Mobile Safari/537.36"
	}
	req.Header.Set("User-Agent", ua)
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
	return resp.StatusCode, out
}

func errCode(body map[string]any) string {
	if e, ok := body["error"].(map[string]any); ok {
		code, _ := e["code"].(string)
		return code
	}
	return ""
}

func setup(t *testing.T) (*pgxpool.Pool, *fiber.App, *Service) {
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
	cfg := config.Config{
		BaseURL:           "https://api.vabobd.top",
		AllowedOrigins:    []string{"https://vabobd.top", "https://officia.vabobd.top"},
		AuthEncryptionKey: []byte(strings.Repeat("0123456789abcdef", 2)),
	}
	authSvc := auth.NewService(cfg, pool)
	// Runtime-generated payout key (step 17): payout methods are stored
	// encrypted; no secret literals in the repo.
	payoutKey := make([]byte, 32)
	if _, err := rand.Read(payoutKey); err != nil {
		t.Fatal(err)
	}
	svc := NewService(pool, authSvc, cfg.AuthEncryptionKey).
		WithPayoutEncryptionKey(payoutKey)
	app := fiber.New()
	authSvc.Register(app)
	svc.Register(app)
	return pool, app, svc
}

func signupVerified(t *testing.T, pool *pgxpool.Pool, app *fiber.App, name string) (*client, string) {
	t.Helper()
	c := &client{t: t, app: app}
	username := name + runSuffix
	email := username + "@example.com"
	status, body := c.do("POST", "/api/v1/auth/signup", fmt.Sprintf(
		`{"email":%q,"username":%q,"display_name":%q,"password":"password123"}`,
		email, username, name))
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
	return c, userID
}

func randHex(t *testing.T, n int) string {
	t.Helper()
	buf := make([]byte, n)
	if _, err := rand.Read(buf); err != nil {
		t.Fatal(err)
	}
	return hex.EncodeToString(buf)
}

// makePost inserts a post directly (posts API is covered by its package).
func makePost(t *testing.T, pool *pgxpool.Pool, authorID, status string) (string, string) {
	t.Helper()
	slug := "wallet-test-" + randHex(t, 6)
	var id string
	err := pool.QueryRow(context.Background(), `
		insert into posts (author_id, category_id, title, slug, status, published_at)
		select $1::uuid, id, 'Wallet test post', $2, $3,
		       case when $3 = 'published' then now() end
		from categories where slug = 'tips-and-tricks'
		returning id::text`, authorID, slug, status).Scan(&id)
	if err != nil {
		t.Fatal(err)
	}
	return id, slug
}

func setTrainer(t *testing.T, pool *pgxpool.Pool, userID string) {
	t.Helper()
	if _, err := pool.Exec(context.Background(),
		`update profiles set trainer_status = 'approved' where user_id = $1::uuid`,
		userID); err != nil {
		t.Fatal(err)
	}
}

func viewPing(t *testing.T, c *client, slug, body string) (int, map[string]any) {
	t.Helper()
	return c.do("POST", "/api/v1/posts/"+slug+"/view", body)
}

func TestIntegrationViewCountingAndValidity(t *testing.T) {
	pool, app, _ := setup(t)
	authorC, authorID := signupVerified(t, pool, app, "waut")
	setTrainer(t, pool, authorID)
	_, slug := makePost(t, pool, authorID, "published")

	readerC, _ := signupVerified(t, pool, app, "wrea")
	staffC, staffID := signupVerified(t, pool, app, "wmod")
	if _, err := pool.Exec(context.Background(),
		`update users set role = 'moderator' where id = $1::uuid`, staffID); err != nil {
		t.Fatal(err)
	}
	guest := &client{t: t, app: app}

	// Guest light ping counts publicly once; repeat does not.
	status, body := viewPing(t, guest, slug, `{"active_seconds":0,"scrolled":false,"anonymous_id":"anon-a"}`)
	if status != 200 || body["counted"] != true || body["valid"] != false || body["view_count"] != float64(1) {
		t.Fatalf("guest light ping: %d %v", status, body)
	}
	_, body = viewPing(t, guest, slug, `{"active_seconds":0,"scrolled":false,"anonymous_id":"anon-a"}`)
	if body["counted"] != false || body["view_count"] != float64(1) {
		t.Fatalf("guest repeat ping: %v", body)
	}
	// Same guest reaching the threshold becomes valid, still one count.
	_, body = viewPing(t, guest, slug, `{"active_seconds":45,"scrolled":true,"anonymous_id":"anon-a"}`)
	if body["counted"] != false || body["valid"] != true {
		t.Fatalf("guest valid ping: %v", body)
	}
	// A different anonymous id is a different reader.
	_, body = viewPing(t, guest, slug, `{"active_seconds":45,"scrolled":true,"anonymous_id":"anon-b"}`)
	if body["counted"] != true || body["valid"] != true || body["view_count"] != float64(2) {
		t.Fatalf("second guest: %v", body)
	}

	// Reader under threshold / without scroll is not valid, then valid.
	_, body = viewPing(t, readerC, slug, `{"active_seconds":29,"scrolled":true}`)
	if body["valid"] != false {
		t.Fatalf("29s reader: %v", body)
	}
	_, body = viewPing(t, readerC, slug, `{"active_seconds":60,"scrolled":false}`)
	if body["valid"] != false {
		t.Fatalf("no-scroll reader: %v", body)
	}
	_, body = viewPing(t, readerC, slug, `{"active_seconds":60,"scrolled":true}`)
	if body["valid"] != true || body["counted"] != false {
		t.Fatalf("valid reader: %v", body)
	}

	// Author and staff count publicly but never earn.
	_, body = viewPing(t, authorC, slug, `{"active_seconds":120,"scrolled":true}`)
	if body["counted"] != true || body["valid"] != false {
		t.Fatalf("author ping: %v", body)
	}
	_, body = viewPing(t, staffC, slug, `{"active_seconds":120,"scrolled":true}`)
	if body["counted"] != true || body["valid"] != false {
		t.Fatalf("staff ping: %v", body)
	}

	// Bots neither count nor validate.
	bot := &client{t: t, app: app, ua: "Googlebot/2.1 (+http://www.google.com/bot.html)"}
	before := body["view_count"]
	_, body = viewPing(t, bot, slug, `{"active_seconds":120,"scrolled":true,"anonymous_id":"bot-1"}`)
	if body["counted"] != false || body["valid"] != false || body["view_count"] != before {
		t.Fatalf("bot ping: %v (before %v)", body, before)
	}

	// Non-trainer author's post: public count yes, earning valid no.
	plainC, plainID := signupVerified(t, pool, app, "wpln")
	_ = plainC
	_, plainSlug := makePost(t, pool, plainID, "published")
	_, body = viewPing(t, guest, plainSlug, `{"active_seconds":120,"scrolled":true,"anonymous_id":"anon-c"}`)
	if body["counted"] != true || body["valid"] != false {
		t.Fatalf("non-trainer post ping: %v", body)
	}

	// Unpublished post 404s.
	_, draftSlug := makePost(t, pool, authorID, "draft")
	status, _ = viewPing(t, guest, draftSlug, `{"active_seconds":0,"scrolled":false}`)
	if status != 404 {
		t.Fatalf("draft ping status=%d want 404", status)
	}

	// Daily aggregate matches the public count (5 readers today).
	var daily, viewCount int64
	err := pool.QueryRow(context.Background(), `
		select coalesce(sum(views),0) from post_views_daily d
		join posts p on p.id = d.post_id where p.slug = $1`, slug).Scan(&daily)
	if err != nil {
		t.Fatal(err)
	}
	err = pool.QueryRow(context.Background(),
		`select view_count from posts where slug = $1`, slug).Scan(&viewCount)
	if err != nil {
		t.Fatal(err)
	}
	if daily != 5 || viewCount != 5 {
		t.Fatalf("daily=%d view_count=%d want 5/5", daily, viewCount)
	}
	var validRows int64
	err = pool.QueryRow(context.Background(), `
		select count(*) from post_earning_views v
		join posts p on p.id = v.post_id where p.slug = $1 and v.is_valid`, slug).Scan(&validRows)
	if err != nil {
		t.Fatal(err)
	}
	if validRows != 3 {
		t.Fatalf("valid rows=%d want 3 (2 guests + reader)", validRows)
	}
}

func insertValidViews(t *testing.T, pool *pgxpool.Pool, postID string, day time.Time, n int) {
	t.Helper()
	for i := 0; i < n; i++ {
		if _, err := pool.Exec(context.Background(), `
			insert into post_earning_views (post_id, reader_hash, view_date, active_seconds, is_valid)
			values ($1::uuid, $2, $3::date, 60, true)`,
			postID, fmt.Sprintf("seed-%s-%d", randHex(t, 4), i), day); err != nil {
			t.Fatal(err)
		}
	}
}

func walletOf(t *testing.T, pool *pgxpool.Pool, userID string) (balance, pending, earned int64) {
	t.Helper()
	err := pool.QueryRow(context.Background(), `
		select balance_vabna, pending_vabna, lifetime_earned_vabna
		from wallets where user_id = $1::uuid`, userID).Scan(&balance, &pending, &earned)
	if err != nil {
		t.Fatal(err)
	}
	return balance, pending, earned
}

func TestIntegrationEarningJobRemainderHoldReversal(t *testing.T) {
	pool, app, svc := setup(t)
	ctx := context.Background()
	_, authorID := signupVerified(t, pool, app, "wjob")
	setTrainer(t, pool, authorID)
	postID, _ := makePost(t, pool, authorID, "published")
	hiddenID, _ := makePost(t, pool, authorID, "published")

	today := dhakaDay(time.Now())
	dayA := today.AddDate(0, 0, -40) // 19 views -> 0 Vabna, remainder 950
	dayB := today.AddDate(0, 0, -39) // 1 view  -> 1 Vabna, remainder 0
	insertValidViews(t, pool, postID, dayA, 19)
	insertValidViews(t, pool, postID, dayB, 1)
	insertValidViews(t, pool, hiddenID, dayA, 1000) // 50 Vabna, then hidden
	if _, err := pool.Exec(ctx,
		`update posts set status = 'hidden' where id = $1::uuid`, hiddenID); err != nil {
		t.Fatal(err)
	}

	// Concurrent direct credits of the same day: exactly one row/credit.
	cand := earningCandidate{PostID: postID, AuthorID: authorID, Day: dayA, ValidViews: 19}
	var wg sync.WaitGroup
	for i := 0; i < 4; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_ = svc.creditEarningDay(ctx, cand, defaultSettings())
		}()
	}
	wg.Wait()

	// Concurrent full job runs (advisory lock + idempotency).
	for i := 0; i < 4; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if err := svc.ProcessOnce(ctx); err != nil {
				t.Errorf("ProcessOnce: %v", err)
			}
		}()
	}
	wg.Wait()
	// And once more: a rerun must change nothing.
	if err := svc.ProcessOnce(ctx); err != nil {
		t.Fatal(err)
	}

	type row struct {
		amount, remIn, remOut int64
		status                string
	}
	rows := map[string]row{}
	dbRows, err := pool.Query(ctx, `
		select post_id::text, day, amount_vabna, remainder_in, remainder_out, status
		from earning_daily where author_id = $1::uuid order by day`, authorID)
	if err != nil {
		t.Fatal(err)
	}
	for dbRows.Next() {
		var post string
		var day time.Time
		var r row
		if err := dbRows.Scan(&post, &day, &r.amount, &r.remIn, &r.remOut, &r.status); err != nil {
			t.Fatal(err)
		}
		rows[post+"/"+day.Format("2006-01-02")] = r
	}
	dbRows.Close()
	if len(rows) != 3 {
		t.Fatalf("earning rows=%v want 3", rows)
	}
	a := rows[postID+"/"+dayA.Format("2006-01-02")]
	if a.amount != 0 || a.remIn != 0 || a.remOut != 950 || a.status != "approved" {
		t.Errorf("dayA row=%+v want 0/0/950 approved", a)
	}
	b := rows[postID+"/"+dayB.Format("2006-01-02")]
	if b.amount != 1 || b.remIn != 950 || b.remOut != 0 || b.status != "approved" {
		t.Errorf("dayB row=%+v want 1/950/0 approved", b)
	}
	h := rows[hiddenID+"/"+dayA.Format("2006-01-02")]
	if h.amount != 50 || h.status != "reversed" {
		t.Errorf("hidden row=%+v want 50 reversed", h)
	}

	// Wallet: 1 Vabna released to balance; 50 reversed out of pending.
	balance, pending, earned := walletOf(t, pool, authorID)
	if balance != 1 || pending != 0 || earned != 1 {
		t.Fatalf("wallet balance=%d pending=%d earned=%d want 1/0/1",
			balance, pending, earned)
	}

	// Ledger reconciliation: bucket sums equal wallet buckets, and the
	// entry set is exactly earning+1, earning+50, reversal-50,
	// hold pending-1, hold balance+1.
	var pendingSum, balanceSum, entryCount int64
	err = pool.QueryRow(ctx, `
		select coalesce(sum(amount_vabna) filter (where bucket='pending'),0),
		       coalesce(sum(amount_vabna) filter (where bucket='balance'),0),
		       count(*)
		from wallet_ledger where wallet_user_id = $1::uuid`, authorID).
		Scan(&pendingSum, &balanceSum, &entryCount)
	if err != nil {
		t.Fatal(err)
	}
	if pendingSum != pending || balanceSum != balance || entryCount != 5 {
		t.Fatalf("ledger pendingSum=%d balanceSum=%d count=%d want 0/1/5",
			pendingSum, balanceSum, entryCount)
	}
	var reversalsWithSource int64
	err = pool.QueryRow(ctx, `
		select count(*) from wallet_ledger
		where wallet_user_id = $1::uuid and entry_type = 'earning_reversal'
		  and reverses_entry_id is not null and earning_daily_id is not null`,
		authorID).Scan(&reversalsWithSource)
	if err != nil {
		t.Fatal(err)
	}
	if reversalsWithSource != 1 {
		t.Fatalf("reversal rows with source=%d want 1", reversalsWithSource)
	}
}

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
	status, body := c.do("POST", "/api/v1/auth/totp/setup", "")
	if status != 200 {
		t.Fatalf("totp setup: %d %v", status, body)
	}
	secret, _ := body["secret"].(string)
	if secret == "" {
		t.Fatalf("totp setup returned no secret: %v", body)
	}
	status, body = c.do("POST", "/api/v1/auth/totp/confirm",
		fmt.Sprintf(`{"code":%q}`, totpCodeAt(t, secret, time.Now())))
	if status != 200 {
		t.Fatalf("totp confirm: %d %v", status, body)
	}
}

func TestIntegrationWalletReadsAndAdminRate(t *testing.T) {
	pool, app, _ := setup(t)
	ctx := context.Background()
	authorC, authorID := signupVerified(t, pool, app, "wwal")
	setTrainer(t, pool, authorID)
	postID, _ := makePost(t, pool, authorID, "published")

	// Seed a wallet + matching ledger + one earning row directly.
	if _, err := pool.Exec(ctx, `
		insert into wallets (user_id, balance_vabna, pending_vabna, lifetime_earned_vabna)
		values ($1::uuid, 5000, 100, 5100)`, authorID); err != nil {
		t.Fatal(err)
	}
	for i, amt := range []int64{2000, 2000, 1000} {
		if _, err := pool.Exec(ctx, `
			insert into wallet_ledger (wallet_user_id, bucket, entry_type, amount_vabna, idempotency_key, note)
			values ($1::uuid, 'balance', 'adjustment', $2, $3, 'seed')`,
			authorID, amt, fmt.Sprintf("seed-adj-%s-%d", runSuffix, i)); err != nil {
			t.Fatal(err)
		}
	}
	day := dhakaDay(time.Now()).AddDate(0, 0, -2)
	if _, err := pool.Exec(ctx, `
		insert into earning_daily (post_id, author_id, day, valid_views,
		  rate_vabna_per_1000_views, remainder_in, remainder_out, amount_vabna, status)
		values ($1::uuid, $2::uuid, $3::date, 2000, 50, 0, 0, 100, 'pending')`,
		postID, authorID, day); err != nil {
		t.Fatal(err)
	}

	// Guest cannot read a wallet.
	guest := &client{t: t, app: app}
	if status, _ := guest.do("GET", "/api/v1/me/wallet", ""); status != 401 {
		t.Fatalf("guest wallet status=%d want 401", status)
	}

	status, body := authorC.do("GET", "/api/v1/me/wallet", "")
	if status != 200 {
		t.Fatalf("me wallet: %d %v", status, body)
	}
	if body["balance_vabna"] != float64(5000) || body["pending_vabna"] != float64(100) ||
		body["is_trainer"] != true || body["min_payout_mobile_vabna"] != float64(5000) ||
		body["vabna_per_1000_views"] != float64(50) || body["hold_days"] != float64(30) {
		t.Fatalf("me wallet body: %v", body)
	}
	rate := body["rate"].(map[string]any)
	ratePoisha := int64(rate["bdt_poisha_per_100_vabna"].(float64))
	if body["approx_balance_poisha"] != float64(5000*ratePoisha/100) {
		t.Fatalf("approx poisha mismatch: %v rate %d", body["approx_balance_poisha"], ratePoisha)
	}

	// Ledger pagination: 3 entries, page of 2 + cursor.
	status, body = authorC.do("GET", "/api/v1/me/wallet/ledger?limit=2", "")
	entries := body["entries"].([]any)
	if status != 200 || len(entries) != 2 || body["next_cursor"] == "" {
		t.Fatalf("ledger page1: %d %v", status, body)
	}
	_, body = authorC.do("GET", "/api/v1/me/wallet/ledger?limit=2&cursor="+body["next_cursor"].(string), "")
	if len(body["entries"].([]any)) != 1 {
		t.Fatalf("ledger page2: %v", body)
	}

	// Earning list + totals.
	status, body = authorC.do("GET", "/api/v1/me/earning", "")
	if status != 200 || len(body["earning"].([]any)) != 1 {
		t.Fatalf("me earning: %d %v", status, body)
	}
	totals := body["totals"].(map[string]any)
	if totals["valid_views"] != float64(2000) || totals["pending_vabna"] != float64(100) {
		t.Fatalf("earning totals: %v", totals)
	}

	// Admin gates: regular user 403, guest 401.
	if status, _ := authorC.do("GET", "/api/v1/admin/wallet/overview", ""); status != 403 {
		t.Fatalf("regular overview status=%d want 403", status)
	}
	if status, _ := guest.do("GET", "/api/v1/admin/wallet/overview", ""); status != 401 {
		t.Fatalf("guest overview status=%d want 401", status)
	}

	adminC, adminID := signupVerified(t, pool, app, "wadm")
	modC, modID := signupVerified(t, pool, app, "wmd2")
	if _, err := pool.Exec(ctx, `update users set role='admin' where id=$1::uuid`, adminID); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `update users set role='moderator' where id=$1::uuid`, modID); err != nil {
		t.Fatal(err)
	}
	// Staff without TOTP is gated.
	if status, body := adminC.do("GET", "/api/v1/admin/wallet/overview", ""); status != 403 ||
		errCode(body) != "totp_setup_required" {
		t.Fatalf("admin without TOTP: %d %v", status, body)
	}
	enableTOTP(t, adminC)
	enableTOTP(t, modC)

	if status, body := modC.do("GET", "/api/v1/admin/wallet/overview", ""); status != 200 ||
		body["totals"] == nil || body["top_earners"] == nil {
		t.Fatalf("mod overview: %d %v", status, body)
	}
	// Moderator cannot change the rate.
	if status, _ := modC.do("POST", "/api/v1/admin/wallet/exchange-rate",
		`{"bdt_poisha_per_100_vabna":1200,"reason":"test"}`); status != 403 {
		t.Fatalf("mod rate change status=%d want 403", status)
	}
	// Admin validation: reason required, positive rate.
	if status, body := adminC.do("POST", "/api/v1/admin/wallet/exchange-rate",
		`{"bdt_poisha_per_100_vabna":1200}`); status != 400 || errCode(body) != "reason_required" {
		t.Fatalf("rate without reason: %d %v", status, body)
	}
	if status, _ := adminC.do("POST", "/api/v1/admin/wallet/exchange-rate",
		`{"bdt_poisha_per_100_vabna":0,"reason":"x"}`); status != 400 {
		t.Fatalf("zero rate status=%d want 400", status)
	}

	newRate := ratePoisha + 200
	status, body = adminC.do("POST", "/api/v1/admin/wallet/exchange-rate",
		fmt.Sprintf(`{"bdt_poisha_per_100_vabna":%d,"reason":"integration test rate"}`, newRate))
	if status != 201 {
		t.Fatalf("admin rate change: %d %v", status, body)
	}
	// Restore the previous rate for other runs (append-only history).
	defer func() {
		_, _ = adminC.do("POST", "/api/v1/admin/wallet/exchange-rate",
			fmt.Sprintf(`{"bdt_poisha_per_100_vabna":%d,"reason":"integration test restore"}`, ratePoisha))
	}()

	// History: newest first, old rows untouched (forward-only).
	status, body = modC.do("GET", "/api/v1/admin/wallet/exchange-rates", "")
	history := body["exchange_rates"].([]any)
	if status != 200 || len(history) < 2 {
		t.Fatalf("rate history: %d %v", status, body)
	}
	if history[0].(map[string]any)["bdt_poisha_per_100_vabna"] != float64(newRate) {
		t.Fatalf("history head: %v", history[0])
	}
	// Wallet approx now uses the new rate; past earning amount unchanged.
	_, body = authorC.do("GET", "/api/v1/me/wallet", "")
	if body["approx_balance_poisha"] != float64(5000*newRate/100) {
		t.Fatalf("approx after rate change: %v", body["approx_balance_poisha"])
	}
	var amount int64
	if err := pool.QueryRow(ctx,
		`select amount_vabna from earning_daily where author_id=$1::uuid`, authorID).
		Scan(&amount); err != nil {
		t.Fatal(err)
	}
	if amount != 100 {
		t.Fatalf("earning amount moved with rate: %d", amount)
	}
	// Audit row written.
	var audits int64
	if err := pool.QueryRow(ctx, `
		select count(*) from audit_log
		where actor_id=$1::uuid and action='wallet.exchange_rate_changed'`, adminID).
		Scan(&audits); err != nil {
		t.Fatal(err)
	}
	if audits < 1 {
		t.Fatal("no audit row for rate change")
	}
}
