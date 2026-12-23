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
