//go:build integration

package media

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"io"
	"mime/multipart"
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

// Parallel-safe: unique identities, no truncate, queries scoped to own rows.

var suffix = fmt.Sprintf("%d", time.Now().UnixNano()%100000000)

type client struct {
	t      *testing.T
	app    *fiber.App
	cookie string
}

func (c *client) do(method, path, body string) (int, map[string]any) {
	c.t.Helper()
	var r io.Reader
	if body != "" {
		r = strings.NewReader(body)
	}
	req := httptest.NewRequest(method, path, r)
	if body != "" {
		req.Header.Set("Content-Type", "application/json")
	}
	if c.cookie != "" {
		req.Header.Set("Cookie", c.cookie)
	}
	resp, err := c.app.Test(req, fiber.TestConfig{Timeout: 30 * time.Second, FailOnTimeout: true})
	if err != nil {
		c.t.Fatal(err)
	}
	defer func() { _ = resp.Body.Close() }()
	for _, ck := range resp.Cookies() {
		if ck.Name == "vabobd_session" && ck.Value != "" {
			c.cookie = ck.Name + "=" + ck.Value
		}
	}
	raw, _ := io.ReadAll(resp.Body)
	out := map[string]any{}
	_ = json.Unmarshal(raw, &out)
	return resp.StatusCode, out
}

func (c *client) upload(data []byte, filename, purpose string) (int, map[string]any) {
	c.t.Helper()
	var buf bytes.Buffer
	w := multipart.NewWriter(&buf)
	fw, _ := w.CreateFormFile("file", filename)
	_, _ = fw.Write(data)
	_ = w.WriteField("purpose", purpose)
	_ = w.WriteField("alt_text", "test image")
	_ = w.Close()
	req := httptest.NewRequest("POST", "/api/v1/media", &buf)
	req.Header.Set("Content-Type", w.FormDataContentType())
	if c.cookie != "" {
		req.Header.Set("Cookie", c.cookie)
	}
	resp, err := c.app.Test(req, fiber.TestConfig{Timeout: 60 * time.Second, FailOnTimeout: true})
	if err != nil {
		c.t.Fatal(err)
	}
	defer func() { _ = resp.Body.Close() }()
	raw, _ := io.ReadAll(resp.Body)
	out := map[string]any{}
	_ = json.Unmarshal(raw, &out)
	return resp.StatusCode, out
}

func testPNG(w, h int, shade uint8) []byte {
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			img.Set(x, y, color.RGBA{shade, uint8(x % 256), uint8(y % 256), 255})
		}
	}
	var buf bytes.Buffer
	_ = png.Encode(&buf, img)
	return buf.Bytes()
}

func mediaField(body map[string]any, field string) any {
	if m, ok := body["media"].(map[string]any); ok {
		return m[field]
	}
	return nil
}

