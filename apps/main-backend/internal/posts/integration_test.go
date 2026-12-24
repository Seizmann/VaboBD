//go:build integration

package posts

import (
	"context"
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
// (CI integration workflow). DATABASE_URL must point at that database.

type client struct {
	t       *testing.T
	app     *fiber.App
	cookies map[string]string
}

func (c *client) do(method, path, body string) (int, map[string]any, httpHeader) {
	c.t.Helper()
	var reader io.Reader
	if body != "" {
		reader = strings.NewReader(body)
	}
	req := httptest.NewRequest(method, path, reader)
	if body != "" {
		req.Header.Set("Content-Type", "application/json")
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
	return resp.StatusCode, out, resp.Header
}

type httpHeader = interface{ Get(string) string }

func errCode(body map[string]any) string {
	if e, ok := body["error"].(map[string]any); ok {
		code, _ := e["code"].(string)
		return code
	}
	return ""
}

func postField(body map[string]any, field string) any {
	if p, ok := body["post"].(map[string]any); ok {
		return p[field]
	}
	return nil
}

var runSuffix = fmt.Sprintf("%d", time.Now().UnixNano()%100000000)

func setup(t *testing.T) (*pgxpool.Pool, *fiber.App) {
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
	// No truncate: integration packages run in parallel against one database;
	// unique runSuffix identities isolate this package's rows.
	cfg := config.Config{
		BaseURL:           "https://api.vabobd.top",
		AllowedOrigins:    []string{"https://vabobd.top"},
		AuthEncryptionKey: []byte(strings.Repeat("0123456789abcdef", 2)),
	}
	authSvc := auth.NewService(cfg, pool)
	app := fiber.New()
	authSvc.Register(app)
	NewService(pool, authSvc).Register(app)
	return pool, app
}

// signupVerified creates a user and marks the email verified directly.
func signupVerified(t *testing.T, pool *pgxpool.Pool, app *fiber.App, name string) (*client, string) {
	t.Helper()
	c := &client{t: t, app: app}
	username := name + runSuffix
	email := username + "@example.com"
	status, body, _ := c.do("POST", "/api/v1/auth/signup", fmt.Sprintf(
		`{"email":%q,"username":%q,"display_name":%q,"password":"password123"}`, email, username, name))
	if status != 201 {
		t.Fatalf("signup %s: %d %v", name, status, body)
	}
	var userID string
	err := pool.QueryRow(context.Background(),
		`update users set email_verified_at = now() where email = $1 returning id::text`, email).Scan(&userID)
	if err != nil {
		t.Fatal(err)
	}
	return c, userID
}

func createDraft(t *testing.T, c *client, title string) (string, string) {
	t.Helper()
	status, body, _ := c.do("POST", "/api/v1/posts", fmt.Sprintf(
		`{"title":%q,"category_slug":"tips-and-tricks","tags":["bkash","tips"],
		  "block_json":[{"type":"paragraph","text":"hello body"}]}`, title))
	if status != 201 {
		t.Fatalf("create draft %q: %d %v", title, status, body)
	}
	return postField(body, "id").(string), postField(body, "slug").(string)
}

func TestIntegrationPostFlow(t *testing.T) {
	pool, app := setup(t)
	ctx := context.Background()
	author, authorID := signupVerified(t, pool, app, "author")
	mod, modID := signupVerified(t, pool, app, "mod")
	if _, err := pool.Exec(ctx, `update users set role='moderator' where id=$1::uuid`, modID); err != nil {
		t.Fatal(err)
	}
	_ = authorID

	// New user: draft -> submit -> pending (not public).
	postID, slug := createDraft(t, author, "My First Post "+runSuffix)
	status, body, _ := author.do("POST", "/api/v1/posts/"+postID+"/submit", "")
	if status != 200 || postField(body, "status") != "pending" {
		t.Fatalf("submit: %d %v", status, body)
	}
	guest := &client{t: t, app: app}
	if status, _, _ := guest.do("GET", "/api/v1/posts/"+slug, ""); status != 404 {
		t.Fatalf("pending post public: %d", status)
	}
	// Duplicate title while pending.
	dupID, _ := createDraft(t, author, "My First Post "+runSuffix)
	if status, body, _ := author.do("POST", "/api/v1/posts/"+dupID+"/submit", ""); status != 409 || errCode(body) != "duplicate_title" {
		t.Fatalf("duplicate submit: %d %v", status, body)
	}
	// Non-owner cannot see the draft.
	other, _ := signupVerified(t, pool, app, "other")
	if status, _, _ := other.do("GET", "/api/v1/me/posts/"+dupID, ""); status != 404 {
		t.Fatalf("non-owner draft: %d", status)
	}

	// Moderator queue + approve -> published + public.
	if status, body, _ := mod.do("GET", "/api/v1/moderation/pending", ""); status != 200 ||
		len(body["posts"].([]any)) == 0 {
		t.Fatalf("pending queue: %d %v", status, body)
	}
	if status, _, _ := author.do("GET", "/api/v1/moderation/pending", ""); status != 403 {
		t.Fatalf("author in moderation queue: %d", status)
	}
	if status, body, _ := mod.do("POST", "/api/v1/moderation/posts/"+postID+"/approve", ""); status != 200 ||
		postField(body, "status") != "published" {
		t.Fatalf("approve: %d %v", status, body)
	}
	if status, body, _ := guest.do("GET", "/api/v1/posts/"+slug, ""); status != 200 ||
		postField(body, "title") == nil {
		t.Fatalf("public get: %d %v", status, body)
	}
	// Filters: category, tag, author.
	for _, q := range []string{"category=tips-and-tricks", "tag=bkash", "author=author" + runSuffix} {
		status, body, _ := guest.do("GET", "/api/v1/posts?"+q, "")
		if status != 200 || len(body["posts"].([]any)) == 0 {
			t.Fatalf("filter %s: %d %v", q, status, body)
		}
	}
	// Categories + tags endpoints.
	if status, body, _ := guest.do("GET", "/api/v1/categories", ""); status != 200 ||
		len(body["categories"].([]any)) != 12 {
		t.Fatalf("categories: %d %v", status, body)
	}
	if status, body, _ := guest.do("GET", "/api/v1/tags", ""); status != 200 ||
		len(body["tags"].([]any)) == 0 {
		t.Fatalf("tags: %d %v", status, body)
	}

	// Slug rename on published post -> redirect + revision written.
	newSlug := "renamed-post-" + runSuffix
	status, body, _ = author.do("PATCH", "/api/v1/posts/"+postID, fmt.Sprintf(`{"slug":%q}`, newSlug))
	if status != 200 || postField(body, "slug") != newSlug {
		t.Fatalf("rename slug: %d %v", status, body)
	}
	status, _, header := guest.do("GET", "/api/v1/posts/"+slug, "")
	if status != 301 || !strings.Contains(header.Get("Location"), newSlug) {
		t.Fatalf("old slug redirect: %d loc=%q", status, header.Get("Location"))
	}
	var revisions int
	if err := pool.QueryRow(ctx, `select count(*) from post_revisions where post_id=$1::uuid`, postID).Scan(&revisions); err != nil || revisions == 0 {
		t.Fatalf("revisions = %d err=%v", revisions, err)
	}
	// Major edit by non-trusted author -> back to pending.
	status, body, _ = author.do("PATCH", "/api/v1/posts/"+postID,
		`{"block_json":[{"type":"paragraph","text":"edited body"}]}`)
	if status != 200 || postField(body, "status") != "pending" {
		t.Fatalf("major edit: %d %v", status, body)
	}
	// Reject with reason, then resubmit.
	if status, body, _ := mod.do("POST", "/api/v1/moderation/posts/"+postID+"/reject",
		`{"reason":"needs sources"}`); status != 200 || postField(body, "rejection_reason") != "needs sources" {
		t.Fatalf("reject: %d %v", status, body)
	}
	if status, body, _ := author.do("POST", "/api/v1/posts/"+postID+"/submit", ""); status != 200 ||
		postField(body, "status") != "pending" {
		t.Fatalf("resubmit: %d %v", status, body)
	}
}

func TestIntegrationTrustedLimitAndAutoTrust(t *testing.T) {
	pool, app := setup(t)
	ctx := context.Background()
	mod, modID := signupVerified(t, pool, app, "modx")
	if _, err := pool.Exec(ctx, `update users set role='admin' where id=$1::uuid`, modID); err != nil {
		t.Fatal(err)
	}

	// Trusted user publishes directly.
	trusted, trustedID := signupVerified(t, pool, app, "trusted")
	if _, err := pool.Exec(ctx, `update profiles set trust_level='trusted' where user_id=$1::uuid`, trustedID); err != nil {
		t.Fatal(err)
	}
	id, _ := createDraft(t, trusted, "Trusted Post "+runSuffix)
	if status, body, _ := trusted.do("POST", "/api/v1/posts/"+id+"/submit", ""); status != 200 ||
		postField(body, "status") != "published" {
		t.Fatalf("trusted submit: %d %v", status, body)
	}
	// Feature is moderator/admin-only; mod is admin here (moderator path
	// is covered by TestIntegrationFeaturedStaffOnly).
	if status, body, _ := mod.do("POST", "/api/v1/moderation/posts/"+id+"/feature", `{"featured":true}`); status != 200 ||
		postField(body, "is_featured") != true {
		t.Fatalf("feature: %d %v", status, body)
	}
	guest := &client{t: t, app: app}
	if status, body, _ := guest.do("GET", "/api/v1/posts?sort=featured", ""); status != 200 ||
		len(body["posts"].([]any)) == 0 {
		t.Fatalf("featured list: %d %v", status, body)
	}
	// Unpublish + delete.
	if status, body, _ := trusted.do("POST", "/api/v1/posts/"+id+"/unpublish", ""); status != 200 ||
		postField(body, "status") != "draft" {
		t.Fatalf("unpublish: %d %v", status, body)
	}
	if status, _, _ := trusted.do("DELETE", "/api/v1/posts/"+id, ""); status != 200 {
		t.Fatalf("delete: %d", status)
	}

	// Daily limit for new users (seed default 2).
	limited, _ := signupVerified(t, pool, app, "limited")
	for i := 0; i < 2; i++ {
		pid, _ := createDraft(t, limited, fmt.Sprintf("Limit Post %d %s", i, runSuffix))
		if status, body, _ := limited.do("POST", "/api/v1/posts/"+pid+"/submit", ""); status != 200 {
			t.Fatalf("limit submit %d: %d %v", i, status, body)
		}
	}
	pid, _ := createDraft(t, limited, "Limit Post Over "+runSuffix)
	if status, body, _ := limited.do("POST", "/api/v1/posts/"+pid+"/submit", ""); status != 429 ||
		errCode(body) != "daily_post_limit" {
		t.Fatalf("over limit: %d %v", status, body)
	}

	// Auto-trust: approved count at threshold-1, old account, one approval.
	almost, almostID := signupVerified(t, pool, app, "almost")
	if _, err := pool.Exec(ctx, `
		update profiles set approved_post_count = 4 where user_id=$1::uuid`, almostID); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `
		update users set created_at = now() - interval '30 days' where id=$1::uuid`, almostID); err != nil {
		t.Fatal(err)
	}
	pid, _ = createDraft(t, almost, "Almost Trusted "+runSuffix)
	if status, _, _ := almost.do("POST", "/api/v1/posts/"+pid+"/submit", ""); status != 200 {
		t.Fatalf("almost submit: %d", status)
	}
	if status, _, _ := mod.do("POST", "/api/v1/moderation/posts/"+pid+"/approve", ""); status != 200 {
		t.Fatalf("almost approve: %d", status)
	}
	var trust string
	if err := pool.QueryRow(ctx, `select trust_level from profiles where user_id=$1::uuid`, almostID).Scan(&trust); err != nil || trust != "trusted" {
		t.Fatalf("auto-trust = %q err=%v", trust, err)
	}

	// Cursor pagination over published posts.
	for i := 0; i < 3; i++ {
		pid, _ := createDraft(t, trusted, fmt.Sprintf("Page Post %d %s", i, runSuffix))
		if status, _, _ := trusted.do("POST", "/api/v1/posts/"+pid+"/submit", ""); status != 200 {
			t.Fatalf("page submit %d: %d", i, status)
		}
	}
	status, body, _ := guest.do("GET", "/api/v1/posts?limit=2", "")
	if status != 200 || len(body["posts"].([]any)) != 2 || body["next_cursor"] == "" {
		t.Fatalf("page 1: %d %v", status, body)
	}
	status, body, _ = guest.do("GET", "/api/v1/posts?limit=2&cursor="+body["next_cursor"].(string), "")
	if status != 200 || len(body["posts"].([]any)) == 0 {
		t.Fatalf("page 2: %d %v", status, body)
	}
}

func listIDs(t *testing.T, body map[string]any) []string {
	t.Helper()
	posts, ok := body["posts"].([]any)
	if !ok {
		t.Fatalf("posts missing: %v", body)
	}
	ids := make([]string, 0, len(posts))
	for _, raw := range posts {
		ids = append(ids, raw.(map[string]any)["id"].(string))
	}
	return ids
}

// Hot score = valid_views*1 + likes*5 + comments*10 over the last 7
// Dhaka calendar days (today + previous 6). Engagement outside the
// window, invalid views and hidden comments must not count; zero-score
// posts fall back to recency.
func TestIntegrationHotSortRecentValidViews(t *testing.T) {
	pool, app := setup(t)
	ctx := context.Background()
	author, authorID := signupVerified(t, pool, app, "hotowner")
	if _, err := pool.Exec(ctx, `update profiles set trust_level='trusted' where user_id=$1::uuid`, authorID); err != nil {
		t.Fatal(err)
	}
	publish := func(name string, publishedDaysAgo int) string {
		id, _ := createDraft(t, author, "Hot "+name+" "+runSuffix)
		if status, body, _ := author.do("POST", "/api/v1/posts/"+id+"/submit", ""); status != 200 ||
			postField(body, "status") != "published" {
			t.Fatalf("publish %s: %d %v", name, status, body)
		}
		if _, err := pool.Exec(ctx, `
			update posts set published_at = now() - ($2 || ' days')::interval where id=$1::uuid`,
			id, fmt.Sprint(publishedDaysAgo)); err != nil {
			t.Fatal(err)
		}
		return id
	}
	// Recency alone would order D > C > B > A.
	idA := publish("A", 4)
	idB := publish("B", 3)
	idC := publish("C", 2)
	idD := publish("D", 1)

	seedViews := func(postID, label string, n, daysAgo int, valid bool) {
		for i := 0; i < n; i++ {
			if _, err := pool.Exec(ctx, `
				insert into post_earning_views (post_id, reader_hash, view_date, active_seconds, is_valid)
				values ($1::uuid, $2, (now() at time zone 'Asia/Dhaka')::date - $3::int, 60, $4)`,
				postID, fmt.Sprintf("hot-%s-%s-%d", runSuffix, label, i), daysAgo, valid); err != nil {
				t.Fatal(err)
			}
		}
	}
	seedViews(idA, "a-recent", 4, 1, true)
	seedViews(idA, "a-boundary", 1, 6, true) // oldest day inside the window
	seedViews(idB, "b-boundary", 3, 7, true) // first day outside the window
	seedViews(idB, "b-old", 7, 10, true)
	seedViews(idC, "c-recent", 2, 0, true)
	seedViews(idC, "c-invalid", 5, 0, false)
	// D: no views at all.

	// Likes/comments in and out of the window. Scores after this:
	// A = 5 views + 1 comment = 15, C = 2 views + 2 likes = 12,
	// B = 0 (old likes/comments/views excluded), D = 0.
	// Weighting proof: A's single comment (10) beats C's two likes (10)
	// only via A's extra views; C's likes lift it above its 2 views.
	seedEngagement := func(postID string, likes, comments int, daysAgo int, commentStatus string) {
		for i := 0; i < likes; i++ {
			var likerID string
			if err := pool.QueryRow(ctx, `
				insert into users (email) values ($1) returning id::text`,
				fmt.Sprintf("hotlike-%s-%s-%d-%d@example.com", runSuffix, postID[:8], daysAgo, i)).Scan(&likerID); err != nil {
				t.Fatal(err)
			}
			if _, err := pool.Exec(ctx, `
				insert into post_likes (post_id, user_id, created_at)
				values ($1::uuid, $2::uuid, now() - ($3 || ' days')::interval)`,
				postID, likerID, fmt.Sprint(daysAgo)); err != nil {
				t.Fatal(err)
			}
		}
		for i := 0; i < comments; i++ {
			if _, err := pool.Exec(ctx, `
				insert into comments (post_id, author_id, body, status, created_at)
				values ($1::uuid, $2::uuid, 'hot seed', $3, now() - ($4 || ' days')::interval)`,
				postID, authorID, commentStatus, fmt.Sprint(daysAgo)); err != nil {
				t.Fatal(err)
			}
		}
	}
	seedEngagement(idA, 0, 1, 0, "visible")
	seedEngagement(idA, 0, 3, 0, "hidden") // hidden comments never count
	seedEngagement(idC, 2, 0, 1, "visible")
	seedEngagement(idB, 4, 2, 8, "visible") // outside the window

	guest := &client{t: t, app: app}
	base := "/api/v1/posts?sort=hot&author=hotowner" + runSuffix
	status, body, _ := guest.do("GET", base, "")
	if status != 200 {
		t.Fatalf("hot list: %d %v", status, body)
	}
	want := []string{idA, idC, idD, idB}
	if got := listIDs(t, body); fmt.Sprint(got) != fmt.Sprint(want) {
		t.Fatalf("hot order = %v, want %v (A=15, C=12, D=0 newer, B=0 recent)", got, want)
	}

	// Cursor pagination over the same ranking: no duplicates or skips.
	status, body, _ = guest.do("GET", base+"&limit=2", "")
	if status != 200 || fmt.Sprint(listIDs(t, body)) != fmt.Sprint(want[:2]) || body["next_cursor"] == "" {
		t.Fatalf("hot page 1: %d %v", status, body)
	}
	status, body, _ = guest.do("GET", base+"&limit=2&cursor="+body["next_cursor"].(string), "")
	if status != 200 || fmt.Sprint(listIDs(t, body)) != fmt.Sprint(want[2:]) || body["next_cursor"] != "" {
		t.Fatalf("hot page 2: %d %v", status, body)
	}
	// A pre-change cursor (float hot_score) is a clean 400, not a crash.
	legacy := "eyJwIjoxLCJpIjoiMDAwMDAwMDAtMDAwMC0wMDAwLTAwMDAtMDAwMDAwMDAwMDAxIiwiaCI6My41fQ"
	if status, body, _ := guest.do("GET", base+"&cursor="+legacy, ""); status != 400 ||
		errCode(body) != "invalid_cursor" {
		t.Fatalf("legacy hot cursor: %d %v", status, body)
	}
}

// Featured is moderator/admin only: authors cannot set is_featured via
// create/update payloads, and non-staff roles get 403 on the endpoint.
func TestIntegrationFeaturedStaffOnly(t *testing.T) {
	pool, app := setup(t)
	ctx := context.Background()
	author, _ := signupVerified(t, pool, app, "featauthor")
	mod, modID := signupVerified(t, pool, app, "featmod")
	if _, err := pool.Exec(ctx, `update users set role='moderator' where id=$1::uuid`, modID); err != nil {
		t.Fatal(err)
	}

	// is_featured in the create payload is ignored.
	status, body, _ := author.do("POST", "/api/v1/posts", fmt.Sprintf(
		`{"title":"Featured Gate %s","category_slug":"tips-and-tricks","is_featured":true,
		  "block_json":[{"type":"paragraph","text":"hello body"}]}`, runSuffix))
	if status != 201 || postField(body, "is_featured") != false {
		t.Fatalf("create with is_featured: %d %v", status, body)
	}
	postID := postField(body, "id").(string)
	// ...and in the update payload too.
	status, body, _ = author.do("PATCH", "/api/v1/posts/"+postID, `{"is_featured":true}`)
	if status != 200 || postField(body, "is_featured") != false {
		t.Fatalf("update with is_featured: %d %v", status, body)
	}
	if status, _, _ := author.do("POST", "/api/v1/posts/"+postID+"/submit", ""); status != 200 {
		t.Fatalf("submit: %d", status)
	}
	if status, body, _ := mod.do("POST", "/api/v1/moderation/posts/"+postID+"/approve", ""); status != 200 ||
		postField(body, "status") != "published" {
		t.Fatalf("approve: %d %v", status, body)
	}

	// Regular author, trusted author, trainer, and official author: 403.
	if status, _, _ := author.do("POST", "/api/v1/moderation/posts/"+postID+"/feature",
		`{"featured":true}`); status != 403 {
		t.Fatalf("regular author feature: %d", status)
	}
	trusted, trustedID := signupVerified(t, pool, app, "feattrusted")
	if _, err := pool.Exec(ctx, `update profiles set trust_level='trusted' where user_id=$1::uuid`, trustedID); err != nil {
		t.Fatal(err)
	}
	trainer, trainerID := signupVerified(t, pool, app, "feattrainer")
	if _, err := pool.Exec(ctx, `update profiles set trainer_status='approved' where user_id=$1::uuid`, trainerID); err != nil {
		t.Fatal(err)
	}
	official, officialID := signupVerified(t, pool, app, "featofficial")
	if _, err := pool.Exec(ctx, `update users set is_official=true where id=$1::uuid`, officialID); err != nil {
		t.Fatal(err)
	}
	for name, c := range map[string]*client{"trusted": trusted, "trainer": trainer, "official": official} {
		if status, _, _ := c.do("POST", "/api/v1/moderation/posts/"+postID+"/feature",
			`{"featured":true}`); status != 403 {
			t.Fatalf("%s feature: %d, want 403", name, status)
		}
	}

	// Moderator can feature and unfeature; sort=featured reflects both.
	guest := &client{t: t, app: app}
	featuredList := "/api/v1/posts?sort=featured&author=featauthor" + runSuffix
	if status, body, _ := mod.do("POST", "/api/v1/moderation/posts/"+postID+"/feature",
		`{"featured":true}`); status != 200 || postField(body, "is_featured") != true {
		t.Fatalf("moderator feature: %d %v", status, body)
	}
	if status, body, _ := guest.do("GET", featuredList, ""); status != 200 ||
		fmt.Sprint(listIDs(t, body)) != fmt.Sprint([]string{postID}) {
		t.Fatalf("featured list after feature: %d %v", status, body)
	}
	if status, body, _ := mod.do("POST", "/api/v1/moderation/posts/"+postID+"/feature",
		`{"featured":false}`); status != 200 || postField(body, "is_featured") != false {
		t.Fatalf("moderator unfeature: %d %v", status, body)
	}
	if status, body, _ := guest.do("GET", featuredList, ""); status != 200 || len(listIDs(t, body)) != 0 {
		t.Fatalf("featured list after unfeature: %d %v", status, body)
	}

	// Both actions left audit rows by the moderator.
	for _, action := range []string{"post.featured", "post.unfeatured"} {
		var n int
		if err := pool.QueryRow(ctx, `
			select count(*) from audit_log
			where actor_id=$1::uuid and action=$2 and entity_type='post' and entity_id=$3`,
			modID, action, postID).Scan(&n); err != nil || n != 1 {
			t.Fatalf("audit %s = %d err=%v", action, n, err)
		}
	}
}
