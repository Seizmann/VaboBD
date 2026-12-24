package posts

import (
	"encoding/json"
	"strings"
	"testing"
	"time"
)

func TestSlugifyTitle(t *testing.T) {
	cases := map[string]string{
		"How to use bKash in 2026!": "how-to-use-bkash-in-2026",
		"  Hello   World  ":         "hello-world",
		"বিকাশ অ্যাপ গাইড":          "",
		"বিকাশ bkash গাইড":          "bkash",
		"ab":                        "",
		"C++ tips & tricks":         "c-tips-tricks",
	}
	for in, want := range cases {
		if got := slugifyTitle(in); got != want {
			t.Errorf("slugifyTitle(%q) = %q, want %q", in, got, want)
		}
	}
	if s := randomSlug(); !strings.HasPrefix(s, "post-") || !slugRe.MatchString(s) {
		t.Errorf("randomSlug = %q", s)
	}
}

func TestUniqueSlug(t *testing.T) {
	taken := map[string]bool{"hello": true, "hello-2": true}
	got := uniqueSlug("hello", func(s string) bool { return taken[s] })
	if got != "hello-3" {
		t.Errorf("uniqueSlug = %q, want hello-3", got)
	}
	if got := uniqueSlug("free", func(s string) bool { return taken[s] }); got != "free" {
		t.Errorf("uniqueSlug free = %q", got)
	}
}

func TestValidateBlocksAndPlainText(t *testing.T) {
	raw := json.RawMessage(`[
		{"type":"heading","text":"Title here"},
		{"type":"paragraph","content":"Hello world","animation":"fade-in"},
		{"type":"accordion","items":[{"title":"Q1","text":"A1"}]},
		{"type":"image","src":"https://example.com/x.webp","alt":"a cat"}
	]`)
	plain, err := validateBlocks(raw, false)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"Title here", "Hello world", "Q1", "A1", "a cat"} {
		if !strings.Contains(plain, want) {
			t.Errorf("plain %q missing %q", plain, want)
		}
	}
	if strings.Contains(plain, "fade-in") || strings.Contains(plain, "example.com") {
		t.Errorf("plain leaked non-text fields: %q", plain)
	}
	if _, err := validateBlocks(json.RawMessage(`[{"type":"script","text":"x"}]`), true); err == nil {
		t.Error("unknown block type accepted")
	}
	if _, err := validateBlocks(json.RawMessage(`{"type":"paragraph"}`), false); err == nil {
		t.Error("non-array accepted")
	}
	if _, err := validateBlocks(json.RawMessage(`[{"type":"html","content":"<b>x</b>"}]`), false); err != errRawHTMLForbidden {
		t.Errorf("html gating err = %v", err)
	}
	if _, err := validateBlocks(json.RawMessage(`[{"type":"html","content":"<b>x</b>"}]`), true); err != nil {
		t.Errorf("admin html rejected: %v", err)
	}
	big := json.RawMessage(`[{"type":"paragraph","text":"` + strings.Repeat("a", maxBlockJSONBytes) + `"}]`)
	if _, err := validateBlocks(big, false); err == nil {
		t.Error("oversized blocks accepted")
	}
}

func TestNormalizeTags(t *testing.T) {
	tags, err := normalizeTags([]string{"bKash", "Mobile Banking", "bkash", "  AI  "})
	if err != nil {
		t.Fatal(err)
	}
	if len(tags) != 3 || tags[0].Slug != "bkash" || tags[1].Slug != "mobile-banking" || tags[2].Slug != "ai" {
		t.Errorf("tags = %+v", tags)
	}
	if _, err := normalizeTags([]string{"বাংলা"}); err == nil {
		t.Error("bangla-only tag accepted")
	}
	many := make([]string, 11)
	for i := range many {
		many[i] = "tag" + itoa(i)
	}
	if _, err := normalizeTags(many); err == nil {
		t.Error("11 tags accepted")
	}
}

func TestCursorRoundTrip(t *testing.T) {
	in := cursor{PublishedNano: time.Now().UnixNano(), ID: "abc-123", HotScore: 3}
	out, err := decodeCursor(encodeCursor(in))
	if err != nil || out != in {
		t.Errorf("cursor = %+v err=%v", out, err)
	}
	if _, err := decodeCursor("not-a-cursor!!"); err == nil {
		t.Error("bad cursor accepted")
	}
}

func TestExcerptFrom(t *testing.T) {
	if got := excerptFrom("hello   world\nagain"); got != "hello world again" {
		t.Errorf("excerpt = %q", got)
	}
	long := excerptFrom(strings.Repeat("ক", 300))
	if len([]rune(long)) != 201 {
		t.Errorf("long excerpt runes = %d", len([]rune(long)))
	}
}
