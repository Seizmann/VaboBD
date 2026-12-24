package media

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"strings"
	"time"

	"github.com/gofiber/fiber/v3"
	"github.com/gofiber/fiber/v3/middleware/requestid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/Seizmann/VaboBD/apps/main-backend/internal/auth"
)

// Service is the media API. Storage may be nil (not configured -> 503).
type Service struct {
	pool    *pgxpool.Pool
	auth    *auth.Service
	storage Storage
	// urlFor builds public URLs per provider for reads (row provider may
	// differ from the currently configured upload provider).
	urlBases map[string]string
}

func NewService(pool *pgxpool.Pool, authSvc *auth.Service, storage Storage, urlBases map[string]string) *Service {
	return &Service{pool: pool, auth: authSvc, storage: storage, urlBases: urlBases}
}

func (s *Service) Register(app *fiber.App) {
	g := app.Group("/api/v1", s.auth.CSRFOriginCheck)
	g.Post("/media", s.auth.RequireAuth, s.Upload)
	g.Get("/media/:id", s.get)
	g.Patch("/media/:id", s.auth.RequireAuth, s.patch)
	g.Delete("/media/:id", s.auth.RequireAuth, s.remove)
	g.Post("/moderation/media/cleanup", s.auth.RequireAuth, s.cleanup)
}

type mediaRow struct {
	ID           string
	UploaderID   *string
	Provider     string
	StorageKey   string
	ThumbnailKey *string
	Width        int
	Height       int
	ByteSize     int64
	ContentHash  string
	Purpose      string
	AltText      string
	CreatedAt    time.Time
}

func (s *Service) urlFor(provider, key string) string {
	if base := s.urlBases[provider]; base != "" {
		return base + "/" + key
	}
	if s.storage != nil && s.storage.Provider() == provider {
		return s.storage.URL(key)
	}
	return ""
}

func (s *Service) present(m *mediaRow) fiber.Map {
	out := fiber.Map{
		"id": m.ID, "url": s.urlFor(m.Provider, m.StorageKey),
		"width": m.Width, "height": m.Height, "alt_text": m.AltText,
		"byte_size": m.ByteSize, "provider": m.Provider, "purpose": m.Purpose,
		"created_at": m.CreatedAt.UTC().Format(time.RFC3339),
	}
	if m.ThumbnailKey != nil {
		out["thumbnail_url"] = s.urlFor(m.Provider, *m.ThumbnailKey)
	}
	return out
}

func writeErr(c fiber.Ctx, status int, code, message string) error {
	return c.Status(status).JSON(fiber.Map{"error": fiber.Map{
		"code": code, "message": message, "request_id": requestid.FromContext(c),
	}})
}

func internalErr(c fiber.Ctx) error {
	return writeErr(c, fiber.StatusInternalServerError, "internal_error", "Internal server error")
}

const mediaSelect = `select id::text, uploader_id::text, provider, storage_key, thumbnail_key,
	width, height, byte_size, content_hash, purpose, alt_text, created_at from media `

func scanMedia(row pgx.Row) (*mediaRow, error) {
	var m mediaRow
	err := row.Scan(&m.ID, &m.UploaderID, &m.Provider, &m.StorageKey, &m.ThumbnailKey,
		&m.Width, &m.Height, &m.ByteSize, &m.ContentHash, &m.Purpose, &m.AltText, &m.CreatedAt)
	if err != nil {
		return nil, err
	}
	return &m, nil
}

func (s *Service) dailyLimit(ctx context.Context) int {
	var v int
	err := s.pool.QueryRow(ctx,
		`select (value)::int from settings where key = 'media_daily_upload_limit'`).Scan(&v)
	if err != nil || v <= 0 {
		return defaultDailyMax
	}
	return v
}

func randomKey(now time.Time) (string, string, error) {
	raw := make([]byte, 16)
	if _, err := rand.Read(raw); err != nil {
		return "", "", err
	}
	name := hex.EncodeToString(raw)
	base := fmt.Sprintf("media/%04d/%02d/%s", now.Year(), int(now.Month()), name)
	return base + ".webp", base + "-thumb.webp", nil
}

