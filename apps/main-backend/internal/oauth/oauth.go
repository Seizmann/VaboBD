// Package oauth is the OAuth 2.1 authorization server for the VaboBD MCP
// server (REQUIREMENT §12), GitHub-style: clients discover it from the MCP
// protected-resource metadata, register dynamically (RFC 7591), and send
// the user to /oauth/authorize. Login and consent happen on vabobd.top
// with the normal session cookie; only admin accounts may approve, since
// MCP write access publishes as the official AI account. PKCE S256 is
// mandatory. Codes, tokens and client secrets are stored hash-only.
package oauth

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"net"
	"net/url"
	"strings"
	"sync"
	"time"

	"github.com/gofiber/fiber/v3"
	"github.com/gofiber/fiber/v3/middleware/requestid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/Seizmann/VaboBD/apps/main-backend/internal/auth"
)

const (
	ScopeRead  = "mcp:read"
	ScopeWrite = "mcp:write"

	codeTTL    = 10 * time.Minute
	requestTTL = 10 * time.Minute
	accessTTL  = time.Hour
	refreshTTL = 30 * 24 * time.Hour
)

var supportedScopes = map[string]bool{ScopeRead: true, ScopeWrite: true}

type Service struct {
	pool          *pgxpool.Pool
	auth          *auth.Service
	issuer        string // https://api.vabobd.top
	webOrigin     string // https://vabobd.top
	internalToken string
	now           func() time.Time

	mu      sync.Mutex
	regHits map[string][]time.Time
}

func NewService(pool *pgxpool.Pool, authSvc *auth.Service, issuer, webOrigin, internalToken string) *Service {
	return &Service{
		pool: pool, auth: authSvc,
		issuer: strings.TrimRight(issuer, "/"), webOrigin: strings.TrimRight(webOrigin, "/"),
		internalToken: internalToken, now: time.Now,
		regHits: map[string][]time.Time{},
	}
}

func (s *Service) Register(app *fiber.App) {
	app.Get("/.well-known/oauth-authorization-server", s.discovery)
	app.Post("/oauth/register", s.register)
	app.Get("/oauth/authorize", s.auth.OptionalAuth, s.authorize)
	app.Post("/oauth/token", s.token)
	app.Post("/oauth/revoke", s.revoke)

	consent := app.Group("/api/v1/oauth", s.auth.RequireAuth, s.auth.CSRFOriginCheck)
	consent.Get("/requests/:id", s.getRequest)
	consent.Post("/requests/:id/approve", s.approve)
	consent.Post("/requests/:id/deny", s.deny)

	app.Post("/api/v1/internal/oauth/validate", s.validateInternal)
}

func writeErr(c fiber.Ctx, status int, code, message string) error {
	return c.Status(status).JSON(fiber.Map{"error": fiber.Map{
		"code": code, "message": message, "request_id": requestid.FromContext(c),
	}})
}

// oauthErr writes an RFC 6749 error body (flat, not the app envelope):
// OAuth clients parse {error, error_description}.
func oauthErr(c fiber.Ctx, status int, code, desc string) error {
	return c.Status(status).JSON(fiber.Map{"error": code, "error_description": desc})
}

func internalErr(c fiber.Ctx) error {
	return oauthErr(c, fiber.StatusInternalServerError, "server_error", "Internal server error")
}

func randomToken() string {
	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		panic(err)
	}
	return base64.RawURLEncoding.EncodeToString(b)
}

func hashToken(t string) string {
	sum := sha256.Sum256([]byte(t))
	return hex.EncodeToString(sum[:])
}

func parseScopes(raw string) ([]string, bool) {
	if strings.TrimSpace(raw) == "" {
		return []string{ScopeRead}, true
	}
	seen := map[string]bool{}
	var out []string
	for _, sc := range strings.Fields(raw) {
		if !supportedScopes[sc] {
			return nil, false
		}
		if !seen[sc] {
			seen[sc] = true
			out = append(out, sc)
		}
	}
	// Write implies read.
	if seen[ScopeWrite] && !seen[ScopeRead] {
		out = append([]string{ScopeRead}, out...)
	}
	return out, true
}

