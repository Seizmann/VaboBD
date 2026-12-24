package wallet

import (
	"strings"
	"testing"
	"time"

	"github.com/Seizmann/VaboBD/apps/main-backend/internal/auth"
)

func TestEarningAmountRemainderCarry(t *testing.T) {
	// Spec example: 19 valid views at 50/1000 -> 0 Vabna, remainder 950;
	// next day 1 view -> 1 Vabna, remainder 0.
	amount, rem := earningAmount(19, 50, 0)
	if amount != 0 || rem != 950 {
		t.Fatalf("19 views: amount=%d rem=%d, want 0/950", amount, rem)
	}
	amount, rem = earningAmount(1, 50, rem)
	if amount != 1 || rem != 0 {
		t.Fatalf("next day 1 view: amount=%d rem=%d, want 1/0", amount, rem)
	}
	cases := []struct {
		views, rate, remIn, wantAmount, wantRem int64
	}{
		{0, 50, 0, 0, 0},
		{1000, 50, 0, 50, 0},
		{2000, 50, 999, 100, 999},
		{20, 50, 0, 1, 0},
		{7, 50, 700, 1, 50},
		{100000, 50, 0, 5000, 0},
	}
	for _, tc := range cases {
		amount, rem := earningAmount(tc.views, tc.rate, tc.remIn)
		if amount != tc.wantAmount || rem != tc.wantRem {
			t.Errorf("earningAmount(%d,%d,%d)=%d/%d want %d/%d",
				tc.views, tc.rate, tc.remIn, amount, rem, tc.wantAmount, tc.wantRem)
		}
	}
}

func TestHoldEligible(t *testing.T) {
	day := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
	// hold 30: eligible when today >= day+30 (2026-12-31), not before.
	if holdEligible(day, time.Date(2026, 12, 30, 0, 0, 0, 0, time.UTC), 30) {
		t.Error("day+29 must not be eligible")
	}
	if !holdEligible(day, time.Date(2026, 12, 31, 0, 0, 0, 0, time.UTC), 30) {
		t.Error("day+30 must be eligible")
	}
	if !holdEligible(day, time.Date(2027, 2, 1, 0, 0, 0, 0, time.UTC), 30) {
		t.Error("long after hold must be eligible")
	}
	if holdEligible(day, day, 30) {
		t.Error("same day must not be eligible")
	}
}

func TestDhakaDayBoundary(t *testing.T) {
	// 2026-12-24T19:30Z is 2026-12-25 01:30 in Dhaka (UTC+6).
	got := dhakaDay(time.Date(2026, 12, 24, 19, 30, 0, 0, time.UTC))
	want := time.Date(2026, 12, 25, 0, 0, 0, 0, time.UTC)
	if !got.Equal(want) {
		t.Fatalf("dhakaDay = %v want %v", got, want)
	}
	// 17:59Z is 23:59 Dhaka, still the 24th.
	got = dhakaDay(time.Date(2026, 12, 24, 17, 59, 0, 0, time.UTC))
	want = time.Date(2026, 12, 24, 0, 0, 0, 0, time.UTC)
	if !got.Equal(want) {
		t.Fatalf("dhakaDay = %v want %v", got, want)
	}
}

func TestViewDecisionValidRules(t *testing.T) {
	base := viewDecision{
		ActiveSeconds: 30, Scrolled: true, ValidViewSeconds: 30,
		PostPublished: true, AuthorIsTrainer: true,
	}
	if !base.valid() {
		t.Fatal("base decision must be valid")
	}
	mutations := map[string]func(*viewDecision){
		"under threshold":    func(d *viewDecision) { d.ActiveSeconds = 29 },
		"no scroll":          func(d *viewDecision) { d.Scrolled = false },
		"author":             func(d *viewDecision) { d.IsAuthor = true },
		"staff":              func(d *viewDecision) { d.IsStaff = true },
		"bot":                func(d *viewDecision) { d.IsBot = true },
		"unpublished":        func(d *viewDecision) { d.PostPublished = false },
		"author not trainer": func(d *viewDecision) { d.AuthorIsTrainer = false },
	}
	for name, mutate := range mutations {
		d := base
		mutate(&d)
		if d.valid() {
			t.Errorf("%s must be invalid", name)
		}
	}
	d := base
	d.ActiveSeconds = 3600
	if !d.valid() {
		t.Error("long active time must stay valid")
	}
}

