package search

import "testing"

func TestNormalize(t *testing.T) {
	cases := map[string]string{
		"  Bkash!! ": "bkash",
		"বিকাশ অ্যাকাউন্ট": "বিকাশ অ্যাকাউন্ট",
		"a---b_c": "a b c",
		"":        "",
		"!!!":     "",
	}
	for in, want := range cases {
		if got := normalize(in); got != want {
			t.Errorf("normalize(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestTSQuery(t *testing.T) {
	got := tsQuery([][]string{{"bkash", "বিকাশ"}, {"account", "অ্যাকাউন্ট"}})
	want := "(('bkash':*) | ('বিকাশ':*)) & (('account':*) | ('অ্যাকাউন্ট':*))"
	if got != want {
		t.Errorf("tsQuery = %q, want %q", got, want)
	}
}

func TestCursorRoundTrip(t *testing.T) {
	c, ok := decodeCursor(encodeCursor(cursor{Score: 1.25, ID: "abc"}))
	if !ok || c.Score != 1.25 || c.ID != "abc" {
		t.Errorf("cursor round trip failed: %+v ok=%v", c, ok)
	}
	if _, ok := decodeCursor("not-a-cursor!!"); ok {
		t.Error("invalid cursor accepted")
	}
}