func TestIntegrationMediaFlow(t *testing.T) {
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
	cfg := config.Config{
		BaseURL: "https://api.vabobd.top", AllowedOrigins: []string{"https://vabobd.top"},
		AuthEncryptionKey: []byte(strings.Repeat("0123456789abcdef", 2)),
	}
	authSvc := auth.NewService(cfg, pool)
	fake := NewFakeStorage()
	svc := NewService(pool, authSvc, fake, map[string]string{"r2": "https://media.example.test"})
	app := fiber.New(fiber.Config{BodyLimit: 11 << 20})
	authSvc.Register(app)
	svc.Register(app)

	signup := func(name string, verified bool) (*client, string) {
		c := &client{t: t, app: app}
		username := name + suffix
		email := username + "@example.com"
		status, body := c.do("POST", "/api/v1/auth/signup",
			fmt.Sprintf(`{"email":%q,"username":%q,"password":"password123"}`, email, username))
		if status != 201 {
			t.Fatalf("signup %s: %d %v", name, status, body)
		}
		var id string
		if verified {
			err = pool.QueryRow(ctx, `update users set email_verified_at=now() where email=$1 returning id::text`, email).Scan(&id)
		} else {
			err = pool.QueryRow(ctx, `select id::text from users where email=$1`, email).Scan(&id)
		}
		if err != nil {
			t.Fatal(err)
		}
		return c, id
	}

	// Unverified cannot upload; svg rejected.
	unverified, _ := signup("munv", false)
	if status, _ := unverified.upload(testPNG(100, 80, 7), "a.png", "inline"); status != 403 {
		t.Fatalf("unverified upload = %d, want 403", status)
	}
	user, userID := signup("muser", true)
	if status, body := user.upload([]byte("<svg></svg>"), "a.svg", "inline"); status != 400 {
		t.Fatalf("svg = %d %v, want 400", status, body)
	}
	if status, _ := user.upload(make([]byte, maxUploadBytes+1), "big.png", "inline"); status != 413 {
		t.Fatalf("oversize = %d, want 413", status)
	}

	// Upload -> 201, objects stored, metadata public.
	img := testPNG(2000, 1000, 9)
	status, body := user.upload(img, "photo.png", "inline")
	if status != 201 {
		t.Fatalf("upload = %d %v", status, body)
	}
	mediaID, _ := mediaField(body, "id").(string)
	if mediaField(body, "width") != float64(1600) {
		t.Fatalf("width = %v", mediaField(body, "width"))
	}
	var key, thumbKey string
	if err := pool.QueryRow(ctx, `select storage_key, thumbnail_key from media where id=$1::uuid`, mediaID).
		Scan(&key, &thumbKey); err != nil {
		t.Fatal(err)
	}
	if !fake.Has(key) || !fake.Has(thumbKey) {
		t.Fatal("objects missing in storage")
	}
	guest := &client{t: t, app: app}
	if status, body := guest.do("GET", "/api/v1/media/"+mediaID, ""); status != 200 ||
		mediaField(body, "alt_text") != "test image" {
		t.Fatalf("get meta = %d %v", status, body)
	}

	// Duplicate returns same id with 200.
	status, body = user.upload(img, "photo.png", "inline")
	if status != 200 || mediaField(body, "id") != mediaID || body["duplicate"] != true {
		t.Fatalf("duplicate = %d %v", status, body)
	}

	// Patch alt; other user cannot.
	other, _ := signup("mother", true)
	if status, _ := other.do("PATCH", "/api/v1/media/"+mediaID, `{"alt_text":"hacked"}`); status != 404 {
		t.Fatalf("other patch = %d, want 404", status)
	}
	if status, body := user.do("PATCH", "/api/v1/media/"+mediaID, `{"alt_text":"new alt"}`); status != 200 ||
		mediaField(body, "alt_text") != "new alt" {
		t.Fatalf("patch = %d %v", status, body)
	}

	// Referenced as featured -> delete 409; unreference -> delete ok.
	var catID string
	if err := pool.QueryRow(ctx, `select id::text from categories order by display_order limit 1`).Scan(&catID); err != nil {
		t.Fatal(err)
	}
	var postID string
	if err := pool.QueryRow(ctx, `insert into posts (author_id, category_id, title, slug, featured_media_id)
		values ($1::uuid,$2::uuid,'t',$3,$4::uuid) returning id::text`,
		userID, catID, "media-test-"+suffix, mediaID).Scan(&postID); err != nil {
		t.Fatal(err)
	}
	if status, _ := user.do("DELETE", "/api/v1/media/"+mediaID, ""); status != 409 {
		t.Fatalf("referenced delete = %d, want 409", status)
	}
	if _, err := pool.Exec(ctx, `update posts set featured_media_id=null where id=$1::uuid`, postID); err != nil {
		t.Fatal(err)
	}
	if status, _ := user.do("DELETE", "/api/v1/media/"+mediaID, ""); status != 200 {
		t.Fatalf("delete = %d", status)
	}
	if fake.Has(key) {
		t.Fatal("object not deleted")
	}

	// Orphan cleanup: old unreferenced deleted, old referenced kept.
	admin, adminID := signup("madmin", true)
	if _, err := pool.Exec(ctx, `update users set role='admin' where id=$1::uuid`, adminID); err != nil {
		t.Fatal(err)
	}
	_, body = user.upload(testPNG(120, 90, 21), "orphan.png", "inline")
	orphanID, _ := mediaField(body, "id").(string)
	_, body = user.upload(testPNG(120, 90, 22), "kept.png", "featured")
	keptID, _ := mediaField(body, "id").(string)
	if mediaField(body, "width") != float64(1200) || mediaField(body, "height") != float64(630) {
		t.Fatalf("featured dims = %v x %v", mediaField(body, "width"), mediaField(body, "height"))
	}
	if _, err := pool.Exec(ctx, `update media set created_at = now() - interval '8 days' where id in ($1::uuid,$2::uuid)`,
		orphanID, keptID); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `update posts set featured_media_id=$1::uuid where id=$2::uuid`, keptID, postID); err != nil {
		t.Fatal(err)
	}
	if status, _ := user.do("POST", "/api/v1/moderation/media/cleanup", ""); status != 403 {
		t.Fatalf("non-admin cleanup = %d, want 403", status)
	}
	if status, body := admin.do("POST", "/api/v1/moderation/media/cleanup", ""); status != 200 {
		t.Fatalf("cleanup = %d %v", status, body)
	}
	var n int
	_ = pool.QueryRow(ctx, `select count(*) from media where id=$1::uuid`, orphanID).Scan(&n)
	if n != 0 {
		t.Fatal("orphan not cleaned")
	}
	_ = pool.QueryRow(ctx, `select count(*) from media where id=$1::uuid`, keptID).Scan(&n)
	if n != 1 {
		t.Fatal("referenced media cleaned")
	}

	// Quota: fill today's rows to the limit, next upload 429.
	limit := svc.dailyLimit(ctx)
	for i := 0; i < limit; i++ {
		if _, err := pool.Exec(ctx, `insert into media (uploader_id, provider, storage_key, width, height, byte_size, content_hash)
			values ($1::uuid,'r2',$2,10,10,100,$3)`,
			userID, fmt.Sprintf("media/quota/%s-%d.webp", suffix, i), fmt.Sprintf("hash-%s-%d", suffix, i)); err != nil {
			t.Fatal(err)
		}
	}
	if status, body := user.upload(testPNG(60, 60, 33), "over.png", "inline"); status != 429 {
		t.Fatalf("quota = %d %v, want 429", status, body)
	}
}