// validRedirectURI: https anywhere, http only for loopback (RFC 8252).
// No fragments, no userinfo.
func validRedirectURI(raw string) bool {
	u, err := url.Parse(raw)
	if err != nil || u.Host == "" || u.Fragment != "" || u.User != nil {
		return false
	}
	if u.Scheme == "https" {
		return true
	}
	if u.Scheme == "http" {
		host := u.Hostname()
		if host == "localhost" {
			return true
		}
		ip := net.ParseIP(host)
		return ip != nil && ip.IsLoopback()
	}
	return false
}

func (s *Service) discovery(c fiber.Ctx) error {
	return c.JSON(fiber.Map{
		"issuer":                                s.issuer,
		"authorization_endpoint":                s.issuer + "/oauth/authorize",
		"token_endpoint":                        s.issuer + "/oauth/token",
		"registration_endpoint":                 s.issuer + "/oauth/register",
		"revocation_endpoint":                   s.issuer + "/oauth/revoke",
		"scopes_supported":                      []string{ScopeRead, ScopeWrite},
		"response_types_supported":              []string{"code"},
		"grant_types_supported":                 []string{"authorization_code", "refresh_token"},
		"code_challenge_methods_supported":      []string{"S256"},
		"token_endpoint_auth_methods_supported": []string{"none", "client_secret_post"},
	})
}

type registerInput struct {
	ClientName              string   `json:"client_name"`
	RedirectURIs            []string `json:"redirect_uris"`
	GrantTypes              []string `json:"grant_types"`
	TokenEndpointAuthMethod string   `json:"token_endpoint_auth_method"`
	Scope                   string   `json:"scope"`
}

func (s *Service) registerAllowed(ip string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	now := s.now()
	cutoff := now.Add(-time.Hour)
	hits := s.regHits[ip][:0]
	for _, t := range s.regHits[ip] {
		if t.After(cutoff) {
			hits = append(hits, t)
		}
	}
	if len(hits) >= 10 {
		s.regHits[ip] = hits
		return false
	}
	s.regHits[ip] = append(hits, now)
	return true
}

func (s *Service) register(c fiber.Ctx) error {
	if !s.registerAllowed(c.IP()) {
		return oauthErr(c, fiber.StatusTooManyRequests, "rate_limited",
			"Too many client registrations, try again later")
	}
	var in registerInput
	if err := json.Unmarshal(c.Body(), &in); err != nil {
		return oauthErr(c, fiber.StatusBadRequest, "invalid_client_metadata", "Invalid JSON body")
	}
	if len(in.RedirectURIs) == 0 || len(in.RedirectURIs) > 10 {
		return oauthErr(c, fiber.StatusBadRequest, "invalid_redirect_uri",
			"redirect_uris must contain 1-10 URIs")
	}
	for _, uri := range in.RedirectURIs {
		if !validRedirectURI(uri) {
			return oauthErr(c, fiber.StatusBadRequest, "invalid_redirect_uri",
				"Redirect URIs must be https (http only for localhost) without fragments")
		}
	}
	method := in.TokenEndpointAuthMethod
	if method == "" {
		method = "none"
	}
	if method != "none" && method != "client_secret_post" {
		return oauthErr(c, fiber.StatusBadRequest, "invalid_client_metadata",
			"token_endpoint_auth_method must be none or client_secret_post")
	}
	for _, g := range in.GrantTypes {
		if g != "authorization_code" && g != "refresh_token" {
			return oauthErr(c, fiber.StatusBadRequest, "invalid_client_metadata",
				"Only authorization_code and refresh_token grants are supported")
		}
	}
	name := strings.TrimSpace(in.ClientName)
	if len([]rune(name)) > 120 {
		name = string([]rune(name)[:120])
	}
	if name == "" {
		name = "MCP client"
	}
	clientID := "vabobd_" + randomToken()[:24]
	var secret, secretHash any
	if method == "client_secret_post" {
		secret = randomToken()
		secretHash = hashToken(secret.(string))
	}
	_, err := s.pool.Exec(c.Context(), `
		insert into oauth_clients (client_id, secret_hash, name, redirect_uris,
		  grant_types, token_endpoint_auth_method)
		values ($1, $2, $3, $4, array['authorization_code','refresh_token'], $5)`,
		clientID, secretHash, name, in.RedirectURIs, method)
	if err != nil {
		return internalErr(c)
	}
	resp := fiber.Map{
		"client_id":                  clientID,
		"client_name":                name,
		"redirect_uris":              in.RedirectURIs,
		"grant_types":                []string{"authorization_code", "refresh_token"},
		"response_types":             []string{"code"},
		"token_endpoint_auth_method": method,
		"scope":                      ScopeRead + " " + ScopeWrite,
	}
	if secret != nil {
		resp["client_secret"] = secret
		resp["client_secret_expires_at"] = 0
	}
	return c.Status(fiber.StatusCreated).JSON(resp)
}

