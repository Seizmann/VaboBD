package engagement

import (
	"strings"
	"testing"
	"time"
)

func TestCountLinks(t *testing.T) {
	cases := map[string]int{
		"no links here":                        0,
		"see https://example.com/a":            1,
		"http://a.b www.c.d https://e.f/g?x=1": 3,
		"HTTPS://EXAMPLE.COM":                  1,
		"email me at a@b.com":                  0,
	}
	for body, want := range cases {
		if got := countLinks(body); got != want {
			t.Errorf("countLinks(%q) = %d, want %d", body, got, want)
		}
	}
}

func TestValidateCommentBody(t *testing.T) {
	if code := validateCommentBody("  ", "new"); code != "invalid_comment" {
		t.Errorf("blank = %q", code)
	}
	if code := validateCommentBody(strings.Repeat("অ", maxCommentChars+1), "trusted"); code != "invalid_comment" {
		t.Errorf("too long = %q", code)
	}
	three := "a https://1.x https://2.x https://3.x"
	if code := validateCommentBody(three, "new"); code != "too_many_links" {
		t.Errorf("new user 3 links = %q", code)
	}
	if code := validateCommentBody(three, "trusted"); code != "" {
		t.Errorf("trusted 3 links = %q", code)
	}
	if code := validateCommentBody("ভালো পোস্ট!", "new"); code != "" {
		t.Errorf("bangla = %q", code)
	}
}

func TestCommentLimiter(t *testing.T) {
	l := newCommentLimiter()
	now := time.Now()
	for i := 0; i < commentRateLimit; i++ {
		if !l.allow("u1", now) {
			t.Fatalf("hit %d rejected early", i)
		}
	}
	if l.allow("u1", now) {
		t.Error("11th comment in a minute allowed")
	}
	if !l.allow("u2", now) {
		t.Error("other user blocked")
	}
	if !l.allow("u1", now.Add(61*time.Second)) {
		t.Error("window did not slide")
	}
}

func TestCursorRoundTrip(t *testing.T) {
	id := "123e4567-e89b-12d3-a456-426614174000"
	got, err := decodeCursor(encodeCursor(cursor{Nano: 42, ID: id}))
	if err != nil || got.Nano != 42 || got.ID != id {
		t.Errorf("round trip = %+v, %v", got, err)
	}
	if _, err := decodeCursor("not-a-cursor"); err == nil {
		t.Error("garbage cursor accepted")
	}
}

func TestParseProfilePatch(t *testing.T) {
	avatarID := "123e4567-e89b-12d3-a456-426614174000"

	// Full patch: values trimmed, avatar id kept.
	patch, code := parseProfilePatch([]byte(
		`{"display_name":"  সিজান  ","bio":"  লিখতে ভালোবাসি। ","avatar_media_id":"` + avatarID + `"}`))
	if code != "" || patch.displayName == nil || *patch.displayName != "সিজান" ||
		patch.bio == nil || *patch.bio != "লিখতে ভালোবাসি।" ||
		!patch.avatarSet || patch.avatarMediaID == nil || *patch.avatarMediaID != avatarID {
		t.Errorf("full patch = %+v, code %q", patch, code)
	}

	// Absent avatar leaves the picture alone; explicit null removes it.
	patch, code = parseProfilePatch([]byte(`{"bio":""}`))
	if code != "" || patch.avatarSet || patch.bio == nil || *patch.bio != "" {
		t.Errorf("bio-only patch = %+v, code %q", patch, code)
	}
	patch, code = parseProfilePatch([]byte(`{"avatar_media_id":null}`))
	if code != "" || !patch.avatarSet || patch.avatarMediaID != nil {
		t.Errorf("remove-avatar patch = %+v, code %q", patch, code)
	}

	// Bio newlines survive; CRLF normalises.
	patch, code = parseProfilePatch([]byte(`{"bio":"এক\r\nদুই"}`))
	if code != "" || patch.bio == nil || *patch.bio != "এক\nদুই" {
		t.Errorf("bio newline = %+v, code %q", patch, code)
	}

	bad := map[string]string{
		`{}`:                               "invalid_input",
		`not json`:                         "invalid_input",
		`{"unknown":1}`:                    "invalid_input",
		`{"display_name":""}`:              "invalid_display_name",
		`{"display_name":"   "}`:           "invalid_display_name",
		`{"display_name":null}`:            "invalid_display_name",
		`{"display_name":42}`:              "invalid_display_name",
		`{"display_name":"a\u0007b"}`:      "invalid_display_name",
		`{"bio":null}`:                     "invalid_bio",
		`{"bio":"a\u0000b"}`:               "invalid_bio",
		`{"avatar_media_id":"not-a-uuid"}`: "invalid_avatar",
		`{"avatar_media_id":42}`:           "invalid_avatar",
		`{"display_name":"` + strings.Repeat("অ", maxDisplayNameChars+1) + `"}`: "invalid_display_name",
		`{"bio":"` + strings.Repeat("অ", maxBioChars+1) + `"}`:                  "invalid_bio",
	}
	for body, want := range bad {
		if _, code := parseProfilePatch([]byte(body)); code != want {
			t.Errorf("parseProfilePatch(%s) code = %q, want %q", body, code, want)
		}
	}

	// Boundary lengths pass (rune-counted, so Bangla is not penalised).
	if _, code := parseProfilePatch([]byte(
		`{"display_name":"` + strings.Repeat("অ", maxDisplayNameChars) +
			`","bio":"` + strings.Repeat("অ", maxBioChars) + `"}`)); code != "" {
		t.Errorf("boundary lengths code = %q, want ok", code)
	}
}
