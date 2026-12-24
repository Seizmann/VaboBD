// Package wallet implements roadmap step 13 (REQUIREMENT.md §9): public
// view counting, valid-view qualification, daily Vabna earning with
// remainder carry, the 30-day hold with reversal, wallet/ledger reads, and
// the admin exchange-rate controls, and payouts (step 14, payout.go).
//
// Money rules (§9.2): integer Vabna / poisha only, never floats;
// wallet_ledger is append-only with a unique idempotency key per entry;
// earning only from Trainers' published posts; raw reader IPs are never
// stored or logged — only HMAC hashes keyed by AUTH_ENCRYPTION_KEY.
//
// Settings keys are the seeded ones (migration 20261223000004):
// earning_vabna_per_1000_valid_views, earning_hold_days,
// valid_view_seconds, payout_min_vabna_mobile, payout_min_vabna_bank.
package wallet

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"log/slog"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/gofiber/fiber/v3"
	"github.com/gofiber/fiber/v3/middleware/requestid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/Seizmann/VaboBD/apps/main-backend/internal/auth"
)

// Defaults mirror the seeded settings / initial exchange rate, used only
// when a row is missing or unreadable so money math never breaks.
const (
	defaultVabnaPer1000Views = 50
	defaultHoldDays          = 30
	defaultValidViewSeconds  = 30
	defaultMinPayoutMobile   = 5000
	defaultMinPayoutBank     = 10000
	defaultRatePoishaPer100  = 1000 // 100 Vabna = ৳10
)

// Service holds wallet dependencies. key is AUTH_ENCRYPTION_KEY, used only
// as the HMAC key for reader/IP hashes. payoutKey is
// PAYOUT_ENCRYPTION_KEY (nil when unconfigured): it encrypts payout
// method account details at rest (payout_crypto.go).
type Service struct {
	pool      *pgxpool.Pool
	auth      *auth.Service
	key       []byte
	payoutKey []byte
	logger    *slog.Logger
	now       func() time.Time
	limiter   *ipLimiter
}

func NewService(pool *pgxpool.Pool, authSvc *auth.Service, key []byte) *Service {
	return &Service{
		pool: pool, auth: authSvc, key: key,
		logger: slog.Default(), now: time.Now, limiter: newIPLimiter(),
	}
}

// WithLogger sets the job logger (cmd/server). Returns s for chaining.
func (s *Service) WithLogger(logger *slog.Logger) *Service {
	if logger != nil {
		s.logger = logger
	}
	return s
}

// WithPayoutEncryptionKey sets PAYOUT_ENCRYPTION_KEY (32 bytes; nil =
// unconfigured). Returns s for chaining.
func (s *Service) WithPayoutEncryptionKey(key []byte) *Service {
	s.payoutKey = key
	return s
}

// Register mounts wallet routes. CSRF Origin check covers state-changing
// routes; the view ping is optional-auth (guests count too).
func (s *Service) Register(app *fiber.App) {
	g := app.Group("/api/v1", s.auth.CSRFOriginCheck)

	g.Post("/posts/:slug/view", s.auth.OptionalAuth, s.recordView)

	g.Get("/me/wallet", s.auth.RequireAuth, s.myWallet)
	g.Get("/me/payout-methods", s.auth.RequireAuth, s.listPayoutMethods)
	g.Post("/me/payout-methods", s.auth.RequireAuth, s.createPayoutMethod)
	g.Get("/me/payout-methods/:id", s.auth.RequireAuth, s.getPayoutMethod)
	g.Patch("/me/payout-methods/:id", s.auth.RequireAuth, s.updatePayoutMethod)
	g.Delete("/me/payout-methods/:id", s.auth.RequireAuth, s.deletePayoutMethod)
	g.Post("/me/payouts", s.auth.RequireAuth, s.createPayout)
	g.Get("/me/payouts", s.auth.RequireAuth, s.listMyPayouts)
	g.Get("/me/payouts/:id", s.auth.RequireAuth, s.getMyPayout)
	g.Post("/me/payouts/:id/cancel", s.auth.RequireAuth, s.cancelPayout)
	g.Get("/me/wallet/ledger", s.auth.RequireAuth, s.myLedger)
	g.Get("/me/earning", s.auth.RequireAuth, s.myEarning)

	admin := app.Group("/api/v1/admin/wallet",
		s.auth.CSRFOriginCheck, s.auth.RequireAuth, s.requireStaff)
	admin.Get("/overview", s.adminOverview)
	admin.Get("/exchange-rates", s.adminRateHistory)
	admin.Post("/exchange-rate", s.requireAdmin, s.adminSetRate)

	// Payouts: admin-only including reads (moderators cannot touch
	// money, §4.1). requireStaff already enforced staff + TOTP.
	payouts := app.Group("/api/v1/admin/payouts",
		s.auth.CSRFOriginCheck, s.auth.RequireAuth, s.requireStaff, s.requireAdmin)
	payouts.Get("/", s.adminListPayouts)
	payouts.Get("/:id", s.adminGetPayout)
	payouts.Post("/:id/approve", s.adminApprovePayout)
	payouts.Post("/:id/complete", s.adminCompletePayout)
	payouts.Post("/:id/reject", s.adminRejectPayout)
}