type client struct {
	ID           string
	SecretHash   *string
	Name         string
	RedirectURIs []string
	AuthMethod   string
}

func (s *Service) loadClient(ctx context.Context, id string) (*client, error) {
	var cl client
	err := s.pool.QueryRow(ctx, `
		select client_id, secret_hash, name, redirect_uris, token_endpoint_auth_method
		from oauth_clients where client_id = $1`, id).
		Scan(&cl.ID, &cl.SecretHash, &cl.Name, &cl.RedirectURIs, &cl.AuthMethod)
	if err != nil {
		return nil, err
	}
	return &cl, nil
}

func redirectWithError(c fiber.Ctx, redirectURI, code, state string) error {
	u, err := url.Parse(redirectURI)
	if err != nil {
		return oauthErr(c, fiber.StatusBadRequest, "invalid_request", "Invalid redirect_uri")
	}
	q := u.Query()
	q.Set("error", code)
	if state != "" {
		q.Set("state", state)
	}
	u.RawQuery = q.Encode()
	return c.Redirect().Status(fiber.StatusFound).To(u.String())
}

// authorize validates the request, then either sends the user to login
// (no session) or to the consent page on vabobd.top. Client/redirect
// errors are shown directly, never redirected to an unvalidated URI.
func (s *Service) authorize(c fiber.Ctx) error {
	ctx := c.Context()
	clientID := c.Query("client_id")
	redirectURI := c.Query("redirect_uri")
	state := c.Query("state")
	cl, err := s.loadClient(ctx, clientID)
	if errors.Is(err, pgx.ErrNoRows) {
		return oauthErr(c, fiber.StatusBadRequest, "invalid_client", "Unknown client_id")
	} else if err != nil {
		return internalErr(c)
	}
	allowed := false
	for _, uri := range cl.RedirectURIs {
		if uri == redirectURI {
			allowed = true
			break
		}
	}
	if !allowed {
		return oauthErr(c, fiber.StatusBadRequest, "invalid_request",
			"redirect_uri does not match the registered URIs")
	}
	if c.Query("response_type") != "code" {
		return redirectWithError(c, redirectURI, "unsupported_response_type", state)
	}
	challenge := c.Query("code_challenge")
	if challenge == "" || c.Query("code_challenge_method") != "S256" {
		return redirectWithError(c, redirectURI, "invalid_request", state)
	}
	scopes, ok := parseScopes(c.Query("scope"))
	if !ok {
		return redirectWithError(c, redirectURI, "invalid_scope", state)
	}

	principal := auth.PrincipalFrom(c)
	if principal == nil {
		// GitHub-style: login on the main web first, then come back here.
		self := s.issuer + "/oauth/authorize?" + string(c.Request().URI().QueryString())
		login := s.webOrigin + "/login?next=" + url.QueryEscape(self)
		return c.Redirect().Status(fiber.StatusFound).To(login)
	}
	var requestID string
	err = s.pool.QueryRow(ctx, `
		insert into oauth_authorization_requests
		  (client_id, user_id, redirect_uri, scopes, code_challenge, state, expires_at)
		values ($1, $2::uuid, $3, $4, $5, $6, $7) returning id::text`,
		cl.ID, principal.ID, redirectURI, strings.Join(scopes, " "), challenge,
		state, s.now().Add(requestTTL)).Scan(&requestID)
	if err != nil {
		return internalErr(c)
	}
	consent := s.webOrigin + "/oauth/consent?request_id=" + url.QueryEscape(requestID)
	return c.Redirect().Status(fiber.StatusFound).To(consent)
}