func TestBotUA(t *testing.T) {
	bots := []string{
		"", "Googlebot/2.1", "facebookexternalhit/1.1",
		"WhatsApp/2.0", "TelegramBot (like TwitterBot)",
		"Mozilla/5.0 (compatible; bingbot/2.0)",
		"curl/8.0", "HeadlessChrome/120", "python-requests/2.31",
		"GPTBot/1.0",
	}
	for _, ua := range bots {
		if !botUA(ua) {
			t.Errorf("botUA(%q) = false, want true", ua)
		}
	}
	humans := []string{
		"Mozilla/5.0 (Linux; Android 14; SM-A155F) AppleWebKit/537.36 Chrome/120 Mobile Safari/537.36",
		"Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 Chrome/120 Safari/537.36",
		"Mozilla/5.0 (iPhone; CPU iPhone OS 17_0 like Mac OS X) AppleWebKit/605.1.15 Safari/604.1",
	}
	for _, ua := range humans {
		if botUA(ua) {
			t.Errorf("botUA(%q) = true, want false", ua)
		}
	}
}

func TestReaderHash(t *testing.T) {
	s := &Service{key: []byte(strings.Repeat("0123456789abcdef", 2))}
	p := &auth.Principal{ID: "11111111-1111-1111-1111-111111111111"}
	userHash := s.readerHash(p, "", "203.0.113.7", "UA")
	if userHash != s.readerHash(p, "other-anon", "198.51.100.9", "OtherUA") {
		t.Error("logged-in reader hash must depend on account only")
	}
	anon1 := s.readerHash(nil, "anon-1", "203.0.113.7", "UA")
	if anon1 == s.readerHash(nil, "anon-2", "203.0.113.7", "UA") {
		t.Error("different anonymous ids must hash differently")
	}
	if anon1 == s.readerHash(nil, "anon-1", "198.51.100.9", "UA") {
		t.Error("guest hash must include IP signal")
	}
	if anon1 == userHash {
		t.Error("guest and user hashes must differ")
	}
	for _, h := range []string{userHash, anon1} {
		if strings.Contains(h, "203.0.113") || strings.Contains(h, "anon-1") {
			t.Errorf("hash leaks raw input: %q", h)
		}
	}
	other := &Service{key: []byte(strings.Repeat("fedcba9876543210", 2))}
	if other.readerHash(p, "", "", "") == userHash {
		t.Error("hash must be keyed")
	}
}

func TestApproxPoisha(t *testing.T) {
	cases := []struct{ vabna, rate, want int64 }{
		{100, 1000, 1000},   // 100 Vabna = ৳10 = 1000 poisha
		{5000, 1000, 50000}, // min mobile payout = ৳500
		{1, 1000, 10},
		{3, 333, 9}, // floor
		{0, 1000, 0},
		{-5, 1000, 0},
		{100, 0, 0},
	}
	for _, tc := range cases {
		if got := approxPoisha(tc.vabna, tc.rate); got != tc.want {
			t.Errorf("approxPoisha(%d,%d)=%d want %d", tc.vabna, tc.rate, got, tc.want)
		}
	}
}

func TestParseSettingInt(t *testing.T) {
	if v, ok := parseSettingInt([]byte("50")); !ok || v != 50 {
		t.Errorf("50 -> %d,%v", v, ok)
	}
	for _, raw := range []string{`"50"`, "true", "-1", "1.5", "null", ""} {
		if _, ok := parseSettingInt([]byte(raw)); ok {
			t.Errorf("parseSettingInt(%q) ok, want not ok", raw)
		}
	}
}

func TestStaffGate(t *testing.T) {
	if status, _ := staffGate("admin", true); status != 0 {
		t.Error("admin+TOTP must pass")
	}
	if status, _ := staffGate("moderator", true); status != 0 {
		t.Error("moderator+TOTP must pass")
	}
	if _, code := staffGate("moderator", false); code != "totp_setup_required" {
		t.Errorf("staff without TOTP code=%q", code)
	}
	if _, code := staffGate("user", true); code != "forbidden" {
		t.Errorf("regular user code=%q", code)
	}
}

func TestIPLimiter(t *testing.T) {
	l := newIPLimiter()
	now := time.Now()
	l.now = func() time.Time { return now }
	for i := 0; i < viewPingLimit; i++ {
		if !l.allow("k") {
			t.Fatalf("ping %d must be allowed", i)
		}
	}
	if l.allow("k") {
		t.Fatal("over-limit ping must be rejected")
	}
	if !l.allow("other") {
		t.Fatal("other key must be unaffected")
	}
	now = now.Add(viewPingWindow + time.Second)
	if !l.allow("k") {
		t.Fatal("new window must allow again")
	}
}

func TestCursorRoundTrip(t *testing.T) {
	raw := encodeCursor(cursor{Nano: 12345, ID: "11111111-1111-1111-1111-111111111111"})
	got, err := decodeCursor(raw)
	if err != nil || got.Nano != 12345 {
		t.Fatalf("round trip: %+v %v", got, err)
	}
	if _, err := decodeCursor("not-a-cursor"); err == nil {
		t.Fatal("garbage cursor must error")
	}
}
