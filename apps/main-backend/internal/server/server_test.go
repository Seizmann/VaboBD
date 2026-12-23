package server

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/gofiber/fiber/v3"
	"github.com/gofiber/fiber/v3/middleware/requestid"

	"github.com/Seizmann/VaboBD/apps/main-backend/internal/buildinfo"
	"github.com/Seizmann/VaboBD/apps/main-backend/internal/config"
)

type fakePinger struct {
	err   error
	calls int
}

func (f *fakePinger) Ping(ctx context.Context) error {
	f.calls++
	return f.err
}

func testConfig() config.Config {
	return config.Config{
		DatabaseURL:    "postgres://user:pass@localhost:5432/vabobd",
		Port:           8080,
		BaseURL:        "https://api.vabobd.top",
		AllowedOrigins: []string{"https://vabobd.top", "https://officia.vabobd.top"},
	}
}

func discardLogger() *slog.Logger {
	return slog.New(slog.NewJSONHandler(io.Discard, nil))
}

func doRequest(t *testing.T, app *fiber.App, method, target string, headers map[string]string) (*http.Response, []byte) {
	t.Helper()
	req := httptest.NewRequest(method, target, nil)
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	resp, err := app.Test(req, fiber.TestConfig{Timeout: 5 * time.Second, FailOnTimeout: true})
	if err != nil {
		t.Fatalf("%s %s: %v", method, target, err)
	}
	defer func() { _ = resp.Body.Close() }()
	body, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatalf("read body: %v", err)
	}
	return resp, body
}

func decodeEnvelope(t *testing.T, body []byte) errorEnvelope {
	t.Helper()
	var env errorEnvelope
	if err := json.Unmarshal(body, &env); err != nil {
		t.Fatalf("decode error envelope %q: %v", body, err)
	}
	return env
}

func TestHealthzDoesNotDependOnDatabase(t *testing.T) {
	db := &fakePinger{err: errors.New("database down")}
	app := newApp(testConfig(), db, nil, discardLogger())

	resp, body := doRequest(t, app, http.MethodGet, "/healthz", nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status = %d, want 200; body=%s", resp.StatusCode, body)
	}
	var payload statusResponse
	if err := json.Unmarshal(body, &payload); err != nil {
		t.Fatalf("decode body %q: %v", body, err)
	}
	if payload.Status != "ok" {
		t.Errorf("status = %q, want ok", payload.Status)
	}
	if db.calls != 0 {
		t.Errorf("database ping called %d times, want 0", db.calls)
	}
}

func TestReadyzDatabaseUp(t *testing.T) {
	db := &fakePinger{}
	app := newApp(testConfig(), db, nil, discardLogger())

	resp, body := doRequest(t, app, http.MethodGet, "/readyz", nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status = %d, want 200; body=%s", resp.StatusCode, body)
	}
	var payload statusResponse
	if err := json.Unmarshal(body, &payload); err != nil {
		t.Fatalf("decode body %q: %v", body, err)
	}
	if payload.Status != "ok" {
		t.Errorf("status = %q, want ok", payload.Status)
	}
	if db.calls != 1 {
		t.Errorf("database ping called %d times, want 1", db.calls)
	}
}

func TestReadyzDatabaseDown(t *testing.T) {
	app := newApp(testConfig(), &fakePinger{err: errors.New("database down")}, nil, discardLogger())

	resp, body := doRequest(t, app, http.MethodGet, "/readyz", nil)
	if resp.StatusCode != http.StatusServiceUnavailable {
		t.Fatalf("status = %d, want 503; body=%s", resp.StatusCode, body)
	}
	if ct := resp.Header.Get("Content-Type"); !strings.Contains(ct, "application/json") {
		t.Errorf("Content-Type = %q, want JSON", ct)
	}
	env := decodeEnvelope(t, body)
	if env.Error.Code != "not_ready" {
		t.Errorf("error.code = %q, want not_ready", env.Error.Code)
	}
	if env.Error.RequestID == "" {
		t.Error("error.request_id is empty")
	}
}

func TestAPIHealth(t *testing.T) {
	oldVersion, oldCommit := buildinfo.Version, buildinfo.Commit
	buildinfo.Version, buildinfo.Commit = "1.2.3", "abc123"
	t.Cleanup(func() { buildinfo.Version, buildinfo.Commit = oldVersion, oldCommit })

	app := newApp(testConfig(), &fakePinger{}, nil, discardLogger())
	resp, body := doRequest(t, app, http.MethodGet, "/api/v1/health", nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status = %d, want 200; body=%s", resp.StatusCode, body)
	}
	var payload healthResponse
	if err := json.Unmarshal(body, &payload); err != nil {
		t.Fatalf("decode body %q: %v", body, err)
	}
	if payload.Status != "ok" || payload.Version != "1.2.3" || payload.Commit != "abc123" {
		t.Errorf("payload = %+v", payload)
	}
}

func TestNotFoundEnvelope(t *testing.T) {
	app := newApp(testConfig(), &fakePinger{}, nil, discardLogger())

	resp, body := doRequest(t, app, http.MethodGet, "/does-not-exist", nil)
	if resp.StatusCode != http.StatusNotFound {
		t.Fatalf("status = %d, want 404; body=%s", resp.StatusCode, body)
	}
	env := decodeEnvelope(t, body)
	if env.Error.Code != "not_found" {
		t.Errorf("error.code = %q, want not_found", env.Error.Code)
	}
	if env.Error.Message == "" {
		t.Error("error.message is empty")
	}
	if rid := resp.Header.Get("X-Request-ID"); rid == "" || env.Error.RequestID != rid {
		t.Errorf("request_id mismatch: header=%q body=%q", rid, env.Error.RequestID)
	}
}