type authRequest struct {
	ID            string
	ClientID      string
	ClientName    string
	UserID        string
	RedirectURI   string
	Scopes        string
	CodeChallenge string
	State         string
	Status        string
	ExpiresAt     time.Time
}

func (s *Service) loadRequest(ctx context.Context, id string) (*authRequest, error) {
	var r authRequest
	err := s.pool.QueryRow(ctx, `
		select r.id::text, r.client_id, cl.name, r.user_id::text, r.redirect_uri,
		       r.scopes, r.code_challenge, r.state, r.status, r.expires_at
		from oauth_authorization_requests r
		join oauth_clients cl on cl.client_id = r.client_id
		where r.id = $1::uuid`, id).Scan(&r.ID, &r.ClientID, &r.ClientName,
		&r.UserID, &r.RedirectURI, &r.Scopes, &r.CodeChallenge, &r.State,
		&r.Status, &r.ExpiresAt)
	if err != nil {
		return nil, err
	}
	return &r, nil
}

// ownRequest loads a pending request belonging to the session user.
func (s *Service) ownRequest(c fiber.Ctx) (*authRequest, *auth.Principal, error) {
	principal := auth.PrincipalFrom(c)
	if principal == nil {
		return nil, nil, writeErr(c, fiber.StatusUnauthorized, "unauthorized", "Login required")
	}
	r, err := s.loadRequest(c.Context(), c.Params("id"))
	if err != nil {
		return nil, nil, writeErr(c, fiber.StatusNotFound, "not_found", "Authorization request not found")
	}
	if r.UserID != principal.ID {
		return nil, nil, writeErr(c, fiber.StatusNotFound, "not_found", "Authorization request not found")
	}
	if r.Status != "pending" || s.now().After(r.ExpiresAt) {
		return nil, nil, writeErr(c, fiber.StatusGone, "request_expired",
			"This authorization request has expired, start again from the app")
	}
	return r, principal, nil
}

func (s *Service) getRequest(c fiber.Ctx) error {
	r, principal, err := s.ownRequest(c)
	if err != nil {
		return err
	}
	return c.JSON(fiber.Map{
		"request_id":  r.ID,
		"client_name": r.ClientName,
		"scopes":      strings.Fields(r.Scopes),
		"username":    principal.Username,
		"can_approve": principal.Role == "admin",
		"expires_at":  r.ExpiresAt,
	})
}