// --- shared helpers (same envelope as auth/posts/admin) ---

type errEnvelope struct {
	Error struct {
		Code      string `json:"code"`
		Message   string `json:"message"`
		RequestID string `json:"request_id,omitempty"`
	} `json:"error"`
}

func writeErr(c fiber.Ctx, status int, code, message string) error {
	var env errEnvelope
	env.Error.Code = code
	env.Error.Message = message
	env.Error.RequestID = requestid.FromContext(c)
	return c.Status(status).JSON(env)
}

func internalErr(c fiber.Ctx) error {
	return writeErr(c, fiber.StatusInternalServerError, "internal_error", "Internal server error")
}

func notFound(c fiber.Ctx) error {
	return writeErr(c, fiber.StatusNotFound, "not_found", "Not found")
}

func bindJSON(c fiber.Ctx, v any) bool {
	return json.Unmarshal(c.Body(), v) == nil
}

func clampLimit(raw string, def int) int {
	n, err := strconv.Atoi(raw)
	if err != nil || n < 1 {
		return def
	}
	if n > 50 {
		return 50
	}
	return n
}

// --- Dhaka day boundary ---

var dhakaLoc = loadDhaka()

func loadDhaka() *time.Location {
	loc, err := time.LoadLocation("Asia/Dhaka")
	if err != nil {
		// Bangladesh has no DST; UTC+6 is exact if tzdata is missing.
		return time.FixedZone("Asia/Dhaka", 6*60*60)
	}
	return loc
}

// dhakaDay returns the Asia/Dhaka calendar date of t as a UTC-midnight
// time, the shape pgx sends for a `date` column and compares cleanly.
func dhakaDay(t time.Time) time.Time {
	d := t.In(dhakaLoc)
	return time.Date(d.Year(), d.Month(), d.Day(), 0, 0, 0, 0, time.UTC)
}

// --- settings + rate ---

type walletSettings struct {
	VabnaPer1000Views int64
	HoldDays          int64
	ValidViewSeconds  int64
	MinPayoutMobile   int64
	MinPayoutBank     int64
}

func defaultSettings() walletSettings {
	return walletSettings{
		VabnaPer1000Views: defaultVabnaPer1000Views,
		HoldDays:          defaultHoldDays,
		ValidViewSeconds:  defaultValidViewSeconds,
		MinPayoutMobile:   defaultMinPayoutMobile,
		MinPayoutBank:     defaultMinPayoutBank,
	}
}

// parseSettingInt reads a seeded numeric setting value (JSON number).
// ok=false for anything else so callers keep the default.
func parseSettingInt(raw []byte) (int64, bool) {
	text := strings.TrimSpace(string(raw))
	if text == "" {
		return 0, false
	}
	for _, r := range text {
		if r < '0' || r > '9' {
			return 0, false
		}
	}
	v, err := strconv.ParseInt(text, 10, 64)
	if err != nil {
		return 0, false
	}
	return v, true
}

func (s *Service) settings(ctx context.Context) walletSettings {
	return s.settingsQ(ctx, s.pool)
}

type exchangeRate struct {
	ID                   string    `json:"id,omitempty"`
	BDTPoishaPer100Vabna int64     `json:"bdt_poisha_per_100_vabna"`
	EffectiveAt          time.Time `json:"effective_at"`
	CreatedBy            *string   `json:"created_by,omitempty"`
	CreatedByUsername    *string   `json:"created_by_username,omitempty"`
	Reason               string    `json:"reason,omitempty"`
	CreatedAt            time.Time `json:"created_at,omitempty"`
}

// currentRate is the latest rate already in effect. Rate rows are
// append-only and a new row takes effect at insert time, so changes are
// forward-only: past earning_daily amounts (in Vabna) never move, and a
// future payout locks the rate at request time (step 14).
func (s *Service) currentRate(ctx context.Context) exchangeRate {
	return s.currentRateQ(ctx, s.pool)
}

// approxPoisha converts Vabna to poisha at a rate, integer floor:
// floor(vabna * poishaPer100 / 100). Same formula the payout_requests
// check constraint enforces.
func approxPoisha(vabna, poishaPer100 int64) int64 {
	if vabna <= 0 || poishaPer100 <= 0 {
		return 0
	}
	return vabna * poishaPer100 / 100
}

// --- reader identity ---