// Upload handles POST /media; also used by the internal MCP API with an
// official-account principal set by the internal auth middleware.
func (s *Service) Upload(c fiber.Ctx) error {
	p := auth.PrincipalFrom(c)
	if p == nil {
		return writeErr(c, fiber.StatusUnauthorized, "unauthorized", "Login required")
	}
	if !p.EmailVerified {
		return writeErr(c, fiber.StatusForbidden, "email_not_verified", "Verify your email before uploading")
	}
	if s.storage == nil {
		return writeErr(c, fiber.StatusServiceUnavailable, "media_not_configured", "Media storage is not configured")
	}
	purpose := c.FormValue("purpose", "inline")
	if purpose != "inline" && purpose != "featured" && purpose != "avatar" {
		return writeErr(c, fiber.StatusBadRequest, "invalid_purpose", "purpose must be inline, featured or avatar")
	}
	altText := strings.TrimSpace(c.FormValue("alt_text"))
	if len(altText) > 500 {
		return writeErr(c, fiber.StatusBadRequest, "invalid_alt_text", "alt_text is too long")
	}
	file, err := c.FormFile("file")
	if err != nil {
		return writeErr(c, fiber.StatusBadRequest, "file_required", "Multipart field 'file' is required")
	}
	if file.Size > maxUploadBytes {
		return writeErr(c, fiber.StatusRequestEntityTooLarge, "file_too_large", "Image must be at most 10 MB")
	}
	f, err := file.Open()
	if err != nil {
		return internalErr(c)
	}
	defer func() { _ = f.Close() }()
	data, err := io.ReadAll(io.LimitReader(f, maxUploadBytes+1))
	if err != nil {
		return internalErr(c)
	}
	if len(data) > maxUploadBytes {
		return writeErr(c, fiber.StatusRequestEntityTooLarge, "file_too_large", "Image must be at most 10 MB")
	}

	proc, err := processImage(data, purpose)
	switch {
	case errors.Is(err, errTooLarge):
		return writeErr(c, fiber.StatusRequestEntityTooLarge, "file_too_large", "Image must be at most 10 MB")
	case errors.Is(err, errUnsupported):
		return writeErr(c, fiber.StatusBadRequest, "unsupported_format", "Only JPEG, PNG, WebP and GIF images are allowed")
	case errors.Is(err, errTooBigImage):
		return writeErr(c, fiber.StatusBadRequest, "image_too_large", "Image dimensions are too large")
	case err != nil:
		return writeErr(c, fiber.StatusBadRequest, "invalid_image", "Could not decode image")
	}

	ctx := c.Context()
	sum := sha256.Sum256(proc.Main)
	hash := hex.EncodeToString(sum[:])

	// Duplicate detection: same uploader + same processed bytes + same
	// purpose (an inline upload must not satisfy an avatar upload, whose
	// processed bytes are a 512x512 crop and whose purpose is checked when
	// the picture is attached to a profile).
	existing, err := scanMedia(s.pool.QueryRow(ctx,
		mediaSelect+`where uploader_id = $1::uuid and content_hash = $2 and purpose = $3 order by created_at limit 1`, p.ID, hash, purpose))
	if err == nil {
		return c.Status(fiber.StatusOK).JSON(fiber.Map{"media": s.present(existing), "duplicate": true})
	} else if !errors.Is(err, pgx.ErrNoRows) {
		return internalErr(c)
	}

	// Daily quota (UTC day): count + processed bytes.
	var count int
	var bytesToday int64
	err = s.pool.QueryRow(ctx, `select count(*), coalesce(sum(byte_size),0) from media
		where uploader_id = $1::uuid and created_at >= date_trunc('day', now() at time zone 'utc')`, p.ID).
		Scan(&count, &bytesToday)
	if err != nil {
		return internalErr(c)
	}
	if count >= s.dailyLimit(ctx) || bytesToday+int64(len(proc.Main)) > dailyByteLimit {
		return writeErr(c, fiber.StatusTooManyRequests, "quota_exceeded", "Daily upload limit reached")
	}

	now := time.Now().UTC()
	key, thumbKey, err := randomKey(now)
	if err != nil {
		return internalErr(c)
	}
	if err := s.storage.Put(ctx, key, proc.Main, "image/webp"); err != nil {
		return internalErr(c)
	}
	if err := s.storage.Put(ctx, thumbKey, proc.Thumb, "image/webp"); err != nil {
		_ = s.storage.Delete(ctx, key)
		return internalErr(c)
	}
	row, err := scanMedia(s.pool.QueryRow(ctx, `insert into media
		(uploader_id, provider, storage_key, thumbnail_key, width, height, byte_size, content_hash, purpose, alt_text)
		values ($1::uuid, $2, $3, $4, $5, $6, $7, $8, $9, $10)
		returning id::text, uploader_id::text, provider, storage_key, thumbnail_key,
			width, height, byte_size, content_hash, purpose, alt_text, created_at`,
		p.ID, s.storage.Provider(), key, thumbKey, proc.Width, proc.Height,
		int64(len(proc.Main)), hash, purpose, altText))
	if err != nil {
		_ = s.storage.Delete(ctx, key)
		_ = s.storage.Delete(ctx, thumbKey)
		return internalErr(c)
	}
	return c.Status(fiber.StatusCreated).JSON(fiber.Map{"media": s.present(row)})
}

func (s *Service) get(c fiber.Ctx) error {
	row, err := scanMedia(s.pool.QueryRow(c.Context(), mediaSelect+`where id = $1::uuid`, c.Params("id")))
	if errors.Is(err, pgx.ErrNoRows) {
		return writeErr(c, fiber.StatusNotFound, "not_found", "Media not found")
	} else if err != nil {
		return writeErr(c, fiber.StatusNotFound, "not_found", "Media not found")
	}
	return c.JSON(fiber.Map{"media": s.present(row)})
}