func (s *Service) approve(c fiber.Ctx) error {
	r, principal, err := s.ownRequest(c)
	if err != nil {
		return err
	}
	if principal.Role != "admin" {
		return writeErr(c, fiber.StatusForbidden, "admin_only",
			"Only an admin account can grant MCP access")
	}
	ctx := c.Context()
	code := randomToken()
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return internalErr(c)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	tag, err := tx.Exec(ctx, `
		update oauth_authorization_requests set status = 'approved'
		where id = $1::uuid and status = 'pending'`, r.ID)
	if err != nil || tag.RowsAffected() != 1 {
		return writeErr(c, fiber.StatusGone, "request_expired", "Request already handled")
	}
	if _, err := tx.Exec(ctx, `
		insert into oauth_authorization_codes
		  (code_hash, client_id, user_id, redirect_uri, scopes, code_challenge, expires_at)
		values ($1, $2, $3::uuid, $4, $5, $6, $7)`,
		hashToken(code), r.ClientID, r.UserID, r.RedirectURI, r.Scopes,
		r.CodeChallenge, s.now().Add(codeTTL)); err != nil {
		return internalErr(c)
	}
	meta, _ := json.Marshal(map[string]any{"client_id": r.ClientID, "scopes": r.Scopes})
	if _, err := tx.Exec(ctx, `
		insert into audit_log (actor_id, action, entity_type, entity_id, metadata)
		values ($1::uuid, 'oauth_consent_granted', 'oauth_client', $2, $3::jsonb)`,
		principal.ID, r.ClientID, string(meta)); err != nil {
		return internalErr(c)
	}
	if err := tx.Commit(ctx); err != nil {
		return internalErr(c)
	}
	u, _ := url.Parse(r.RedirectURI)
	q := u.Query()
	q.Set("code", code)
	if r.State != "" {
		q.Set("state", r.State)
	}
	u.RawQuery = q.Encode()
	return c.JSON(fiber.Map{"redirect_url": u.String()})
}

func (s *Service) deny(c fiber.Ctx) error {
	r, _, err := s.ownRequest(c)
	if err != nil {
		return err
	}
	_, _ = s.pool.Exec(c.Context(), `
		update oauth_authorization_requests set status = 'denied'
		where id = $1::uuid and status = 'pending'`, r.ID)
	u, _ := url.Parse(r.RedirectURI)
	q := u.Query()
	q.Set("error", "access_denied")
	if r.State != "" {
		q.Set("state", r.State)
	}
	u.RawQuery = q.Encode()
	return c.JSON(fiber.Map{"redirect_url": u.String()})
}

// formValue reads OAuth form-encoded bodies, tolerating JSON too.
func formValue(c fiber.Ctx, key string) string {
	if v := c.FormValue(key); v != "" {
		return v
	}
	var body map[string]string
	if json.Unmarshal(c.Body(), &body) == nil {
		return body[key]
	}
	return ""
}

// checkClientAuth verifies confidential-client credentials when present.
func (s *Service) checkClientAuth(c fiber.Ctx, cl *client) bool {
	if cl.AuthMethod != "client_secret_post" {
		return true
	}
	secret := formValue(c, "client_secret")
	if secret == "" || cl.SecretHash == nil {
		return false
	}
	return subtle.ConstantTimeCompare([]byte(hashToken(secret)), []byte(*cl.SecretHash)) == 1
}

func (s *Service) issueTokens(ctx context.Context, tx pgx.Tx, cl *client, userID, scopes, familyID string) (fiber.Map, error) {
	access := randomToken()
	refresh := randomToken()
	if familyID == "" {
		err := tx.QueryRow(ctx, `select gen_random_uuid()::text`).Scan(&familyID)
		if err != nil {
			return nil, err
		}
	}
	if _, err := tx.Exec(ctx, `
		insert into oauth_access_tokens (token_hash, client_id, user_id, family_id, scopes, expires_at)
		values ($1, $2, $3::uuid, $4::uuid, $5, $6)`,
		hashToken(access), cl.ID, userID, familyID, scopes, s.now().Add(accessTTL)); err != nil {
		return nil, err
	}
	if _, err := tx.Exec(ctx, `
		insert into oauth_refresh_tokens (token_hash, client_id, user_id, family_id, scopes, expires_at)
		values ($1, $2, $3::uuid, $4::uuid, $5, $6)`,
		hashToken(refresh), cl.ID, userID, familyID, scopes, s.now().Add(refreshTTL)); err != nil {
		return nil, err
	}
	return fiber.Map{
		"access_token":  access,
		"token_type":    "Bearer",
		"expires_in":    int(accessTTL.Seconds()),
		"refresh_token": refresh,
		"scope":         scopes,
	}, nil
}

