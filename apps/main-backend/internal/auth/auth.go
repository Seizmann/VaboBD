// Package auth implements VaboBD's custom authentication (REQUIREMENT.md §5):
// email/password + Google, opaque session cookies, TOTP 2FA. Supabase Auth is
// not used. Queries are hand-written pgx (sqlc binary not available in the
// authoring environment); schema is supabase/migrations/20261223000001.
package auth

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	"github.com/gofiber/fiber/v3"
	"github.com/gofiber/fiber/v3/middleware/requestid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/Seizmann/VaboBD/apps/main-backend/internal/config"
	"github.com/Seizmann/VaboBD/apps/main-backend/internal/email"
)

const (
	sessionCookie    = "vabobd_session"
	sessionLifetime  = 30 * 24 * time.Hour
	verifyLifetime   = 24 * time.Hour
	resetLifetime    = time.Hour
	usernameCooldown = 30 * 24 * time.Hour
)

// Service holds auth dependencies. One instance per process.
type Service struct {
	cfg      config.Config
	pool     *pgxpool.Pool
	limiter  *rateLimiter
	attempts *attemptLimiter
	now      func() time.Time
	http     *http.Client

	googleAuthURL  string
	googleTokenURL string
	googleJWKSURL  string
	turnstileURL   string

	jwksMu    sync.Mutex
	jwksCache map[string]*rsaPublicKey
	jwksAt    time.Time
}

func NewService(cfg config.Config, pool *pgxpool.Pool) *Service {
	return &Service{
		cfg: cfg, pool: pool, limiter: newRateLimiter(),
		attempts: newAttemptLimiter(), now: time.Now,
		http:           &http.Client{Timeout: 10 * time.Second},
		googleAuthURL:  "https://accounts.google.com/o/oauth2/v2/auth",
		googleTokenURL: "https://oauth2.googleapis.com/token",
		googleJWKSURL:  "https://www.googleapis.com/oauth2/v3/certs",
		turnstileURL:   "https://challenges.cloudflare.com/turnstile/v0/siteverify",
	}
}

// webOrigin is where browser-facing links/redirects go: the first configured
// allowed origin (main-web). Documented in docs/backend.md.
func (s *Service) webOrigin() string {
	if len(s.cfg.AllowedOrigins) > 0 {
		return s.cfg.AllowedOrigins[0]
	}
	return s.cfg.BaseURL
}

func (s *Service) secureCookies() bool {
	return strings.HasPrefix(s.cfg.BaseURL, "https://")
}

// Register mounts /api/v1/auth routes.
func (s *Service) Register(app *fiber.App) {
	g := app.Group("/api/v1/auth", s.csrfOriginCheck)
	g.Post("/signup", s.signup)
	g.Post("/login", s.login)
	g.Post("/logout", s.requireAuth, s.logout)
	g.Post("/logout-all", s.requireAuth, s.logoutAll)
	g.Get("/me", s.requireAuth, s.me)
	g.Get("/sessions", s.requireAuth, s.listSessions)
	g.Delete("/sessions/:id", s.requireAuth, s.deleteSession)
	g.Post("/verify-email", s.verifyEmail)
	g.Post("/resend-verification", s.requireAuth, s.resendVerification)
	g.Post("/forgot-password", s.forgotPassword)
	g.Post("/reset-password", s.resetPassword)
	g.Post("/set-password", s.requireAuth, s.setPassword)
	g.Patch("/username", s.requireAuth, s.changeUsername)
	g.Post("/totp/setup", s.requireAuth, s.totpSetup)
	g.Post("/totp/confirm", s.requireAuth, s.totpConfirm)
	g.Post("/totp/disable", s.requireAuth, s.totpDisable)
	g.Get("/google/start", s.googleStart)
	g.Get("/google/callback", s.googleCallback)
	g.Post("/google/complete", s.googleComplete)
	g.Delete("/google", s.requireAuth, s.googleUnlink)
}

// csrfOriginCheck rejects state-changing requests whose Origin header is
// present but not allowlisted. SameSite=Lax is the first line; this is second.
func (s *Service) csrfOriginCheck(c fiber.Ctx) error {
	switch c.Method() {
	case fiber.MethodPost, fiber.MethodPatch, fiber.MethodPut, fiber.MethodDelete:
		if origin := c.Get(fiber.HeaderOrigin); origin != "" {
			allowed := false
			for _, o := range s.cfg.AllowedOrigins {
				if origin == o {
					allowed = true
					break
				}
			}
			if !allowed {
				return writeErr(c, fiber.StatusForbidden, "csrf_origin_mismatch", "Origin not allowed")
			}
		}
	}
	return c.Next()
}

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

func bindJSON(c fiber.Ctx, v any) bool {
	if err := json.Unmarshal(c.Body(), v); err != nil {
		return false
	}
	return true
}

type user struct {
	ID              string
	Email           string
	PasswordHash    *string
	EmailVerifiedAt *time.Time
	Role            string
	Status          string
	TOTPSecretEnc   *string
	// TOTPLastUsedStep is the highest TOTP time-step ever accepted
	// (replay protection, migration 20261224000010); nil = none yet.
	TOTPLastUsedStep *int64
	Username         string
	DisplayName      string
	Bio              string
	AvatarMediaID    *string
	TrustLevel       string
	TrainerStatus    string
	// IsVerified is the staff-granted verified badge (REQUIREMENT §4.1),
	// a fourth axis beside role/trust/Trainer. Not email verification.
	IsVerified        bool
	UsernameChangedAt *time.Time
	IsOfficial        bool
	CreatedAt         time.Time
	// totpActive is computed by authenticate/OptionalAuth from the encrypted
	// secret's pending/active marker; a pending (unconfirmed) secret is not
	// enabled. Not a database column.
	totpActive bool
}