func hmacHex(key []byte, msg string) string {
	m := hmac.New(sha256.New, key)
	m.Write([]byte(msg))
	return base64.RawURLEncoding.EncodeToString(m.Sum(nil))
}

// readerHash identifies a reader for one-view-per-day dedupe without
// storing raw IP/UA: account id for logged-in readers; anonymous id +
// IP + UA for guests (anonymous id alone would be trivially rotated,
// IP alone would merge Bangladesh mobile-NAT users — §9.3).
func (s *Service) readerHash(p *auth.Principal, anonymousID, ip, ua string) string {
	if p != nil {
		return hmacHex(s.key, "reader:user:"+p.ID)
	}
	if anonymousID != "" {
		return hmacHex(s.key, "reader:anon:"+anonymousID+"|"+ip+"|"+ua)
	}
	return hmacHex(s.key, "reader:guest:"+ip+"|"+ua)
}

func (s *Service) ipHash(ip string) string {
	return hmacHex(s.key, "view-ip:"+ip)
}

// botUA reports crawler / preview / automation user agents (§9.3).
// Empty UA counts as bot: real browsers always send one.
var botMarkers = []string{
	"bot", "crawl", "spider", "slurp", "facebookexternalhit",
	"twitterbot", "whatsapp", "telegram", "linkedinbot", "preview",
	"headless", "curl", "wget", "python-requests", "go-http-client",
	"pingdom", "uptimerobot", "lighthouse", "semrush", "ahrefs",
	"mj12", "dotbot", "petalbot", "bytespider", "gptbot", "claudebot",
	"ccbot", "perplexity", "scrapy", "phantomjs", "selenium",
}

func botUA(ua string) bool {
	ua = strings.ToLower(strings.TrimSpace(ua))
	if ua == "" {
		return true
	}
	for _, m := range botMarkers {
		if strings.Contains(ua, m) {
			return true
		}
	}
	return false
}

// --- per-IP-hash rate limiter (in-memory, like auth's limiter) ---

// ipLimiter is a fixed-window counter keyed by hashed IP. The cap is
// generous because Bangladesh mobile NAT puts many real readers behind
// one IP (§9.3); it only stops ping flooding. Single backend instance
// in v1 — move to PostgreSQL/Redis if that changes.
type ipLimiter struct {
	mu      sync.Mutex
	entries map[string]*ipWindow
	now     func() time.Time
}

type ipWindow struct {
	count int
	start time.Time
}

const (
	viewPingLimit  = 600
	viewPingWindow = time.Minute
)

func newIPLimiter() *ipLimiter {
	return &ipLimiter{entries: make(map[string]*ipWindow), now: time.Now}
}

func (l *ipLimiter) allow(key string) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	now := l.now()
	if len(l.entries) > 10000 {
		for k, e := range l.entries {
			if now.Sub(e.start) > viewPingWindow {
				delete(l.entries, k)
			}
		}
	}
	e := l.entries[key]
	if e == nil || now.Sub(e.start) >= viewPingWindow {
		l.entries[key] = &ipWindow{count: 1, start: now}
		return true
	}
	e.count++
	return e.count <= viewPingLimit
}

// --- staff gate (same rule as admin package, §13) ---

func staffGate(role string, totpEnabled bool) (int, string) {
	if role != "moderator" && role != "admin" {
		return fiber.StatusForbidden, "forbidden"
	}
	if !totpEnabled {
		return fiber.StatusForbidden, "totp_setup_required"
	}
	return 0, ""
}

func (s *Service) requireStaff(c fiber.Ctx) error {
	p := auth.PrincipalFrom(c)
	if p == nil {
		return writeErr(c, fiber.StatusUnauthorized, "unauthorized", "Login required")
	}
	if status, code := staffGate(p.Role, p.TOTPEnabled); status != 0 {
		message := "Staff access required"
		if code == "totp_setup_required" {
			message = "Set up 2FA (TOTP) before using the admin panel"
		}
		return writeErr(c, status, code, message)
	}
	return c.Next()
}

func (s *Service) requireAdmin(c fiber.Ctx) error {
	p := auth.PrincipalFrom(c)
	if p == nil || p.Role != "admin" {
		return writeErr(c, fiber.StatusForbidden, "forbidden", "Admin access required")
	}
	return c.Next()
}

// auditTx appends an audit_log row inside tx (admin pattern). ip_hash
// stays null; raw IPs are never stored.
func auditTx(ctx context.Context, tx pgx.Tx, actorID, action, entityType, entityID string, metadata map[string]any) error {
	raw, err := json.Marshal(metadata)
	if err != nil {
		return err
	}
	_, err = tx.Exec(ctx, `
		insert into audit_log (actor_id, action, entity_type, entity_id, metadata)
		values ($1::uuid, $2, $3, $4, $5::jsonb)`,
		actorID, action, entityType, entityID, string(raw))
	return err
}

var errSkip = errors.New("skip")