func (s *Service) token(c fiber.Ctx) error {
	switch formValue(c, "grant_type") {
	case "authorization_code":
		return s.tokenFromCode(c)
	case "refresh_token":
		return s.tokenFromRefresh(c)
	default:
		return oauthErr(c, fiber.StatusBadRequest, "unsupported_grant_type",
			"grant_type must be authorization_code or refresh_token")
	}
}

func (s *Service) tokenFromCode(c fiber.Ctx) error {
	ctx := c.Context()
	cl, err := s.loadClient(ctx, formValue(c, "client_id"))
	if err != nil {
		return oauthErr(c, fiber.StatusUnauthorized, "invalid_client", "Unknown client_id")
	}
	if !s.checkClientAuth(c, cl) {
		return oauthErr(c, fiber.StatusUnauthorized, "invalid_client", "Client authentication failed")
	}
	code := formValue(c, "code")
	verifier := formValue(c, "code_verifier")
	if code == "" || verifier == "" {
		return oauthErr(c, fiber.StatusBadRequest, "invalid_request", "code and code_verifier are required")
	}
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return internalErr(c)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	var clientID, userID, redirectURI, scopes, challenge string
	var expiresAt time.Time
	var usedAt *time.Time
	err = tx.QueryRow(ctx, `
		select client_id, user_id::text, redirect_uri, scopes, code_challenge, expires_at, used_at
		from oauth_authorization_codes where code_hash = $1 for update`, hashToken(code)).
		Scan(&clientID, &userID, &redirectURI, &scopes, &challenge, &expiresAt, &usedAt)
	if err != nil {
		return oauthErr(c, fiber.StatusBadRequest, "invalid_grant", "Unknown authorization code")
	}
	// Mark used first: any replay, even after a failed exchange, is dead.
	if _, err := tx.Exec(ctx, `
		update oauth_authorization_codes set used_at = now() where code_hash = $1`,
		hashToken(code)); err != nil {
		return internalErr(c)
	}
	if usedAt != nil || s.now().After(expiresAt) || clientID != cl.ID ||
		redirectURI != formValue(c, "redirect_uri") {
		_ = tx.Commit(ctx)
		return oauthErr(c, fiber.StatusBadRequest, "invalid_grant",
			"Authorization code is expired, already used, or does not match")
	}
	sum := sha256.Sum256([]byte(verifier))
	got := base64.RawURLEncoding.EncodeToString(sum[:])
	if subtle.ConstantTimeCompare([]byte(got), []byte(challenge)) != 1 {
		_ = tx.Commit(ctx)
		return oauthErr(c, fiber.StatusBadRequest, "invalid_grant", "PKCE verification failed")
	}
	resp, err := s.issueTokens(ctx, tx, cl, userID, scopes, "")
	if err != nil {
		return internalErr(c)
	}
	if err := tx.Commit(ctx); err != nil {
		return internalErr(c)
	}
	c.Set(fiber.HeaderCacheControl, "no-store")
	return c.JSON(resp)
}

