// Package posts implements the Posts API (REQUIREMENT.md §4, §6, §14):
// public reading, author CRUD with the hybrid trust model, and the minimal
// moderation queue needed to make post states usable (full admin panel is
// roadmap step 10). View counting belongs to roadmap step 13 and is not
// incremented here.
package posts

import (
	"crypto/rand"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"regexp"
	"strings"
	"time"
	"unicode"
)

const maxBlockJSONBytes = 512 << 10

var slugRe = regexp.MustCompile(`^[a-z0-9]+(-[a-z0-9]+)*$`)

// allowedBlockTypes is the v1 block library (REQUIREMENT §6.2) plus
// structural blocks. Raw HTML/CSS ("html") is gated separately (§6.3).
var allowedBlockTypes = map[string]bool{
	"paragraph": true, "heading": true, "image": true, "gallery": true,
	"quote": true, "code": true, "table": true, "button": true,
	"callout": true, "warning": true, "timeline": true, "accordion": true,
	"tabs": true, "spoiler": true, "divider": true, "list": true,
	"html": true,
}

var errRawHTMLForbidden = errors.New("raw html block forbidden")

// validateBlocks checks block_json shape and returns extracted plain text.
// canRawHTML is true only for admin/official authors.
func validateBlocks(raw json.RawMessage, canRawHTML bool) (string, error) {
	if len(raw) == 0 {
		return "", errors.New("block_json is required")
	}
	if len(raw) > maxBlockJSONBytes {
		return "", errors.New("block_json too large")
	}
	var blocks []map[string]any
	if err := json.Unmarshal(raw, &blocks); err != nil {
		return "", errors.New("block_json must be an array of block objects")
	}
	var texts []string
	for _, b := range blocks {
		typ, _ := b["type"].(string)
		if typ == "" || !allowedBlockTypes[typ] {
			return "", errors.New("unknown block type: " + typ)
		}
		if typ == "html" && !canRawHTML {
			return "", errRawHTMLForbidden
		}
		collectText(b, &texts)
	}
	return strings.Join(texts, "\n"), nil
}

var textKeys = map[string]bool{
	"text": true, "content": true, "title": true, "caption": true,
	"label": true, "alt": true, "heading": true, "quote": true,
}

func collectText(v any, out *[]string) {
	switch t := v.(type) {
	case map[string]any:
		for k, val := range t {
			if s, ok := val.(string); ok {
				if textKeys[k] && strings.TrimSpace(s) != "" {
					*out = append(*out, strings.TrimSpace(s))
				}
				continue
			}
			collectText(val, out)
		}
	case []any:
		for _, item := range t {
			if s, ok := item.(string); ok {
				if strings.TrimSpace(s) != "" {
					*out = append(*out, strings.TrimSpace(s))
				}
				continue
			}
			collectText(item, out)
		}
	}
}