// Principal is the authenticated user as other packages (posts, moderation)
// need it. Exported view of the session user; no secrets.
type Principal struct {
	ID            string
	Email         string
	EmailVerified bool
	Role          string
	Status        string
	Username      string
	DisplayName   string
	TrustLevel    string
	TrainerStatus string
	IsVerified    bool
	IsOfficial    bool
	CreatedAt     time.Time
	// TOTPEnabled reports a confirmed (active) TOTP secret. Admin/moderator
	// routes gate on it (REQUIREMENT.md §5/§13: mandatory 2FA for staff);
	// a pending setup or an undecryptable secret counts as not enabled.
	TOTPEnabled bool
}

// RequireAuth is the session middleware for other packages' routes.
func (s *Service) RequireAuth(c fiber.Ctx) error { return s.requireAuth(c) }

// OptionalAuth loads the session user when a valid cookie is present and
// otherwise continues as guest (public reads with viewer flags, e.g.
// engagement state and profile is_following). Invalid/expired sessions and
// non-active accounts are treated as guest, never an error response.
func (s *Service) OptionalAuth(c fiber.Ctx) error {
	token := c.Cookies(sessionCookie)
	if token == "" {
		return c.Next()
	}
	ctx := c.Context()
	var userID string
	var expiresAt time.Time
	err := s.pool.QueryRow(ctx,
		`select user_id::text, expires_at from sessions
		 where token_hash = $1 and revoked_at is null`, tokenHash(token)).
		Scan(&userID, &expiresAt)
	if err != nil || s.now().After(expiresAt) {
		return c.Next()
	}
	u, err := s.userByID(ctx, userID)
	if err != nil || u.Status != "active" {
		return c.Next()
	}
	s.markTOTPActive(u)
	c.Locals(localsUser, u)
	return c.Next()
}

// markTOTPActive resolves the pending/active marker inside the encrypted
// TOTP secret onto the user struct. Decrypt failure leaves it false
// (fail closed for staff gating).
func (s *Service) markTOTPActive(u *user) {
	_, active, err := s.totpState(u)
	u.totpActive = err == nil && active
}

// TOTPEnabled reports whether an encrypted TOTP secret value (as stored in
// users.totp_secret_encrypted) is a confirmed, active secret. Other
// packages (admin user lists) use it instead of guessing from presence:
// a pending setup is present but not enabled.
func (s *Service) TOTPEnabled(encrypted *string) bool {
	_, active, err := s.totpState(&user{TOTPSecretEnc: encrypted})
	return err == nil && active
}

// CSRFOriginCheck is the Origin-check middleware for other packages' routes.
func (s *Service) CSRFOriginCheck(c fiber.Ctx) error { return s.csrfOriginCheck(c) }

// SetPrincipal installs a principal without a session. Internal API only
// (step 15): the caller must already have authenticated the request by
// other means (service token) and resolved the account from the database.
func SetPrincipal(c fiber.Ctx, p *Principal) {
	u := &user{
		ID: p.ID, Email: p.Email, Role: p.Role, Status: p.Status,
		Username: p.Username, DisplayName: p.DisplayName,
		TrustLevel: p.TrustLevel, TrainerStatus: p.TrainerStatus, IsVerified: p.IsVerified,
		IsOfficial: p.IsOfficial, CreatedAt: p.CreatedAt, totpActive: p.TOTPEnabled,
	}
	if p.EmailVerified {
		now := time.Now()
		u.EmailVerifiedAt = &now
	}
	c.Locals(localsUser, u)
}

// PrincipalFrom returns the authenticated principal set by RequireAuth.
func PrincipalFrom(c fiber.Ctx) *Principal {
	u := currentUser(c)
	if u == nil {
		return nil
	}
	return &Principal{
		ID: u.ID, Email: u.Email, EmailVerified: u.EmailVerifiedAt != nil,
		Role: u.Role, Status: u.Status, Username: u.Username,
		DisplayName: u.DisplayName, TrustLevel: u.TrustLevel,
		TrainerStatus: u.TrainerStatus, IsVerified: u.IsVerified, IsOfficial: u.IsOfficial,
		CreatedAt: u.CreatedAt, TOTPEnabled: u.totpActive,
	}
}

const userSelect = `select u.id::text, u.email, u.password_hash, u.email_verified_at,
	u.role, u.status, u.totp_secret_encrypted, u.totp_last_used_step,
	p.username, p.display_name, p.bio, p.avatar_media_id::text,
	p.trust_level, p.trainer_status, p.is_verified, p.username_changed_at,
	u.is_official, u.created_at
	from users u join profiles p on p.user_id = u.id `