func (s *Service) tokenFromRefresh(c fiber.Ctx) error {
	ctx := c.Context()
	cl, err := s.loadClient(ctx, formValue(c, "client_id"))
	if err != nil {
		return oauthErr(c, fiber.StatusUnauthorized, "invalid_client", "Unknown client_id")
	}
	if !s.checkClientAuth(c, cl) {
		return oauthErr(c, fiber.StatusUnauthorized, "invalid_client", "Client authentication failed")
	}
	presented := formValue(c, "refresh_token")
	if presented == "" {
		return oauthErr(c, fiber.StatusBadRequest, "invalid_request", "refresh_token is required")
	}
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return internalErr(c)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	var clientID, userID, familyID, scopes string
	var expiresAt time.Time
	var revokedAt *time.Time
	err = tx.QueryRow(ctx, `
		select client_id, user_id::text, family_id::text, scopes, expires_at, revoked_at
		from oauth_refresh_tokens where token_hash = $1 for update`, hashToken(presented)).
		Scan(&clientID, &userID, &familyID, &scopes, &expiresAt, &revokedAt)
	if err != nil {
		return oauthErr(c, fiber.StatusBadRequest, "invalid_grant", "Unknown refresh token")
	}
	if revokedAt != nil {
		// Reuse of a rotated token: treat as theft, kill the family.
		_, _ = tx.Exec(ctx, `update oauth_refresh_tokens set revoked_at = now()
			where family_id = $1::uuid and revoked_at is null`, familyID)
		_, _ = tx.Exec(ctx, `update oauth_access_tokens set revoked_at = now()
			where family_id = $1::uuid and revoked_at is null`, familyID)
		_ = tx.Commit(ctx)
		return oauthErr(c, fiber.StatusBadRequest, "invalid_grant",
			"Refresh token reuse detected, token family revoked")
	}
	if s.now().After(expiresAt) || clientID != cl.ID {
		return oauthErr(c, fiber.StatusBadRequest, "invalid_grant", "Refresh token expired or mismatched")
	}
	if _, err := tx.Exec(ctx, `
		update oauth_refresh_tokens set revoked_at = now() where token_hash = $1`,
		hashToken(presented)); err != nil {
		return internalErr(c)
	}
	resp, err := s.issueTokens(ctx, tx, cl, userID, scopes, familyID)
	if err != nil {
		return internalErr(c)
	}
	if err := tx.Commit(ctx); err != nil {
		return internalErr(c)
	}
	c.Set(fiber.HeaderCacheControl, "no-store")
	return c.JSON(resp)
}

func (s *Service) revoke(c fiber.Ctx) error {
	token := formValue(c, "token")
	if token != "" {
		ctx := c.Context()
		_, _ = s.pool.Exec(ctx, `update oauth_access_tokens set revoked_at = now()
			where token_hash = $1 and revoked_at is null`, hashToken(token))
		_, _ = s.pool.Exec(ctx, `update oauth_refresh_tokens set revoked_at = now()
			where token_hash = $1 and revoked_at is null`, hashToken(token))
	}
	return c.SendStatus(fiber.StatusOK)
}

// validateInternal is called by the MCP server (service-token auth) to
// check an OAuth access token on each request.
func (s *Service) validateInternal(c fiber.Ctx) error {
	if s.internalToken == "" {
		return writeErr(c, fiber.StatusServiceUnavailable, "internal_disabled",
			"Internal API is not configured")
	}
	got := strings.TrimSpace(strings.TrimPrefix(c.Get(fiber.HeaderAuthorization), "Bearer "))
	if got == "" || subtle.ConstantTimeCompare([]byte(got), []byte(s.internalToken)) != 1 {
		return writeErr(c, fiber.StatusUnauthorized, "unauthorized", "Invalid internal token")
	}
	var in struct {
		Token string `json:"token"`
	}
	if json.Unmarshal(c.Body(), &in) != nil || in.Token == "" {
		return c.JSON(fiber.Map{"active": false})
	}
	var userID, username, role, status, clientID, scopes string
	var expiresAt time.Time
	var revokedAt *time.Time
	err := s.pool.QueryRow(c.Context(), `
		select t.user_id::text, p.username, u.role, u.status, t.client_id, t.scopes,
		       t.expires_at, t.revoked_at
		from oauth_access_tokens t
		join users u on u.id = t.user_id
		join profiles p on p.user_id = t.user_id
		where t.token_hash = $1`, hashToken(in.Token)).
		Scan(&userID, &username, &role, &status, &clientID, &scopes, &expiresAt, &revokedAt)
	if err != nil || revokedAt != nil || s.now().After(expiresAt) || status != "active" {
		return c.JSON(fiber.Map{"active": false})
	}
	return c.JSON(fiber.Map{
		"active": true, "user_id": userID, "username": username, "role": role,
		"scopes": strings.Fields(scopes), "client_id": clientID,
		"exp": expiresAt.Unix(),
	})
}
