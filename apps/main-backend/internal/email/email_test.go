package email

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/Seizmann/VaboBD/apps/main-backend/internal/config"
)

const testOrigin = "https://vabobd.top"

func TestRenderVerificationLinkRebuiltFromOrigin(t *testing.T) {
	// Even a poisoned localhost link in the payload must not survive.
	msg, err := render("email_verification", map[string]any{
		"token": "abc123",
		"link":  "http://localhost:3000/verify-email?token=abc123",
	}, testOrigin)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(msg.Text, "https://vabobd.top/verify-email?token=abc123") {
		t.Fatalf("link not rebuilt: %s", msg.Text)
	}
	if strings.Contains(msg.HTML, "localhost") {
		t.Fatalf("localhost leaked into HTML: %s", msg.HTML)
	}
}

func TestRenderEscapesUserContent(t *testing.T) {
	msg, err := render("post_rejected", map[string]any{
		"title":  `<script>alert(1)</script>`,
		"reason": `<b>spam</b>`,
	}, testOrigin)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(msg.HTML, "<script>") || strings.Contains(msg.HTML, "<b>spam</b>") {
		t.Fatalf("unescaped user content in HTML: %s", msg.HTML)
	}
	if !strings.Contains(msg.HTML, "&lt;script&gt;") {
		t.Fatalf("expected escaped title: %s", msg.HTML)
	}
}

func TestRenderUnknownTemplatePermanent(t *testing.T) {
	_, err := render("nope", map[string]any{}, testOrigin)
	if !errors.Is(err, ErrPermanent) {
		t.Fatalf("want ErrPermanent, got %v", err)
	}
}

func TestRenderAllTemplates(t *testing.T) {
	payloads := map[string]map[string]any{
		"email_verification": {"token": "t"},
		"password_reset":     {"token": "t"},
		"post_approved":      {"title": "শিরোনাম", "slug": "hello"},
		"post_rejected":      {"title": "শিরোনাম", "reason": "কারণ"},
		"trainer_approved":   {"founding": true},
		"trainer_rejected":   {"reason": "কারণ"},
		"payout_completed":   {"amount": "৳100", "transaction_id": "TX1"},
		"payout_rejected":    {"amount": "৳100", "reason": "কারণ"},
		"security_alert":     {"event": "password_changed"},
	}
	for tmpl, payload := range payloads {
		msg, err := render(tmpl, payload, testOrigin)
		if err != nil {
			t.Fatalf("%s: %v", tmpl, err)
		}
		if msg.Subject == "" || msg.Text == "" || msg.HTML == "" {
			t.Fatalf("%s: empty part", tmpl)
		}
		if strings.Contains(msg.HTML, "localhost") || strings.Contains(msg.Text, "localhost") {
			t.Fatalf("%s: localhost link", tmpl)
		}
	}
}

func TestBackoff(t *testing.T) {
	if backoff(0) != time.Minute || backoff(1) != 2*time.Minute || backoff(3) != 8*time.Minute {
		t.Fatal("unexpected backoff steps")
	}
	if backoff(20) != 6*time.Hour {
		t.Fatal("backoff must cap at 6h")
	}
}

func fakeKey(t *testing.T) string {
	t.Helper()
	buf := make([]byte, 16)
	if _, err := rand.Read(buf); err != nil {
		t.Fatal(err)
	}
	return "test-" + hex.EncodeToString(buf)
}

func testWorker(t *testing.T, endpoint string) *Worker {
	return &Worker{
		cfg: config.Config{
			BrevoAPIKey:    fakeKey(t),
			EmailFrom:      "no-reply@vabobd.top",
			EmailFromName:  "VaboBD.top",
			AllowedOrigins: []string{testOrigin},
		},
		logger:   slog.New(slog.NewTextHandler(io.Discard, nil)),
		client:   &http.Client{Timeout: 5 * time.Second},
		endpoint: endpoint,
		now:      time.Now,
	}
}

func TestSendBrevoSuccess(t *testing.T) {
	var gotKey, gotBody string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotKey = r.Header.Get("api-key")
		raw, _ := io.ReadAll(r.Body)
		gotBody = string(raw)
		w.WriteHeader(http.StatusCreated)
		_, _ = w.Write([]byte(`{"messageId":"<msg-1@brevo>"}`))
	}))
	defer srv.Close()

	w := testWorker(t, srv.URL)
	id, err := w.sendBrevo(context.Background(), "user@example.com",
		rendered{Subject: "s", Text: "t", HTML: "<p>h</p>"})
	if err != nil {
		t.Fatal(err)
	}
	if id != "<msg-1@brevo>" {
		t.Fatalf("message id %q", id)
	}
	if gotKey == "" || gotKey != w.cfg.BrevoAPIKey {
		t.Fatal("api-key header missing/wrong")
	}
	var body map[string]any
	if err := json.Unmarshal([]byte(gotBody), &body); err != nil {
		t.Fatal(err)
	}
	if body["subject"] != "s" || body["textContent"] != "t" || body["htmlContent"] != "<p>h</p>" {
		t.Fatalf("body shape: %s", gotBody)
	}
}

func TestSendBrevoErrorClasses(t *testing.T) {
	cases := []struct {
		status    int
		permanent bool
	}{
		{400, true}, {401, true}, {408, false}, {429, false}, {500, false}, {503, false},
	}
	for _, tc := range cases {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(tc.status)
			_, _ = w.Write([]byte(`{"code":"x","message":"y"}`))
		}))
		w := testWorker(t, srv.URL)
		_, err := w.sendBrevo(context.Background(), "user@example.com", rendered{Subject: "s"})
		srv.Close()
		if err == nil {
			t.Fatalf("%d: want error", tc.status)
		}
		if errors.Is(err, ErrPermanent) != tc.permanent {
			t.Fatalf("%d: permanent=%v want %v (%v)", tc.status, errors.Is(err, ErrPermanent), tc.permanent, err)
		}
		if strings.Contains(err.Error(), w.cfg.BrevoAPIKey) {
			t.Fatalf("%d: error leaks API key", tc.status)
		}
	}
}

func TestWorkerDisabledWithoutKey(t *testing.T) {
	w := testWorker(t, "http://127.0.0.1:1")
	w.cfg.BrevoAPIKey = ""
	done := make(chan struct{})
	go func() { w.Run(context.Background()); close(done) }()
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("Run must return immediately without API key")
	}
}