func scanUser(row pgx.Row) (*user, error) {
	var u user
	err := row.Scan(&u.ID, &u.Email, &u.PasswordHash, &u.EmailVerifiedAt,
		&u.Role, &u.Status, &u.TOTPSecretEnc, &u.TOTPLastUsedStep,
		&u.Username, &u.DisplayName, &u.Bio, &u.AvatarMediaID,
		&u.TrustLevel, &u.TrainerStatus, &u.IsVerified, &u.UsernameChangedAt,
		&u.IsOfficial, &u.CreatedAt)
	if err != nil {
		return nil, err
	}
	return &u, nil
}

func (s *Service) userByEmail(ctx context.Context, email string) (*user, error) {
	return scanUser(s.pool.QueryRow(ctx, userSelect+`where lower(u.email) = $1`, email))
}

func (s *Service) userByID(ctx context.Context, id string) (*user, error) {
	return scanUser(s.pool.QueryRow(ctx, userSelect+`where u.id = $1::uuid`, id))
}

// totpState decodes the pending/active marker stored inside the encrypted
// secret ("pending:<secret>" / "active:<secret>").
func (s *Service) totpState(u *user) (secret string, active bool, err error) {
	if u.TOTPSecretEnc == nil {
		return "", false, nil
	}
	plain, err := decryptSecret(s.cfg.AuthEncryptionKey, *u.TOTPSecretEnc)
	if err != nil {
		return "", false, err
	}
	if strings.HasPrefix(plain, "active:") {
		return strings.TrimPrefix(plain, "active:"), true, nil
	}
	return strings.TrimPrefix(plain, "pending:"), false, nil
}

func (s *Service) storeTOTPSecret(ctx context.Context, userID, secret string, active bool) error {
	marker := "pending:"
	if active {
		marker = "active:"
	}
	enc, err := encryptSecret(s.cfg.AuthEncryptionKey, marker+secret)
	if err != nil {
		return err
	}
	if active {
		// Confirming keeps the step the confirm code just consumed, so
		// that code cannot be replayed at login.
		_, err = s.pool.Exec(ctx, `update users set totp_secret_encrypted = $1, updated_at = now() where id = $2::uuid`, enc, userID)
		return err
	}
	// A new pending secret starts with a clean replay slate: steps
	// consumed under a previous secret must not block confirmation.
	_, err = s.pool.Exec(ctx, `update users set totp_secret_encrypted = $1, totp_last_used_step = null, updated_at = now() where id = $2::uuid`, enc, userID)
	return err
}

// consumeTOTP verifies a code and atomically claims its time-step:
// the code is accepted only if its step is newer than every step
// accepted before for this user. A replayed code (same step, or an
// older skew-window step after a newer one was used) is rejected
// exactly like a wrong code. The conditional UPDATE is the race guard
// — two concurrent requests with the same code cannot both claim it.
func (s *Service) consumeTOTP(ctx context.Context, u *user, secret, code string) (bool, error) {
	step, ok := verifyTOTPStep(secret, code, s.now())
	if !ok {
		return false, nil
	}
	if u.TOTPLastUsedStep != nil && step <= *u.TOTPLastUsedStep {
		return false, nil
	}
	tag, err := s.pool.Exec(ctx, `
		update users set totp_last_used_step = $1, updated_at = now()
		where id = $2::uuid
		  and (totp_last_used_step is null or totp_last_used_step < $1)`,
		step, u.ID)
	if err != nil {
		return false, err
	}
	if tag.RowsAffected() == 0 {
		return false, nil // lost a concurrent claim: replay
	}
	u.TOTPLastUsedStep = &step
	return true, nil
}

// --- sessions ---

func (s *Service) setSessionCookie(c fiber.Ctx, token string, expires time.Time) {
	c.Cookie(&fiber.Cookie{
		Name: sessionCookie, Value: token, Path: "/",
		Domain: s.cfg.CookieDomain, Expires: expires,
		HTTPOnly: true, Secure: s.secureCookies(), SameSite: "Lax",
	})
}

func (s *Service) clearSessionCookie(c fiber.Ctx) {
	c.Cookie(&fiber.Cookie{
		Name: sessionCookie, Value: "", Path: "/",
		Domain: s.cfg.CookieDomain, Expires: time.Unix(0, 0),
		HTTPOnly: true, Secure: s.secureCookies(), SameSite: "Lax",
	})
}

// issueSession creates a session row and sets the cookie.
func (s *Service) issueSession(ctx context.Context, c fiber.Ctx, userID string) error {
	token, err := randomToken(32)
	if err != nil {
		return err
	}
	expires := s.now().Add(sessionLifetime)
	_, err = s.pool.Exec(ctx,
		`insert into sessions (user_id, token_hash, user_agent, ip_hash, expires_at)
		 values ($1::uuid, $2, $3, $4, $5)`,
		userID, tokenHash(token), truncate(c.Get(fiber.HeaderUserAgent), 512),
		hmacHex(s.cfg.AuthEncryptionKey, c.IP()), expires)
	if err != nil {
		return err
	}
	s.setSessionCookie(c, token, expires)
	return nil
}

func truncate(v string, n int) string {
	if len(v) > n {
		return v[:n]
	}
	return v
}

const (
	localsUser    = "auth_user"
	localsSession = "auth_session_id"
)

func (s *Service) requireAuth(c fiber.Ctx) error {
	if !s.authenticate(c) {
		return nil // rejection response already written
	}
	return c.Next()
}

