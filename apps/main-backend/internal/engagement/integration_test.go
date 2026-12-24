//go:build integration

package engagement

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
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/Seizmann/VaboBD/apps/main-backend/internal/auth"
	"github.com/Seizmann/VaboBD/apps/main-backend/internal/config"
	"github.com/Seizmann/VaboBD/apps/main-backend/internal/posts"
)

// Integration tests run against real PostgreSQL with all migrations applied
// (CI). Parallel-safe: unique runSuffix identities, no truncate, queries
// scoped to this package's own users/posts.

type client struct {
	t       *testing.T
	app     *fiber.App
	cookies map[string]string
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

var runSuffix = fmt.Sprintf("%d", time.Now().UnixNano()%100000000)

func setup(t *testing.T) (*pgxpool.Pool, *fiber.App) {
	t.Helper()
	databaseURL := os.Getenv("DATABASE_URL")
	if databaseURL == "" {
		t.Fatal("DATABASE_URL must be set for integration tests")
	}
	// Match production: internal/db.Open forces the simple query
	// protocol for the Supabase transaction pooler. Testing with the
	// default extended protocol hid a real bug where notification
	// payloads ([]byte) were encoded as bytea and jsonb rejected
	// every insert in production.
	cfgPool, err := pgxpool.ParseConfig(databaseURL)
	if err != nil {
		t.Fatal(err)
	}
	cfgPool.ConnConfig.DefaultQueryExecMode = pgx.QueryExecModeSimpleProtocol
	pool, err := pgxpool.NewWithConfig(context.Background(), cfgPool)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	cfg := config.Config{
		BaseURL:           "https://api.vabobd.top",
		AllowedOrigins:    []string{"https://vabobd.top"},
		AuthEncryptionKey: []byte(strings.Repeat("0123456789abcdef", 2)),
	}
	authSvc := auth.NewService(cfg, pool)
	app := fiber.New()
	authSvc.Register(app)
	posts.NewService(pool, authSvc).Register(app)
	NewService(pool, authSvc).Register(app)
	return pool, app
}

func signupVerified(t *testing.T, pool *pgxpool.Pool, app *fiber.App, name string) (*client, string, string) {
	t.Helper()
	c := &client{t: t, app: app}
	username := name + runSuffix
	email := username + "@example.com"
	status, body := c.do("POST", "/api/v1/auth/signup", fmt.Sprintf(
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
	return c, userID, username
}

// publishedPost creates a post as a trusted author so it publishes directly.
func publishedPost(t *testing.T, pool *pgxpool.Pool, author *client, authorID, title string) (string, string) {
	t.Helper()
	if _, err := pool.Exec(context.Background(),
		`update profiles set trust_level='trusted' where user_id=$1::uuid`, authorID); err != nil {
		t.Fatal(err)
	}
	status, body := author.do("POST", "/api/v1/posts", fmt.Sprintf(
		`{"title":%q,"category_slug":"tips-and-tricks","tags":["tips"],
		  "block_json":[{"type":"paragraph","text":"hello"}]}`, title))
	if status != 201 {
		t.Fatalf("create post: %d %v", status, body)
	}
	post := body["post"].(map[string]any)
	id, slug := post["id"].(string), post["slug"].(string)
	status, body = author.do("POST", "/api/v1/posts/"+id+"/submit", "")
	if status != 200 || body["post"].(map[string]any)["status"] != "published" {
		t.Fatalf("submit: %d %v", status, body)
	}
	return id, slug
}

func TestIntegrationEngagementFlow(t *testing.T) {
	pool, app := setup(t)
	ctx := context.Background()
	author, authorID, authorName := signupVerified(t, pool, app, "eauthor")
	reader, readerID, _ := signupVerified(t, pool, app, "ereader")
	mod, modID, _ := signupVerified(t, pool, app, "emod")
	if _, err := pool.Exec(ctx, `update users set role='moderator' where id=$1::uuid`, modID); err != nil {
		t.Fatal(err)
	}
	postID, slug := publishedPost(t, pool, author, authorID, "Engagement Post "+runSuffix)
	guest := &client{t: t, app: app}

	// Guest engagement flags are false, counts public.
	status, body := guest.do("GET", "/api/v1/posts/"+slug+"/engagement", "")
	if status != 200 || body["liked"] != false || body["like_count"].(float64) != 0 {
		t.Fatalf("guest engagement: %d %v", status, body)
	}
	// Guest cannot comment/like.
	if status, _ := guest.do("POST", "/api/v1/posts/"+slug+"/comments", `{"body":"hi"}`); status != 401 {
		t.Fatalf("guest comment: %d", status)
	}

	// Comment + reply thread; reply-to-reply rejected.
	status, body = reader.do("POST", "/api/v1/posts/"+slug+"/comments", `{"body":"প্রথম মন্তব্য"}`)
	if status != 201 {
		t.Fatalf("comment: %d %v", status, body)
	}
	commentID := body["comment"].(map[string]any)["id"].(string)
	status, body = author.do("POST", "/api/v1/posts/"+slug+"/comments",
		fmt.Sprintf(`{"body":"ধন্যবাদ","parent_id":%q}`, commentID))
	if status != 201 {
		t.Fatalf("reply: %d %v", status, body)
	}
	replyID := body["comment"].(map[string]any)["id"].(string)
	status, body = reader.do("POST", "/api/v1/posts/"+slug+"/comments",
		fmt.Sprintf(`{"body":"nested","parent_id":%q}`, replyID))
	if status != 400 || errCode(body) != "reply_to_reply" {
		t.Fatalf("reply-to-reply: %d %v", status, body)
	}
	// New-user link limit.
	status, body = reader.do("POST", "/api/v1/posts/"+slug+"/comments",
		`{"body":"https://a.x https://b.x https://c.x"}`)
	if status != 400 || errCode(body) != "too_many_links" {
		t.Fatalf("link limit: %d %v", status, body)
	}
	// Thread listing.
	status, body = guest.do("GET", "/api/v1/posts/"+slug+"/comments", "")
	comments := body["comments"].([]any)
	if status != 200 || len(comments) != 1 || body["comment_count"].(float64) != 2 {
		t.Fatalf("list comments: %d %v", status, body)
	}
	replies := comments[0].(map[string]any)["replies"].([]any)
	if len(replies) != 1 {
		t.Fatalf("replies = %v", replies)
	}
	// Edit own, cannot edit other's.
	status, _ = reader.do("PATCH", "/api/v1/comments/"+commentID, `{"body":"সম্পাদিত মন্তব্য"}`)
	if status != 200 {
		t.Fatalf("edit own: %d", status)
	}
	if status, _ := reader.do("PATCH", "/api/v1/comments/"+replyID, `{"body":"hijack"}`); status != 404 {
		t.Fatalf("edit other's: %d", status)
	}

	// Like idempotent + counts on post detail.
	for i := 0; i < 2; i++ {
		status, body = reader.do("POST", "/api/v1/posts/"+slug+"/like", "")
		if status != 200 || body["liked"] != true || body["like_count"].(float64) != 1 {
			t.Fatalf("like %d: %d %v", i, status, body)
		}
	}
	status, body = guest.do("GET", "/api/v1/posts/"+slug, "")
	post := body["post"].(map[string]any)
	if post["like_count"].(float64) != 1 || post["comment_count"].(float64) != 2 {
		t.Fatalf("post counts: %v", post)
	}
	status, body = reader.do("GET", "/api/v1/posts/"+slug+"/engagement", "")
	if body["liked"] != true {
		t.Fatalf("reader liked flag: %v", body)
	}
	status, body = reader.do("DELETE", "/api/v1/posts/"+slug+"/like", "")
	if body["liked"] != false || body["like_count"].(float64) != 0 {
		t.Fatalf("unlike: %v", body)
	}
	// Re-like for notification dedupe check below.
	reader.do("POST", "/api/v1/posts/"+slug+"/like", "")

	// Bookmark + list.
	if status, _ := reader.do("POST", "/api/v1/posts/"+slug+"/bookmark", ""); status != 200 {
		t.Fatalf("bookmark: %d", status)
	}
	status, body = reader.do("GET", "/api/v1/me/bookmarks", "")
	if status != 200 || len(body["posts"].([]any)) != 1 {
		t.Fatalf("bookmarks: %d %v", status, body)
	}

	// Follow + public profile counts; self-follow rejected.
	status, body = reader.do("POST", "/api/v1/users/"+authorName+"/follow", "")
	if status != 200 || body["following"] != true || body["follower_count"].(float64) != 1 {
		t.Fatalf("follow: %d %v", status, body)
	}
	if status, body := author.do("POST", "/api/v1/users/"+authorName+"/follow", ""); status != 400 {
		t.Fatalf("self follow: %d %v", status, body)
	}
	status, body = reader.do("GET", "/api/v1/users/"+authorName, "")
	prof := body["profile"].(map[string]any)
	if status != 200 || prof["post_count"].(float64) != 1 ||
		prof["follower_count"].(float64) != 1 || prof["is_following"] != true {
		t.Fatalf("profile: %d %v", status, prof)
	}

	// Notifications: author got comment + like (deduped) + follow.
	status, body = author.do("GET", "/api/v1/me/notifications/unread-count", "")
	unread := int(body["unread_count"].(float64))
	if status != 200 || unread < 3 {
		t.Fatalf("unread: %d %v", status, body)
	}
	status, body = author.do("GET", "/api/v1/me/notifications", "")
	types := map[string]int{}
	for _, n := range body["notifications"].([]any) {
		types[n.(map[string]any)["type"].(string)]++
	}
	if types["comment"] != 1 || types["like"] != 1 || types["follow"] != 1 {
		t.Fatalf("notification types: %v", types)
	}
	// Reader got a reply notification.
	_, body = reader.do("GET", "/api/v1/me/notifications", "")
	foundReply := false
	for _, n := range body["notifications"].([]any) {
		if n.(map[string]any)["type"] == "reply" {
			foundReply = true
		}
	}
	if !foundReply {
		t.Fatalf("reader notifications: %v", body)
	}
	// Mark all read.
	status, body = author.do("POST", "/api/v1/me/notifications/read", `{"all":true}`)
	if status != 200 {
		t.Fatalf("mark read: %d %v", status, body)
	}
	_, body = author.do("GET", "/api/v1/me/notifications/unread-count", "")
	if body["unread_count"].(float64) != 0 {
		t.Fatalf("unread after read: %v", body)
	}

	// Report post: create, dedupe 409, moderation list + resolve.
	status, body = reader.do("POST", "/api/v1/reports", fmt.Sprintf(
		`{"target_type":"post","target_id":%q,"reason":"spam","details":"test"}`, postID))
	if status != 201 {
		t.Fatalf("report: %d %v", status, body)
	}
	reportID := body["report"].(map[string]any)["id"].(string)
	status, body = reader.do("POST", "/api/v1/reports", fmt.Sprintf(
		`{"target_type":"post","target_id":%q,"reason":"spam"}`, postID))
	if status != 409 || errCode(body) != "duplicate_report" {
		t.Fatalf("dup report: %d %v", status, body)
	}
	if status, _ := reader.do("GET", "/api/v1/moderation/reports", ""); status != 403 {
		t.Fatalf("non-mod reports: %d", status)
	}
	status, body = mod.do("GET", "/api/v1/moderation/reports?status=open", "")
	found := false
	for _, r := range body["reports"].([]any) {
		if r.(map[string]any)["id"] == reportID {
			found = true
		}
	}
	if status != 200 || !found {
		t.Fatalf("mod reports: %d found=%v", status, found)
	}
	status, _ = mod.do("POST", "/api/v1/moderation/reports/"+reportID+"/resolve",
		`{"status":"dismissed","note":"not spam"}`)
	if status != 200 {
		t.Fatalf("resolve: %d", status)
	}
	if status, _ := mod.do("POST", "/api/v1/moderation/reports/"+reportID+"/resolve",
		`{"status":"resolved"}`); status != 409 {
		t.Fatalf("re-resolve: %d", status)
	}

	// Comment hide by moderator removes from public list; unhide restores.
	if status, _ := mod.do("POST", "/api/v1/moderation/comments/"+replyID+"/hide", ""); status != 200 {
		t.Fatalf("hide comment: %d", status)
	}
	_, body = guest.do("GET", "/api/v1/posts/"+slug+"/comments", "")
	if body["comment_count"].(float64) != 1 {
		t.Fatalf("count after hide: %v", body)
	}
	if status, _ := mod.do("POST", "/api/v1/moderation/comments/"+replyID+"/unhide", ""); status != 200 {
		t.Fatalf("unhide comment: %d", status)
	}
	// Delete own top-level: tombstone keeps reply visible.
	if status, _ := reader.do("DELETE", "/api/v1/comments/"+commentID, ""); status != 200 {
		t.Fatalf("delete comment: %d", status)
	}
	_, body = guest.do("GET", "/api/v1/posts/"+slug+"/comments", "")
	comments = body["comments"].([]any)
	if len(comments) != 1 || comments[0].(map[string]any)["body"] != "" ||
		len(comments[0].(map[string]any)["replies"].([]any)) != 1 {
		t.Fatalf("tombstone: %v", comments)
	}
	_ = readerID
}

// Profile editing (owner decision 2026-12-24): own-only PATCH, avatar
// ownership + purpose checks, verified-email gate, badge in payloads.
func TestIntegrationProfileEdit(t *testing.T) {
	pool, app := setup(t)
	ctx := context.Background()
	author, authorID, authorName := signupVerified(t, pool, app, "pauthor")
	other, otherID, _ := signupVerified(t, pool, app, "pother")
	guest := &client{t: t, app: app}

	// Unverified account: signup without the email-verified flip.
	unverified := &client{t: t, app: app}
	unName := "punver" + runSuffix
	if status, body := unverified.do("POST", "/api/v1/auth/signup", fmt.Sprintf(
		`{"email":%q,"username":%q,"display_name":"Punver","password":"password123"}`,
		unName+"@example.com", unName)); status != 201 {
		t.Fatalf("unverified signup: %d %v", status, body)
	}

	insertMedia := func(uploaderID, purpose, key string) string {
		var id string
		err := pool.QueryRow(ctx, `
			insert into media (uploader_id, provider, storage_key, width, height,
			  byte_size, content_hash, purpose)
			values ($1::uuid, 'r2', $2, 512, 512, 100, $3, $4) returning id::text`,
			uploaderID, "media/test/"+key+"-"+runSuffix+".webp",
			"hash-"+key+"-"+runSuffix, purpose).Scan(&id)
		if err != nil {
			t.Fatal(err)
		}
		return id
	}
	ownAvatar := insertMedia(authorID, "avatar", "own-avatar")
	ownInline := insertMedia(authorID, "inline", "own-inline")
	otherAvatar := insertMedia(otherID, "avatar", "other-avatar")

	if status, _ := guest.do("PATCH", "/api/v1/me/profile", `{"bio":"x"}`); status != 401 {
		t.Errorf("guest patch profile = %d, want 401", status)
	}
	if status, body := unverified.do("PATCH", "/api/v1/me/profile", `{"bio":"x"}`); status != 403 ||
		errCode(body) != "email_not_verified" {
		t.Errorf("unverified patch profile = %d %v, want 403 email_not_verified", status, body)
	}

	// Happy path: display name + bio + own avatar picture.
	status, body := author.do("PATCH", "/api/v1/me/profile", fmt.Sprintf(
		`{"display_name":"  নতুন নাম ","bio":"আমার bio","avatar_media_id":%q}`, ownAvatar))
	prof, _ := body["profile"].(map[string]any)
	if status != 200 || prof["display_name"] != "নতুন নাম" || prof["bio"] != "আমার bio" ||
		prof["avatar_media_id"] != ownAvatar || prof["is_self"] != true ||
		prof["is_verified"] != false {
		t.Fatalf("patch profile = %d %v", status, body)
	}

	// Avatar must be own media uploaded as an avatar.
	for name, mediaID := range map[string]string{
		"other user's avatar": otherAvatar,
		"own inline image":    ownInline,
		"missing media":       "11111111-1111-1111-1111-111111111111",
	} {
		status, body := author.do("PATCH", "/api/v1/me/profile",
			fmt.Sprintf(`{"avatar_media_id":%q}`, mediaID))
		if status != 400 || errCode(body) != "invalid_avatar" {
			t.Errorf("%s = %d %v, want 400 invalid_avatar", name, status, body)
		}
	}
	// Validation errors carry stable codes.
	if status, body := author.do("PATCH", "/api/v1/me/profile", `{"display_name":""}`); status != 400 ||
		errCode(body) != "invalid_display_name" {
		t.Errorf("empty display name = %d %v", status, body)
	}
	if status, body := author.do("PATCH", "/api/v1/me/profile",
		`{"bio":"`+strings.Repeat("অ", 281)+`"}`); status != 400 || errCode(body) != "invalid_bio" {
		t.Errorf("long bio = %d %v", status, body)
	}
	if status, body := author.do("PATCH", "/api/v1/me/profile", `{}`); status != 400 ||
		errCode(body) != "invalid_input" {
		t.Errorf("empty patch = %d %v", status, body)
	}

	// Own-only by construction: the other user editing their profile does
	// not touch the author's.
	if status, _ := other.do("PATCH", "/api/v1/me/profile", `{"bio":"অন্যের bio"}`); status != 200 {
		t.Fatalf("other patch = %d", status)
	}
	status, body = guest.do("GET", "/api/v1/users/"+authorName, "")
	prof, _ = body["profile"].(map[string]any)
	if status != 200 || prof["bio"] != "আমার bio" || prof["avatar_media_id"] != ownAvatar {
		t.Fatalf("public profile after edits = %d %v", status, body)
	}

	// Verified badge flows into profile + comment author payloads.
	if _, err := pool.Exec(ctx,
		`update profiles set is_verified = true, verified_at = now() where user_id = $1::uuid`,
		authorID); err != nil {
		t.Fatal(err)
	}
	_, slug := publishedPost(t, pool, author, authorID, "Profile Edit Post "+runSuffix)
	if status, body := author.do("POST", "/api/v1/posts/"+slug+"/comments",
		`{"body":"নিজের মন্তব্য"}`); status != 201 {
		t.Fatalf("comment: %d %v", status, body)
	}
	status, body = guest.do("GET", "/api/v1/posts/"+slug+"/comments", "")
	comments, _ := body["comments"].([]any)
	if status != 200 || len(comments) != 1 {
		t.Fatalf("list comments = %d %v", status, body)
	}
	commentAuthor, _ := comments[0].(map[string]any)["author"].(map[string]any)
	if commentAuthor["is_verified"] != true || commentAuthor["avatar_media_id"] != ownAvatar {
		t.Errorf("comment author = %v, want verified + avatar", commentAuthor)
	}
	status, body = guest.do("GET", "/api/v1/users/"+authorName, "")
	if prof, _ = body["profile"].(map[string]any); prof["is_verified"] != true {
		t.Errorf("public profile is_verified = %v, want true", prof["is_verified"])
	}
	// Post list author carries the badge too.
	status, body = guest.do("GET", "/api/v1/posts?author="+authorName, "")
	posts, _ := body["posts"].([]any)
	if status != 200 || len(posts) == 0 ||
		posts[0].(map[string]any)["author"].(map[string]any)["is_verified"] != true {
		t.Errorf("post list author badge = %d %v", status, body)
	}

	// Removing the picture: explicit null, other fields untouched.
	status, body = author.do("PATCH", "/api/v1/me/profile", `{"avatar_media_id":null}`)
	prof, _ = body["profile"].(map[string]any)
	if status != 200 || prof["avatar_media_id"] != nil || prof["bio"] != "আমার bio" {
		t.Fatalf("remove avatar = %d %v", status, body)
	}

	// /auth/me prefills the edit form and exposes the badge.
	status, body = author.do("GET", "/api/v1/auth/me", "")
	if status != 200 || body["bio"] != "আমার bio" || body["avatar_media_id"] != nil ||
		body["is_verified"] != true || body["display_name"] != "নতুন নাম" {
		t.Errorf("auth me = %d %v", status, body)
	}
}

// Notification triggers (owner report 2026-12-24: comment/like/follow
// produced no visible notification). Every trigger must create exactly
// the right notification(s): comment -> post author; reply -> parent
// commenter AND post author (deduped); like -> post author with
// unread-dedupe but a fresh notification after read + re-like; follow
// and re-follow -> followee; self-actions never notify. Unread count,
// list, and mark-read must agree with the rows.
func TestIntegrationNotificationTriggers(t *testing.T) {
	pool, app := setup(t)
	ctx := context.Background()
	author, authorID, authorName := signupVerified(t, pool, app, "nauthor")
	reader, readerID, _ := signupVerified(t, pool, app, "nreader")
	third, thirdID, _ := signupVerified(t, pool, app, "nthird")
	_, slug := publishedPost(t, pool, author, authorID, "Notification Post "+runSuffix)

	count := func(userID, typ string) int {
		t.Helper()
		var n int
		err := pool.QueryRow(ctx,
			`select count(*) from notifications where user_id=$1::uuid and type=$2`,
			userID, typ).Scan(&n)
		if err != nil {
			t.Fatal(err)
		}
		return n
	}
	unread := func(c *client) int {
		t.Helper()
		status, body := c.do("GET", "/api/v1/me/notifications/unread-count", "")
		if status != 200 {
			t.Fatalf("unread-count: %d %v", status, body)
		}
		return int(body["unread_count"].(float64))
	}
	comment := func(c *client, body, parentID string) string {
		t.Helper()
		payload := fmt.Sprintf(`{"body":%q}`, body)
		if parentID != "" {
			payload = fmt.Sprintf(`{"body":%q,"parent_id":%q}`, body, parentID)
		}
		status, resp := c.do("POST", "/api/v1/posts/"+slug+"/comments", payload)
		if status != 201 {
			t.Fatalf("comment %q: %d %v", body, status, resp)
		}
		return resp["comment"].(map[string]any)["id"].(string)
	}

	// Top-level comment -> post author only.
	commentID := comment(reader, "প্রথম মন্তব্য", "")
	if count(authorID, "comment") != 1 || count(readerID, "comment") != 0 {
		t.Fatalf("comment notify: author=%d reader=%d",
			count(authorID, "comment"), count(readerID, "comment"))
	}
	// Reply by a third user -> parent commenter AND post author.
	comment(third, "reply from third", commentID)
	if count(readerID, "reply") != 1 || count(authorID, "comment") != 2 {
		t.Fatalf("reply notify: reader reply=%d author comment=%d",
			count(readerID, "reply"), count(authorID, "comment"))
	}
	// Author replies on own post -> parent commenter only, no self-notify.
	comment(author, "author reply", commentID)
	if count(readerID, "reply") != 2 || count(authorID, "comment") != 2 ||
		count(authorID, "reply") != 0 {
		t.Fatalf("author reply notify: reader=%d author comment=%d author reply=%d",
			count(readerID, "reply"), count(authorID, "comment"), count(authorID, "reply"))
	}
	// Replying to your own comment: no self-notification, but the post
	// author still hears about the new comment.
	comment(reader, "self reply", commentID)
	if count(readerID, "reply") != 2 || count(authorID, "comment") != 3 {
		t.Fatalf("self reply notify: reader=%d author=%d",
			count(readerID, "reply"), count(authorID, "comment"))
	}
	// Author commenting on own post: nobody is notified.
	comment(author, "own post comment", "")
	if count(authorID, "comment") != 3 {
		t.Fatalf("own comment notify: author=%d", count(authorID, "comment"))
	}
	if unread(author) != 3 || unread(reader) != 2 || unread(third) != 0 {
		t.Fatalf("unread: author=%d reader=%d third=%d",
			unread(author), unread(reader), unread(third))
	}

	// Like -> author; unlike + re-like while unread stays deduped to one.
	third.do("POST", "/api/v1/posts/"+slug+"/like", "")
	third.do("DELETE", "/api/v1/posts/"+slug+"/like", "")
	third.do("POST", "/api/v1/posts/"+slug+"/like", "")
	if count(authorID, "like") != 1 {
		t.Fatalf("like dedupe: author like=%d", count(authorID, "like"))
	}
	// Self-like never notifies.
	author.do("POST", "/api/v1/posts/"+slug+"/like", "")
	if count(authorID, "like") != 1 {
		t.Fatalf("self like notify: author like=%d", count(authorID, "like"))
	}
	// After the author reads everything, unlike + re-like notifies again.
	if status, body := author.do("POST", "/api/v1/me/notifications/read", `{"all":true}`); status != 200 {
		t.Fatalf("mark all read: %d %v", status, body)
	}
	if unread(author) != 0 {
		t.Fatalf("unread after mark-all: %d", unread(author))
	}
	third.do("DELETE", "/api/v1/posts/"+slug+"/like", "")
	third.do("POST", "/api/v1/posts/"+slug+"/like", "")
	if count(authorID, "like") != 2 || unread(author) != 1 {
		t.Fatalf("re-like after read: like=%d unread=%d",
			count(authorID, "like"), unread(author))
	}

	// Follow and re-follow both notify the followee.
	third.do("POST", "/api/v1/users/"+authorName+"/follow", "")
	third.do("DELETE", "/api/v1/users/"+authorName+"/follow", "")
	third.do("POST", "/api/v1/users/"+authorName+"/follow", "")
	if count(authorID, "follow") != 2 {
		t.Fatalf("follow notify: author follow=%d", count(authorID, "follow"))
	}
	_ = thirdID

	// List endpoint agrees: newest first, actor + post slug present,
	// mark-read by id drops the unread count.
	status, body := author.do("GET", "/api/v1/me/notifications", "")
	if status != 200 {
		t.Fatalf("list: %d %v", status, body)
	}
	items := body["notifications"].([]any)
	if len(items) != 7 { // 3 comment + 2 like + 2 follow
		t.Fatalf("list len = %d (%v)", len(items), items)
	}
	first := items[0].(map[string]any)
	if first["type"] != "follow" || first["actor"] == nil {
		t.Fatalf("newest notification: %v", first)
	}
	status, body = author.do("POST", "/api/v1/me/notifications/read",
		fmt.Sprintf(`{"ids":[%q]}`, first["id"].(string)))
	if status != 200 || unread(author) != 2 { // 1 like + 1 follow remain
		t.Fatalf("mark one read: %d %v unread=%d", status, body, unread(author))
	}
}