func (s *Service) ownOrAdmin(c fiber.Ctx, row *mediaRow) bool {
	p := auth.PrincipalFrom(c)
	if p == nil {
		return false
	}
	return p.Role == "admin" || (row.UploaderID != nil && *row.UploaderID == p.ID)
}

func (s *Service) patch(c fiber.Ctx) error {
	var body struct {
		AltText *string `json:"alt_text"`
	}
	if err := c.Bind().JSON(&body); err != nil || body.AltText == nil {
		return writeErr(c, fiber.StatusBadRequest, "invalid_body", "alt_text is required")
	}
	if len(*body.AltText) > 500 {
		return writeErr(c, fiber.StatusBadRequest, "invalid_alt_text", "alt_text is too long")
	}
	row, err := scanMedia(s.pool.QueryRow(c.Context(), mediaSelect+`where id = $1::uuid`, c.Params("id")))
	if err != nil {
		return writeErr(c, fiber.StatusNotFound, "not_found", "Media not found")
	}
	if !s.ownOrAdmin(c, row) {
		return writeErr(c, fiber.StatusNotFound, "not_found", "Media not found")
	}
	updated, err := scanMedia(s.pool.QueryRow(c.Context(),
		`update media set alt_text = $2 where id = $1::uuid
		 returning id::text, uploader_id::text, provider, storage_key, thumbnail_key,
			width, height, byte_size, content_hash, purpose, alt_text, created_at`,
		row.ID, strings.TrimSpace(*body.AltText)))
	if err != nil {
		return internalErr(c)
	}
	return c.JSON(fiber.Map{"media": s.present(updated)})
}

// referenced reports whether any post/profile/media.post_id uses the media.
func (s *Service) referenced(ctx context.Context, id string) (bool, error) {
	var used bool
	err := s.pool.QueryRow(ctx, `select
		exists(select 1 from posts where featured_media_id = $1::uuid) or
		exists(select 1 from profiles where avatar_media_id = $1::uuid) or
		exists(select 1 from media where id = $1::uuid and post_id is not null)`, id).Scan(&used)
	return used, err
}

func (s *Service) deleteRowAndObjects(ctx context.Context, row *mediaRow) error {
	if _, err := s.pool.Exec(ctx, `delete from media where id = $1::uuid`, row.ID); err != nil {
		return err
	}
	if s.storage != nil && s.storage.Provider() == row.Provider {
		_ = s.storage.Delete(ctx, row.StorageKey)
		if row.ThumbnailKey != nil {
			_ = s.storage.Delete(ctx, *row.ThumbnailKey)
		}
	}
	return nil
}

func (s *Service) remove(c fiber.Ctx) error {
	row, err := scanMedia(s.pool.QueryRow(c.Context(), mediaSelect+`where id = $1::uuid`, c.Params("id")))
	if err != nil {
		return writeErr(c, fiber.StatusNotFound, "not_found", "Media not found")
	}
	if !s.ownOrAdmin(c, row) {
		return writeErr(c, fiber.StatusNotFound, "not_found", "Media not found")
	}
	used, err := s.referenced(c.Context(), row.ID)
	if err != nil {
		return internalErr(c)
	}
	if used {
		return writeErr(c, fiber.StatusConflict, "in_use", "Media is used by a post or profile")
	}
	if err := s.deleteRowAndObjects(c.Context(), row); err != nil {
		return internalErr(c)
	}
	return c.JSON(fiber.Map{"deleted": true})
}

// CleanupOrphans deletes unreferenced media older than 7 days. Exposed for a
// future scheduler; the admin endpoint calls it now.
func (s *Service) CleanupOrphans(ctx context.Context) (int, error) {
	rows, err := s.pool.Query(ctx, mediaSelect+`where post_id is null
		and created_at < now() - interval '7 days'
		and not exists (select 1 from posts where featured_media_id = media.id)
		and not exists (select 1 from profiles where avatar_media_id = media.id)
		limit 500`)
	if err != nil {
		return 0, err
	}
	var orphans []*mediaRow
	for rows.Next() {
		row, err := scanMedia(rows)
		if err != nil {
			rows.Close()
			return 0, err
		}
		orphans = append(orphans, row)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return 0, err
	}
	deleted := 0
	for _, row := range orphans {
		if err := s.deleteRowAndObjects(ctx, row); err == nil {
			deleted++
		}
	}
	return deleted, nil
}

func (s *Service) cleanup(c fiber.Ctx) error {
	p := auth.PrincipalFrom(c)
	if p == nil || p.Role != "admin" {
		return writeErr(c, fiber.StatusForbidden, "forbidden", "Admin only")
	}
	n, err := s.CleanupOrphans(c.Context())
	if err != nil {
		return internalErr(c)
	}
	return c.JSON(fiber.Map{"deleted": n})
}