// authenticate loads the session user or writes the rejection response.
// Suspended/banned/deleted users get 403 and their session is revoked.
func (s *Service) authenticate(c fiber.Ctx) bool {
	token := c.Cookies(sessionCookie)
	if token == "" {
		_ = writeErr(c, fiber.StatusUnauthorized, "unauthorized", "Login required")
		return false
	}
	ctx := c.Context()
	var sessionID, userID string
	var expiresAt time.Time
	err := s.pool.QueryRow(ctx,
		`select id::text, user_id::text, expires_at from sessions
		 where token_hash = $1 and revoked_at is null`, tokenHash(token)).
		Scan(&sessionID, &userID, &expiresAt)
	if errors.Is(err, pgx.ErrNoRows) {
		_ = writeErr(c, fiber.StatusUnauthorized, "unauthorized", "Login required")
		return false
	}
	if err != nil {
		_ = internalErr(c)
		return false
	}
	if s.now().After(expiresAt) {
		_ = writeErr(c, fiber.StatusUnauthorized, "session_expired", "Session expired")
		return false
	}
	u, err := s.userByID(ctx, userID)
	if err != nil {
		_ = internalErr(c)
		return false
	}
	if u.Status != "active" {
		_, _ = s.pool.Exec(ctx, `update sessions set revoked_at = now() where id = $1::uuid`, sessionID)
		s.clearSessionCookie(c)
		_ = writeErr(c, fiber.StatusForbidden, "account_not_active", "Account is not active")
		return false
	}
	// Rolling renewal: extend when less than half the lifetime remains.
	if time.Until(expiresAt) < sessionLifetime/2 {
		newExpiry := s.now().Add(sessionLifetime)
		if _, err := s.pool.Exec(ctx,
			`update sessions set expires_at = $1, last_seen_at = now() where id = $2::uuid`,
			newExpiry, sessionID); err == nil {
			s.setSessionCookie(c, token, newExpiry)
		}
	} else {
		_, _ = s.pool.Exec(ctx, `update sessions set last_seen_at = now() where id = $1::uuid`, sessionID)
	}
	s.markTOTPActive(u)
	c.Locals(localsUser, u)
	c.Locals(localsSession, sessionID)
	return true
}

func currentUser(c fiber.Ctx) *user {
	u, _ := c.Locals(localsUser).(*user)
	return u
}

// --- email tokens + outbox ---

// createAuthToken stores a hashed single-use token and queues the email.
// Runs inside tx when provided via the querier interface.
type querier interface {
	Exec(ctx context.Context, sql string, args ...any) (pgconn.CommandTag, error)
}

func (s *Service) queueAuthEmail(ctx context.Context, q querier, userID, email, tokenType, template, linkPath string, lifetime time.Duration) error {
	token, err := randomToken(32)
	if err != nil {
		return err
	}
	if _, err := q.Exec(ctx,
		`insert into auth_tokens (user_id, token_type, token_hash, expires_at)
		 values ($1::uuid, $2, $3, $4)`,
		userID, tokenType, tokenHash(token), s.now().Add(lifetime)); err != nil {
		return err
	}
	link := s.webOrigin() + linkPath + "?token=" + url.QueryEscape(token)
	payload, _ := json.Marshal(map[string]string{"token": token, "link": link})
	_, err = q.Exec(ctx,
		`insert into email_outbox (to_email, template, payload) values ($1, $2, $3::jsonb)`,
		email, template, string(payload))
	return err
}

// consumeAuthToken validates and burns a token, returning the user ID.
func (s *Service) consumeAuthToken(ctx context.Context, token, tokenType string) (string, error) {
	var id, userID string
	var expiresAt time.Time
	var usedAt *time.Time
	err := s.pool.QueryRow(ctx,
		`select id::text, user_id::text, expires_at, used_at from auth_tokens
		 where token_hash = $1 and token_type = $2`, tokenHash(token), tokenType).
		Scan(&id, &userID, &expiresAt, &usedAt)
	if err != nil {
		return "", err
	}
	if usedAt != nil || s.now().After(expiresAt) {
		return "", errTokenInvalid
	}
	tag, err := s.pool.Exec(ctx,
		`update auth_tokens set used_at = now() where id = $1::uuid and used_at is null`, id)
	if err != nil {
		return "", err
	}
	if tag.RowsAffected() == 0 {
		return "", errTokenInvalid
	}
	return userID, nil
}

var errTokenInvalid = errors.New("token invalid or expired")

func isUniqueViolation(err error, constraintPart string) bool {
	var pgErr *pgconn.PgError
	return errors.As(err, &pgErr) && pgErr.Code == "23505" &&
		strings.Contains(pgErr.ConstraintName, constraintPart)
}

// --- handlers: signup / login ---

type signupRequest struct {
	Email          string `json:"email"`
	Username       string `json:"username"`
	DisplayName    string `json:"display_name"`
	Password       string `json:"password"`
	TurnstileToken string `json:"turnstile_token"`
}