func TestMethodNotAllowedEnvelope(t *testing.T) {
	app := newApp(testConfig(), &fakePinger{}, nil, discardLogger())

	resp, body := doRequest(t, app, http.MethodPost, "/healthz", nil)
	if resp.StatusCode != http.StatusMethodNotAllowed {
		t.Fatalf("status = %d, want 405; body=%s", resp.StatusCode, body)
	}
	env := decodeEnvelope(t, body)
	if env.Error.Code != "method_not_allowed" {
		t.Errorf("error.code = %q, want method_not_allowed", env.Error.Code)
	}
}

func TestPanicRecoveryUsesEnvelopeAndDoesNotLeakPanicValue(t *testing.T) {
	var logs bytes.Buffer
	logger := slog.New(slog.NewJSONHandler(&logs, nil))
	app := fiber.New(fiber.Config{ErrorHandler: errorHandler(logger)})
	app.Use(requestid.New())
	app.Use(requestLogger(logger))
	app.Use(recoverPanic(logger))
	app.Get("/boom", func(c fiber.Ctx) error {
		panic("postgres://user:supersecret@host/db")
	})

	resp, body := doRequest(t, app, http.MethodGet, "/boom", nil)
	if resp.StatusCode != http.StatusInternalServerError {
		t.Fatalf("status = %d, want 500; body=%s", resp.StatusCode, body)
	}
	env := decodeEnvelope(t, body)
	if env.Error.Code != "internal_error" {
		t.Errorf("error.code = %q, want internal_error", env.Error.Code)
	}
	if strings.Contains(string(body), "supersecret") {
		t.Errorf("response leaks panic value: %s", body)
	}
	if strings.Contains(logs.String(), "supersecret") {
		t.Errorf("logs leak panic value: %s", logs.String())
	}
}

func TestCORSAllowedOrigin(t *testing.T) {
	app := newApp(testConfig(), &fakePinger{}, nil, discardLogger())

	resp, _ := doRequest(t, app, http.MethodOptions, "/api/v1/health", map[string]string{
		"Origin":                        "https://vabobd.top",
		"Access-Control-Request-Method": "GET",
	})
	if got := resp.Header.Get("Access-Control-Allow-Origin"); got != "https://vabobd.top" {
		t.Errorf("Access-Control-Allow-Origin = %q, want https://vabobd.top", got)
	}
	if got := resp.Header.Get("Access-Control-Allow-Credentials"); got != "true" {
		t.Errorf("Access-Control-Allow-Credentials = %q, want true", got)
	}
}

func TestCORSDisallowedOrigin(t *testing.T) {
	app := newApp(testConfig(), &fakePinger{}, nil, discardLogger())

	resp, _ := doRequest(t, app, http.MethodGet, "/healthz", map[string]string{
		"Origin": "https://evil.example",
	})
	if got := resp.Header.Get("Access-Control-Allow-Origin"); got != "" {
		t.Errorf("Access-Control-Allow-Origin = %q, want empty for disallowed origin", got)
	}
	if got := resp.Header.Get("Access-Control-Allow-Credentials"); got != "" {
		t.Errorf("Access-Control-Allow-Credentials = %q, want empty for disallowed origin", got)
	}
}

func TestSecurityHeaders(t *testing.T) {
	app := newApp(testConfig(), &fakePinger{}, nil, discardLogger())

	resp, _ := doRequest(t, app, http.MethodGet, "/healthz", nil)
	if got := resp.Header.Get("X-Content-Type-Options"); got != "nosniff" {
		t.Errorf("X-Content-Type-Options = %q, want nosniff", got)
	}
	if got := resp.Header.Get("X-Frame-Options"); got == "" {
		t.Error("X-Frame-Options is empty")
	}
	if got := resp.Header.Get("Referrer-Policy"); got == "" {
		t.Error("Referrer-Policy is empty")
	}
}

func TestRequestLoggingOmitsSecrets(t *testing.T) {
	var logs bytes.Buffer
	logger := slog.New(slog.NewJSONHandler(&logs, nil))
	app := newApp(testConfig(), &fakePinger{}, nil, logger)

	req := httptest.NewRequest(http.MethodGet, "/healthz?token=querysecret", nil)
	req.Header.Set("Cookie", "session=cookiesecret")
	req.Header.Set("Authorization", "Bearer tokensecret")
	resp, err := app.Test(req, fiber.TestConfig{Timeout: 5 * time.Second, FailOnTimeout: true})
	if err != nil {
		t.Fatalf("request: %v", err)
	}
	_ = resp.Body.Close()

	line := logs.String()
	for _, want := range []string{`"method":"GET"`, `"path":"/healthz"`, `"status":200`, `"latency_ms"`, `"request_id"`} {
		if !strings.Contains(line, want) {
			t.Errorf("log line %q missing %s", line, want)
		}
	}
	for _, secret := range []string{"cookiesecret", "tokensecret", "querysecret"} {
		if strings.Contains(line, secret) {
			t.Errorf("log line leaks %q: %s", secret, line)
		}
	}
}