// slugifyTitle extracts ASCII words from a title. Bangla-only titles yield ""
// and the caller falls back to a random slug (transliteration is a later
// enhancement; authors can set an explicit slug).
func slugifyTitle(title string) string {
	var b strings.Builder
	lastDash := true
	for _, r := range strings.ToLower(title) {
		switch {
		case (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9'):
			b.WriteRune(r)
			lastDash = false
		default:
			if !lastDash {
				b.WriteByte('-')
				lastDash = true
			}
		}
	}
	s := strings.Trim(b.String(), "-")
	if len(s) > 80 {
		s = strings.Trim(s[:80], "-")
	}
	if len(s) < 3 {
		return ""
	}
	return s
}

func randomSlug() string {
	buf := make([]byte, 4)
	_, _ = rand.Read(buf)
	return "post-" + hex.EncodeToString(buf)
}

// uniqueSlug appends -2, -3, ... until taken() reports free. Bounded:
// if taken() keeps failing (e.g. DB error reported as taken), fall back
// to a random slug instead of looping forever and hanging the request.
func uniqueSlug(base string, taken func(string) bool) string {
	if !taken(base) {
		return base
	}
	for i := 2; i <= 100; i++ {
		candidate := base + "-" + itoa(i)
		if !taken(candidate) {
			return candidate
		}
	}
	return randomSlug()
}

func itoa(i int) string {
	if i == 0 {
		return "0"
	}
	var digits []byte
	for i > 0 {
		digits = append([]byte{byte('0' + i%10)}, digits...)
		i /= 10
	}
	return string(digits)
}

// normalizeTags lowercases, slugifies, dedupes, caps at 10. Bangla tag names
// keep their name; slug falls back to a hash-like random suffix only when no
// ASCII survives — such tags are rejected instead so URLs stay meaningful.
func normalizeTags(in []string) ([]tagInput, error) {
	if len(in) > 10 {
		return nil, errors.New("at most 10 tags")
	}
	seen := map[string]bool{}
	var out []tagInput
	for _, raw := range in {
		name := strings.TrimSpace(raw)
		if name == "" {
			continue
		}
		if len([]rune(name)) > 50 {
			return nil, errors.New("tag too long")
		}
		slug := slugifyTitle(name)
		if slug == "" {
			// Try keeping digits/letters only, e.g. "C++" -> "c".
			var b strings.Builder
			for _, r := range strings.ToLower(name) {
				if unicode.Is(unicode.Latin, r) || unicode.IsDigit(r) {
					b.WriteRune(r)
				}
			}
			slug = b.String()
		}
		if slug == "" || !slugRe.MatchString(slug) {
			return nil, errors.New("tag must contain English letters or digits: " + name)
		}
		if seen[slug] {
			continue
		}
		seen[slug] = true
		out = append(out, tagInput{Name: name, Slug: slug})
	}
	return out, nil
}

type tagInput struct {
	Name string
	Slug string
}

// cursor is the opaque pagination token: last row's sort keys.
type cursor struct {
	PublishedNano int64  `json:"p"`
	ID            string `json:"i"`
	// HotScore is the last row's hot score for sort=hot. Cursors minted
	// before the first hot-rank change carried a float here and fail to
	// decode (400 invalid_cursor); cursors from the views-only era carry
	// a view count in the same field and simply paginate from a stale
	// position once, which is harmless.
	HotScore int64 `json:"h,omitempty"`
}

func encodeCursor(c cursor) string {
	raw, _ := json.Marshal(c)
	return base64.RawURLEncoding.EncodeToString(raw)
}

func decodeCursor(s string) (cursor, error) {
	var c cursor
	raw, err := base64.RawURLEncoding.DecodeString(s)
	if err != nil {
		return c, err
	}
	if err := json.Unmarshal(raw, &c); err != nil || c.ID == "" {
		return c, errors.New("invalid cursor")
	}
	return c, nil
}

func cursorTime(c cursor) time.Time {
	return time.Unix(0, c.PublishedNano).UTC()
}

func excerptFrom(plain string) string {
	plain = strings.Join(strings.Fields(plain), " ")
	r := []rune(plain)
	if len(r) > 200 {
		return string(r[:200]) + "…"
	}
	return plain
}

// Exported wrappers for the internal MCP API (step 15), which must apply
// exactly the same validation as the public posts API.
func ValidateBlocks(raw json.RawMessage, canRawHTML bool) (string, error) {
	return validateBlocks(raw, canRawHTML)
}
func SlugifyTitle(title string) string { return slugifyTitle(title) }
func RandomSlug() string               { return randomSlug() }
func ExcerptFrom(plain string) string  { return excerptFrom(plain) }
func ValidSlug(s string) bool          { return slugRe.MatchString(s) }
func UniqueSlug(base string, taken func(string) bool) string {
	return uniqueSlug(base, taken)
}

type TagInput = tagInput

func NormalizeTags(in []string) ([]TagInput, error) { return normalizeTags(in) }