func (s *Service) signup(c fiber.Ctx) error {
	var req signupRequest
	if !bindJSON(c, &req) {
		return writeErr(c, fiber.StatusBadRequest, "bad_request", "Invalid JSON body")
	}
	req.Email = normalizeEmail(req.Email)
	req.Username = strings.ToLower(strings.TrimSpace(req.Username))
	if !validEmail(req.Email) {
		return writeErr(c, fiber.StatusBadRequest, "invalid_email", "Enter a valid email address")
	}
	if !validUsername(req.Username) {
		return writeErr(c, fiber.StatusBadRequest, "invalid_username", "Username must be 3-32 chars: lowercase letters, digits, underscore, starting with a letter")
	}
	if !validPassword(req.Password) {
		return writeErr(c, fiber.StatusBadRequest, "invalid_password", "Password must be 8-128 characters")
	}
	// Attempt caps before the expensive captcha/password hashing:
	// per IP (generous, shared NAT) and per IP+email.
	if !s.attempts.allow("signup-ip:"+c.IP(), signupAttemptsPerIPPerHour, time.Hour) ||
		!s.attempts.allow("signup:"+c.IP()+":"+req.Email, signupAttemptsPerIPEmailPerHour, time.Hour) {
		return writeErr(c, fiber.StatusTooManyRequests, "rate_limited", "Too many attempts; try again later")
	}
	if s.cfg.TurnstileSecretKey != "" {
		if err := s.verifyTurnstile(c.Context(), req.TurnstileToken, c.IP()); err != nil {
			return writeErr(c, fiber.StatusBadRequest, "turnstile_failed", "Captcha verification failed")
		}
	}
	hash, err := HashPassword(req.Password)
	if err != nil {
		return internalErr(c)
	}
	ctx := c.Context()
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return internalErr(c)
	}
	defer func() { _ = tx.Rollback(ctx) }()

	var userID string
	err = tx.QueryRow(ctx,
		`insert into users (email, password_hash) values ($1, $2) returning id::text`,
		req.Email, hash).Scan(&userID)
	if isUniqueViolation(err, "email") {
		return writeErr(c, fiber.StatusConflict, "email_taken", "An account with this email already exists")
	}
	if err != nil {
		return internalErr(c)
	}
	displayName := strings.TrimSpace(req.DisplayName)
	if displayName == "" {
		displayName = req.Username
	}
	if _, err := tx.Exec(ctx,
		`insert into profiles (user_id, username, display_name) values ($1::uuid, $2, $3)`,
		userID, req.Username, truncate(displayName, 80)); err != nil {
		if isUniqueViolation(err, "username") {
			return writeErr(c, fiber.StatusConflict, "username_taken", "This username is taken")
		}
		return internalErr(c)
	}
	if err := s.queueAuthEmail(ctx, tx, userID, req.Email, "email_verification",
		"email_verification", "/verify-email", verifyLifetime); err != nil {
		return internalErr(c)
	}
	if err := tx.Commit(ctx); err != nil {
		return internalErr(c)
	}
	if err := s.issueSession(ctx, c, userID); err != nil {
		return internalErr(c)
	}
	u, err := s.userByID(ctx, userID)
	if err != nil {
		return internalErr(c)
	}
	return c.Status(fiber.StatusCreated).JSON(s.meResponse(u))
}

func (s *Service) verifyTurnstile(ctx context.Context, token, ip string) error {
	if token == "" {
		return errors.New("missing turnstile token")
	}
	form := url.Values{
		"secret":   {s.cfg.TurnstileSecretKey},
		"response": {token},
		"remoteip": {ip},
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, s.turnstileURL,
		strings.NewReader(form.Encode()))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	resp, err := s.http.Do(req)
	if err != nil {
		return err
	}
	defer func() { _ = resp.Body.Close() }()
	var out struct {
		Success bool `json:"success"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&out); err != nil || !out.Success {
		return errors.New("turnstile rejected")
	}
	return nil
}

type loginRequest struct {
	Email    string `json:"email"`
	Password string `json:"password"`
	TOTPCode string `json:"totp_code"`
}

func (s *Service) login(c fiber.Ctx) error {
	var req loginRequest
	if !bindJSON(c, &req) {
		return writeErr(c, fiber.StatusBadRequest, "bad_request", "Invalid JSON body")
	}
	req.Email = normalizeEmail(req.Email)
	ipKey := "login-ip:" + c.IP()
	emailKey := "login:" + c.IP() + ":" + req.Email
	if s.limiter.locked(ipKey) || s.limiter.locked(emailKey) {
		return writeErr(c, fiber.StatusTooManyRequests, "rate_limited", "Too many attempts; try again later")
	}
	ctx := c.Context()
	u, err := s.userByEmail(ctx, req.Email)
	if errors.Is(err, pgx.ErrNoRows) {
		VerifyPassword(req.Password, dummyHash) // blunt timing
		s.limiter.fail(ipKey)
		s.limiter.fail(emailKey)
		return writeErr(c, fiber.StatusUnauthorized, "invalid_credentials", "Email or password is incorrect")
	}
	if err != nil {
		return internalErr(c)
	}
	stored := dummyHash
	if u.PasswordHash != nil {
		stored = *u.PasswordHash
	}
	if u.PasswordHash == nil || !VerifyPassword(req.Password, stored) {
		s.limiter.fail(ipKey)
		s.limiter.fail(emailKey)
		return writeErr(c, fiber.StatusUnauthorized, "invalid_credentials", "Email or password is incorrect")
	}
	if u.Status != "active" {
		return writeErr(c, fiber.StatusForbidden, "account_not_active", "Account is not active")
	}
	secret, totpActive, err := s.totpState(u)
	if err != nil {
		return internalErr(c)
	}
	if totpActive {
		if strings.TrimSpace(req.TOTPCode) == "" {
			return writeErr(c, fiber.StatusUnauthorized, "totp_required", "Enter your 2FA code")
		}
		accepted, err := s.consumeTOTP(ctx, u, secret, req.TOTPCode)
		if err != nil {
			return internalErr(c)
		}
		if !accepted {
			s.limiter.fail(ipKey)
			s.limiter.fail(emailKey)
			return writeErr(c, fiber.StatusUnauthorized, "totp_invalid", "2FA code is incorrect")
		}
	}
	s.limiter.succeed(emailKey)
	_, _ = s.pool.Exec(ctx, `update users set last_login_at = now(), updated_at = now() where id = $1::uuid`, u.ID)
	if err := s.issueSession(ctx, c, u.ID); err != nil {
		return internalErr(c)
	}
	return c.JSON(s.meResponse(u))
}

// --- handlers: session management ---

type meResp struct {
	ID                string  `json:"id"`
	Email             string  `json:"email"`
	Username          string  `json:"username"`
	DisplayName       string  `json:"display_name"`
	Bio               string  `json:"bio"`
	AvatarMediaID     *string `json:"avatar_media_id"`
	Role              string  `json:"role"`
	TrustLevel        string  `json:"trust_level"`
	TrainerStatus     string  `json:"trainer_status"`
	IsVerified        bool    `json:"is_verified"`
	EmailVerified     bool    `json:"email_verified"`
	HasPassword       bool    `json:"has_password"`
	TOTPEnabled       bool    `json:"totp_enabled"`
	TOTPSetupRequired bool    `json:"totp_setup_required"`
}

func (s *Service) meResponse(u *user) meResp {
	_, totpActive, _ := s.totpState(u)
	return meResp{
		ID: u.ID, Email: u.Email, Username: u.Username, DisplayName: u.DisplayName,
		Bio: u.Bio, AvatarMediaID: u.AvatarMediaID,
		Role: u.Role, TrustLevel: u.TrustLevel, TrainerStatus: u.TrainerStatus,
		IsVerified:    u.IsVerified,
		EmailVerified: u.EmailVerifiedAt != nil, HasPassword: u.PasswordHash != nil,
		TOTPEnabled:       totpActive,
		TOTPSetupRequired: (u.Role == "admin" || u.Role == "moderator") && !totpActive,
	}
}

func (s *Service) me(c fiber.Ctx) error {
	return c.JSON(s.meResponse(currentUser(c)))
}

func (s *Service) logout(c fiber.Ctx) error {
	sessionID, _ := c.Locals(localsSession).(string)
	_, _ = s.pool.Exec(c.Context(),
		`update sessions set revoked_at = now() where id = $1::uuid`, sessionID)
	s.clearSessionCookie(c)
	return c.JSON(fiber.Map{"status": "ok"})
}

func (s *Service) logoutAll(c fiber.Ctx) error {
	u := currentUser(c)
	_, _ = s.pool.Exec(c.Context(),
		`update sessions set revoked_at = now() where user_id = $1::uuid and revoked_at is null`, u.ID)
	s.clearSessionCookie(c)
	return c.JSON(fiber.Map{"status": "ok"})
}

func (s *Service) listSessions(c fiber.Ctx) error {
	u := currentUser(c)
	currentID, _ := c.Locals(localsSession).(string)
	rows, err := s.pool.Query(c.Context(),
		`select id::text, user_agent, created_at, last_seen_at, expires_at
		 from sessions where user_id = $1::uuid and revoked_at is null and expires_at > now()
		 order by last_seen_at desc`, u.ID)
	if err != nil {
		return internalErr(c)
	}
	defer rows.Close()
	type sessionResp struct {
		ID         string    `json:"id"`
		UserAgent  string    `json:"user_agent"`
		CreatedAt  time.Time `json:"created_at"`
		LastSeenAt time.Time `json:"last_seen_at"`
		ExpiresAt  time.Time `json:"expires_at"`
		Current    bool      `json:"current"`
	}
	out := []sessionResp{}
	for rows.Next() {
		var r sessionResp
		if err := rows.Scan(&r.ID, &r.UserAgent, &r.CreatedAt, &r.LastSeenAt, &r.ExpiresAt); err != nil {
			return internalErr(c)
		}
		r.Current = r.ID == currentID
		out = append(out, r)
	}
	return c.JSON(fiber.Map{"sessions": out})
}

func (s *Service) deleteSession(c fiber.Ctx) error {
	u := currentUser(c)
	tag, err := s.pool.Exec(c.Context(),
		`update sessions set revoked_at = now()
		 where id = $1::uuid and user_id = $2::uuid and revoked_at is null`,
		c.Params("id"), u.ID)
	if err != nil {
		// Malformed UUID etc. — treat as not found, never leak internals.
		return writeErr(c, fiber.StatusNotFound, "not_found", "Session not found")
	}
	if tag.RowsAffected() == 0 {
		return writeErr(c, fiber.StatusNotFound, "not_found", "Session not found")
	}
	if c.Params("id") == c.Locals(localsSession) {
		s.clearSessionCookie(c)
	}
	return c.JSON(fiber.Map{"status": "ok"})
}

// --- handlers: email verification / password reset ---

func (s *Service) verifyEmail(c fiber.Ctx) error {
	var req struct {
		Token string `json:"token"`
	}
	if !bindJSON(c, &req) || req.Token == "" {
		return writeErr(c, fiber.StatusBadRequest, "bad_request", "Token required")
	}
	userID, err := s.consumeAuthToken(c.Context(), req.Token, "email_verification")
	if err != nil {
		return writeErr(c, fiber.StatusBadRequest, "token_invalid", "Verification link is invalid or expired")
	}
	if _, err := s.pool.Exec(c.Context(),
		`update users set email_verified_at = coalesce(email_verified_at, now()), updated_at = now()
		 where id = $1::uuid`, userID); err != nil {
		return internalErr(c)
	}
	return c.JSON(fiber.Map{"status": "ok"})
}

// resendVerification requires auth (chosen over public {email} to avoid
// enumeration and mail-bombing arbitrary addresses).
func (s *Service) resendVerification(c fiber.Ctx) error {
	u := currentUser(c)
	if u.EmailVerifiedAt != nil {
		return c.JSON(fiber.Map{"status": "ok"})
	}
	key := "resend:" + u.ID
	if s.limiter.locked(key) {
		return writeErr(c, fiber.StatusTooManyRequests, "rate_limited", "Too many attempts; try again later")
	}
	if !s.attempts.allow("resend-ip:"+c.IP(), resendAttemptsPerIPPerHour, time.Hour) ||
		!s.attempts.allow("resend-user:"+u.ID, resendAttemptsPerUserPerHour, time.Hour) {
		return writeErr(c, fiber.StatusTooManyRequests, "rate_limited", "Too many attempts; try again later")
	}
	s.limiter.fail(key) // counts attempts; locks after 5
	if err := s.queueAuthEmail(c.Context(), s.pool, u.ID, u.Email, "email_verification",
		"email_verification", "/verify-email", verifyLifetime); err != nil {
		return internalErr(c)
	}
	return c.JSON(fiber.Map{"status": "ok"})
}

func (s *Service) forgotPassword(c fiber.Ctx) error {
	var req struct {
		Email string `json:"email"`
	}
	_ = bindJSON(c, &req)
	email := normalizeEmail(req.Email)
	key := "forgot:" + c.IP() + ":" + email
	// Attempt caps: per IP stops reset-mail spraying across addresses;
	// per email (across IPs) stops mail-bombing one victim. Over-cap
	// requests still get the generic response below — silently, so the
	// endpoint never reveals whether an account exists.
	withinCaps := s.attempts.allow("forgot-ip:"+c.IP(), forgotAttemptsPerIPPerHour, time.Hour) &&
		s.attempts.allow("forgot-email:"+email, forgotAttemptsPerEmailPerHour, time.Hour)
	if withinCaps && !s.limiter.locked(key) && validEmail(email) {
		s.limiter.fail(key)
		if u, err := s.userByEmail(c.Context(), email); err == nil && u.Status == "active" {
			_ = s.queueAuthEmail(c.Context(), s.pool, u.ID, u.Email, "password_reset",
				"password_reset", "/reset-password", resetLifetime)
		}
	}
	// Always generic: never reveal whether the account exists.
	return c.JSON(fiber.Map{"status": "ok"})
}

func (s *Service) resetPassword(c fiber.Ctx) error {
	var req struct {
		Token    string `json:"token"`
		Password string `json:"password"`
	}
	if !bindJSON(c, &req) || req.Token == "" {
		return writeErr(c, fiber.StatusBadRequest, "bad_request", "Token required")
	}
	if !validPassword(req.Password) {
		return writeErr(c, fiber.StatusBadRequest, "invalid_password", "Password must be 8-128 characters")
	}
	userID, err := s.consumeAuthToken(c.Context(), req.Token, "password_reset")
	if err != nil {
		return writeErr(c, fiber.StatusBadRequest, "token_invalid", "Reset link is invalid or expired")
	}
	hash, err := HashPassword(req.Password)
	if err != nil {
		return internalErr(c)
	}
	ctx := c.Context()
	if _, err := s.pool.Exec(ctx,
		`update users set password_hash = $1, updated_at = now() where id = $2::uuid`,
		hash, userID); err != nil {
		return internalErr(c)
	}
	// Password reset revokes every session.
	_, _ = s.pool.Exec(ctx,
		`update sessions set revoked_at = now() where user_id = $1::uuid and revoked_at is null`, userID)
	email.Enqueue(ctx, s.pool, userID, "security_alert", map[string]any{"event": "password_changed"})
	return c.JSON(fiber.Map{"status": "ok"})
}

func (s *Service) setPassword(c fiber.Ctx) error {
	u := currentUser(c)
	var req struct {
		Password        string `json:"password"`
		CurrentPassword string `json:"current_password"`
	}
	if !bindJSON(c, &req) {
		return writeErr(c, fiber.StatusBadRequest, "bad_request", "Invalid JSON body")
	}
	if !validPassword(req.Password) {
		return writeErr(c, fiber.StatusBadRequest, "invalid_password", "Password must be 8-128 characters")
	}
	if u.PasswordHash != nil && !VerifyPassword(req.CurrentPassword, *u.PasswordHash) {
		return writeErr(c, fiber.StatusUnauthorized, "invalid_credentials", "Current password is incorrect")
	}
	hash, err := HashPassword(req.Password)
	if err != nil {
		return internalErr(c)
	}
	if _, err := s.pool.Exec(c.Context(),
		`update users set password_hash = $1, updated_at = now() where id = $2::uuid`,
		hash, u.ID); err != nil {
		return internalErr(c)
	}
	if u.PasswordHash != nil { // change, not first set (Google-only account)
		email.Enqueue(c.Context(), s.pool, u.ID, "security_alert", map[string]any{"event": "password_changed"})
	}
	return c.JSON(fiber.Map{"status": "ok"})
}

func (s *Service) changeUsername(c fiber.Ctx) error {
	u := currentUser(c)
	var req struct {
		Username string `json:"username"`
	}
	if !bindJSON(c, &req) {
		return writeErr(c, fiber.StatusBadRequest, "bad_request", "Invalid JSON body")
	}
	req.Username = strings.ToLower(strings.TrimSpace(req.Username))
	if !validUsername(req.Username) {
		return writeErr(c, fiber.StatusBadRequest, "invalid_username", "Username must be 3-32 chars: lowercase letters, digits, underscore, starting with a letter")
	}
	if req.Username == u.Username {
		return c.JSON(s.meResponse(u))
	}
	if u.UsernameChangedAt != nil && s.now().Sub(*u.UsernameChangedAt) < usernameCooldown {
		return writeErr(c, fiber.StatusConflict, "username_cooldown",
			fmt.Sprintf("Username can be changed again after %s",
				u.UsernameChangedAt.Add(usernameCooldown).Format("2006-01-02")))
	}
	if _, err := s.pool.Exec(c.Context(),
		`update profiles set username = $1, username_changed_at = now(), updated_at = now()
		 where user_id = $2::uuid`, req.Username, u.ID); err != nil {
		if isUniqueViolation(err, "username") {
			return writeErr(c, fiber.StatusConflict, "username_taken", "This username is taken")
		}
		return internalErr(c)
	}
	u.Username = req.Username
	return c.JSON(s.meResponse(u))
}

// --- handlers: TOTP ---

func (s *Service) totpSetup(c fiber.Ctx) error {
	u := currentUser(c)
	if _, active, err := s.totpState(u); err != nil {
		return internalErr(c)
	} else if active {
		return writeErr(c, fiber.StatusConflict, "totp_already_enabled", "2FA is already enabled")
	}
	secret, err := newTOTPSecret()
	if err != nil {
		return internalErr(c)
	}
	if err := s.storeTOTPSecret(c.Context(), u.ID, secret, false); err != nil {
		return internalErr(c)
	}
	otpauth := fmt.Sprintf("otpauth://totp/VaboBD:%s?secret=%s&issuer=VaboBD&digits=6&period=30",
		url.QueryEscape(u.Email), secret)
	return c.JSON(fiber.Map{"secret": secret, "otpauth_url": otpauth})
}

func (s *Service) totpConfirm(c fiber.Ctx) error {
	u := currentUser(c)
	var req struct {
		Code string `json:"code"`
	}
	if !bindJSON(c, &req) {
		return writeErr(c, fiber.StatusBadRequest, "bad_request", "Invalid JSON body")
	}
	secret, active, err := s.totpState(u)
	if err != nil {
		return internalErr(c)
	}
	if secret == "" {
		return writeErr(c, fiber.StatusBadRequest, "totp_not_setup", "Start TOTP setup first")
	}
	if active {
		return c.JSON(fiber.Map{"status": "ok"})
	}
	// Consume the step so the confirm code cannot be replayed at login.
	accepted, err := s.consumeTOTP(c.Context(), u, secret, req.Code)
	if err != nil {
		return internalErr(c)
	}
	if !accepted {
		return writeErr(c, fiber.StatusUnauthorized, "totp_invalid", "2FA code is incorrect")
	}
	if err := s.storeTOTPSecret(c.Context(), u.ID, secret, true); err != nil {
		return internalErr(c)
	}
	return c.JSON(fiber.Map{"status": "ok"})
}

func (s *Service) totpDisable(c fiber.Ctx) error {
	u := currentUser(c)
	if u.Role == "admin" || u.Role == "moderator" {
		return writeErr(c, fiber.StatusForbidden, "totp_mandatory", "2FA is mandatory for admin and moderator accounts")
	}
	var req struct {
		Password string `json:"password"`
		Code     string `json:"code"`
	}
	if !bindJSON(c, &req) {
		return writeErr(c, fiber.StatusBadRequest, "bad_request", "Invalid JSON body")
	}
	if u.PasswordHash == nil || !VerifyPassword(req.Password, *u.PasswordHash) {
		return writeErr(c, fiber.StatusUnauthorized, "invalid_credentials", "Password is incorrect")
	}
	secret, active, err := s.totpState(u)
	if err != nil {
		return internalErr(c)
	}
	if !active {
		return c.JSON(fiber.Map{"status": "ok"})
	}
	// A code already spent at login cannot also disable 2FA.
	accepted, err := s.consumeTOTP(c.Context(), u, secret, req.Code)
	if err != nil {
		return internalErr(c)
	}
	if !accepted {
		return writeErr(c, fiber.StatusUnauthorized, "totp_invalid", "2FA code is incorrect")
	}
	if _, err := s.pool.Exec(c.Context(),
		`update users set totp_secret_encrypted = null, totp_last_used_step = null, updated_at = now() where id = $1::uuid`,
		u.ID); err != nil {
		return internalErr(c)
	}
	return c.JSON(fiber.Map{"status": "ok"})
}
