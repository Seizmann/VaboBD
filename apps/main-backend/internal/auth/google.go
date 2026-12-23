package auth

import (
	"context"
	"crypto"
	"crypto/rsa"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math/big"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/gofiber/fiber/v3"
	"github.com/jackc/pgx/v5"
)

const (
	googleStateCookie   = "vabobd_google_state"
	googlePendingCookie = "vabobd_google_pending"
)

// googleIdentity is the verified subset of Google's ID token we use.
type googleIdentity struct {
	Sub           string `json:"sub"`
	Email         string `json:"email"`
	EmailVerified bool   `json:"email_verified"`
	Name          string `json:"name"`
}

func (s *Service) googleConfigured() bool {
	return s.cfg.GoogleClientID != "" && s.cfg.GoogleClientSecret != ""
}

func (s *Service) redirectURI() string {
	return s.cfg.BaseURL + "/api/v1/auth/google/callback"
}

type googleState struct {
	State    string `json:"s"`
	Nonce    string `json:"n"`
	Verifier string `json:"v"`
	Mode     string `json:"m"` // "login" or "link"
	UserID   string `json:"u,omitempty"`
	Exp      int64  `json:"e"`
}

func (s *Service) setSignedCookie(c fiber.Ctx, name string, payload []byte, lifetime time.Duration) {
	encoded := base64.RawURLEncoding.EncodeToString(payload)
	c.Cookie(&fiber.Cookie{
		Name: name, Value: signValue(s.cfg.AuthEncryptionKey, encoded), Path: "/api/v1/auth",
		Domain: s.cfg.CookieDomain, Expires: s.now().Add(lifetime),
		HTTPOnly: true, Secure: s.secureCookies(), SameSite: "Lax",
	})
}

func (s *Service) readSignedCookie(c fiber.Ctx, name string) ([]byte, bool) {
	raw := c.Cookies(name)
	if raw == "" {
		return nil, false
	}
	encoded, ok := verifySigned(s.cfg.AuthEncryptionKey, raw)
	if !ok {
		return nil, false
	}
	payload, err := base64.RawURLEncoding.DecodeString(encoded)
	return payload, err == nil
}

func (s *Service) clearCookie(c fiber.Ctx, name string) {
	c.Cookie(&fiber.Cookie{
		Name: name, Value: "", Path: "/api/v1/auth", Domain: s.cfg.CookieDomain,
		Expires: time.Unix(0, 0), HTTPOnly: true, Secure: s.secureCookies(), SameSite: "Lax",
	})
}

// googleStart begins the authorization-code + PKCE flow. ?mode=link attaches
// Google to the signed-in account and requires a session.
func (s *Service) googleStart(c fiber.Ctx) error {
	if !s.googleConfigured() {
		return writeErr(c, fiber.StatusServiceUnavailable, "google_not_configured", "Google login is not configured")
	}
	mode := "login"
	userID := ""
	if c.Query("mode") == "link" {
		// Reuse requireAuth logic by resolving the session inline.
		if !s.authenticate(c) {
			return nil
		}
		mode = "link"
		userID = currentUser(c).ID
	}
	state, err := randomToken(24)
	if err != nil {
		return internalErr(c)
	}
	nonce, err := randomToken(24)
	if err != nil {
		return internalErr(c)
	}
	verifier, err := randomToken(48)
	if err != nil {
		return internalErr(c)
	}
	payload, _ := json.Marshal(googleState{
		State: state, Nonce: nonce, Verifier: verifier, Mode: mode, UserID: userID,
		Exp: s.now().Add(10 * time.Minute).Unix(),
	})
	s.setSignedCookie(c, googleStateCookie, payload, 10*time.Minute)

	challengeSum := sha256.Sum256([]byte(verifier))
	q := url.Values{
		"client_id":             {s.cfg.GoogleClientID},
		"redirect_uri":          {s.redirectURI()},
		"response_type":         {"code"},
		"scope":                 {"openid email profile"},
		"state":                 {state},
		"nonce":                 {nonce},
		"code_challenge":        {base64.RawURLEncoding.EncodeToString(challengeSum[:])},
		"code_challenge_method": {"S256"},
	}
	return c.Redirect().Status(fiber.StatusFound).To(s.googleAuthURL + "?" + q.Encode())
}

func (s *Service) googleCallback(c fiber.Ctx) error {
	if !s.googleConfigured() {
		return writeErr(c, fiber.StatusServiceUnavailable, "google_not_configured", "Google login is not configured")
	}
	web := s.webOrigin()
	fail := func(code string) error {
		return c.Redirect().Status(fiber.StatusFound).To(web + "/login?error=" + code)
	}
	payload, ok := s.readSignedCookie(c, googleStateCookie)
	s.clearCookie(c, googleStateCookie)
	if !ok {
		return fail("google_state_invalid")
	}
	var st googleState
	if err := json.Unmarshal(payload, &st); err != nil || s.now().Unix() > st.Exp {
		return fail("google_state_invalid")
	}
	if c.Query("state") != st.State || c.Query("code") == "" {
		return fail("google_state_invalid")
	}
	identity, err := s.exchangeGoogleCode(c.Context(), c.Query("code"), st.Verifier, st.Nonce)
	if err != nil {
		return fail("google_exchange_failed")
	}
	if !identity.EmailVerified {
		return fail("google_email_unverified")
	}
	identity.Email = normalizeEmail(identity.Email)
	ctx := c.Context()

	if st.Mode == "link" {
		// Session must still belong to the same user who started linking.
		if !s.authenticate(c) {
			return fail("google_link_required")
		}
		if currentUser(c).ID != st.UserID {
			return fail("google_link_required")
		}
		if err := s.linkGoogle(ctx, st.UserID, identity); err != nil {
			if errors.Is(err, errGoogleTaken) {
				return c.Redirect().Status(fiber.StatusFound).To(web + "/settings?error=google_already_linked")
			}
			return internalErr(c)
		}
		return c.Redirect().Status(fiber.StatusFound).To(web + "/settings?google=linked")
	}

	// Existing Google account -> login.
	var existingUserID string
	err = s.pool.QueryRow(ctx,
		`select user_id::text from oauth_accounts where provider = 'google' and provider_account_id = $1`,
		identity.Sub).Scan(&existingUserID)
	if err == nil {
		return s.googleLogin(c, existingUserID)
	}
	if !errors.Is(err, pgx.ErrNoRows) {
		return internalErr(c)
	}
	// Existing account with same email: link only if its email is verified.
	if u, err := s.userByEmail(ctx, identity.Email); err == nil {
		if u.EmailVerifiedAt == nil {
			// Never auto-link an unverified account (takeover risk).
			return fail("google_link_required")
		}
		if err := s.linkGoogle(ctx, u.ID, identity); err != nil {
			return internalErr(c)
		}
		return s.googleLogin(c, u.ID)
	} else if !errors.Is(err, pgx.ErrNoRows) {
		return internalErr(c)
	}
	// New user: username selection first; identity rides a signed cookie.
	pending, _ := json.Marshal(struct {
		googleIdentity
		Exp int64 `json:"exp"`
	}{identity, s.now().Add(15 * time.Minute).Unix()})
	s.setSignedCookie(c, googlePendingCookie, pending, 15*time.Minute)
	return c.Redirect().Status(fiber.StatusFound).To(web + "/auth/google/complete")
}

var errGoogleTaken = errors.New("google account linked to another user")

func (s *Service) linkGoogle(ctx context.Context, userID string, identity googleIdentity) error {
	var owner string
	err := s.pool.QueryRow(ctx,
		`select user_id::text from oauth_accounts where provider = 'google' and provider_account_id = $1`,
		identity.Sub).Scan(&owner)
	if err == nil {
		if owner == userID {
			return nil
		}
		return errGoogleTaken
	}
	if !errors.Is(err, pgx.ErrNoRows) {
		return err
	}
	_, err = s.pool.Exec(ctx,
		`insert into oauth_accounts (user_id, provider, provider_account_id, provider_email)
		 values ($1::uuid, 'google', $2, $3)`, userID, identity.Sub, identity.Email)
	if isUniqueViolation(err, "oauth") {
		return errGoogleTaken
	}
	return err
}

func (s *Service) googleLogin(c fiber.Ctx, userID string) error {
	ctx := c.Context()
	u, err := s.userByID(ctx, userID)
	if err != nil {
		return internalErr(c)
	}
	if u.Status != "active" {
		return c.Redirect().Status(fiber.StatusFound).To(s.webOrigin() + "/login?error=account_not_active")
	}
	_, _ = s.pool.Exec(ctx, `update users set last_login_at = now(), updated_at = now() where id = $1::uuid`, u.ID)
	if err := s.issueSession(ctx, c, u.ID); err != nil {
		return internalErr(c)
	}
	return c.Redirect().Status(fiber.StatusFound).To(s.webOrigin() + "/")
}

// googleComplete creates the account after username selection.
func (s *Service) googleComplete(c fiber.Ctx) error {
	if !s.googleConfigured() {
		return writeErr(c, fiber.StatusServiceUnavailable, "google_not_configured", "Google login is not configured")
	}
	payload, ok := s.readSignedCookie(c, googlePendingCookie)
	if !ok {
		return writeErr(c, fiber.StatusBadRequest, "google_pending_expired", "Google sign-up expired; start again")
	}
	var pending struct {
		googleIdentity
		Exp int64 `json:"exp"`
	}
	if err := json.Unmarshal(payload, &pending); err != nil || s.now().Unix() > pending.Exp {
		return writeErr(c, fiber.StatusBadRequest, "google_pending_expired", "Google sign-up expired; start again")
	}
	var req struct {
		Username    string `json:"username"`
		DisplayName string `json:"display_name"`
	}
	if !bindJSON(c, &req) {
		return writeErr(c, fiber.StatusBadRequest, "bad_request", "Invalid JSON body")
	}
	req.Username = strings.ToLower(strings.TrimSpace(req.Username))
	if !validUsername(req.Username) {
		return writeErr(c, fiber.StatusBadRequest, "invalid_username", "Username must be 3-32 chars: lowercase letters, digits, underscore, starting with a letter")
	}
	ctx := c.Context()
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return internalErr(c)
	}
	defer func() { _ = tx.Rollback(ctx) }()

	var userID string
	err = tx.QueryRow(ctx,
		`insert into users (email, email_verified_at) values ($1, now()) returning id::text`,
		pending.Email).Scan(&userID)
	if isUniqueViolation(err, "email") {
		return writeErr(c, fiber.StatusConflict, "email_taken", "An account with this email already exists")
	}
	if err != nil {
		return internalErr(c)
	}
	displayName := strings.TrimSpace(req.DisplayName)
	if displayName == "" {
		displayName = pending.Name
	}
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
	if _, err := tx.Exec(ctx,
		`insert into oauth_accounts (user_id, provider, provider_account_id, provider_email)
		 values ($1::uuid, 'google', $2, $3)`, userID, pending.Sub, pending.Email); err != nil {
		return internalErr(c)
	}
	if err := tx.Commit(ctx); err != nil {
		return internalErr(c)
	}
	s.clearCookie(c, googlePendingCookie)
	if err := s.issueSession(ctx, c, userID); err != nil {
		return internalErr(c)
	}
	u, err := s.userByID(ctx, userID)
	if err != nil {
		return internalErr(c)
	}
	return c.Status(fiber.StatusCreated).JSON(s.meResponse(u))
}

func (s *Service) googleUnlink(c fiber.Ctx) error {
	u := currentUser(c)
	if u.PasswordHash == nil {
		return writeErr(c, fiber.StatusConflict, "password_required",
			"Set a password before unlinking Google, or you would lose account access")
	}
	if _, err := s.pool.Exec(c.Context(),
		`delete from oauth_accounts where user_id = $1::uuid and provider = 'google'`, u.ID); err != nil {
		return internalErr(c)
	}
	return c.JSON(fiber.Map{"status": "ok"})
}

// --- Google token exchange + ID token verification ---

func (s *Service) exchangeGoogleCode(ctx context.Context, code, verifier, nonce string) (googleIdentity, error) {
	form := url.Values{
		"code":          {code},
		"client_id":     {s.cfg.GoogleClientID},
		"client_secret": {s.cfg.GoogleClientSecret},
		"redirect_uri":  {s.redirectURI()},
		"grant_type":    {"authorization_code"},
		"code_verifier": {verifier},
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, s.googleTokenURL,
		strings.NewReader(form.Encode()))
	if err != nil {
		return googleIdentity{}, err
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	resp, err := s.http.Do(req)
	if err != nil {
		return googleIdentity{}, err
	}
	defer func() { _ = resp.Body.Close() }()
	body, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil || resp.StatusCode != http.StatusOK {
		return googleIdentity{}, fmt.Errorf("google token endpoint status %d", resp.StatusCode)
	}
	var tokenResp struct {
		IDToken string `json:"id_token"`
	}
	if err := json.Unmarshal(body, &tokenResp); err != nil || tokenResp.IDToken == "" {
		return googleIdentity{}, errors.New("google token response missing id_token")
	}
	return s.verifyGoogleIDToken(ctx, tokenResp.IDToken, nonce)
}

type rsaPublicKey = rsa.PublicKey

// verifyGoogleIDToken verifies RS256 signature against Google JWKS and the
// iss/aud/exp/nonce claims.
func (s *Service) verifyGoogleIDToken(ctx context.Context, idToken, nonce string) (googleIdentity, error) {
	parts := strings.Split(idToken, ".")
	if len(parts) != 3 {
		return googleIdentity{}, errors.New("malformed id token")
	}
	headerRaw, err := base64.RawURLEncoding.DecodeString(parts[0])
	if err != nil {
		return googleIdentity{}, err
	}
	var header struct {
		Alg string `json:"alg"`
		Kid string `json:"kid"`
	}
	if err := json.Unmarshal(headerRaw, &header); err != nil || header.Alg != "RS256" || header.Kid == "" {
		return googleIdentity{}, errors.New("unexpected id token header")
	}
	key, err := s.googleKey(ctx, header.Kid)
	if err != nil {
		return googleIdentity{}, err
	}
	sig, err := base64.RawURLEncoding.DecodeString(parts[2])
	if err != nil {
		return googleIdentity{}, err
	}
	digest := sha256.Sum256([]byte(parts[0] + "." + parts[1]))
	if err := rsa.VerifyPKCS1v15(key, crypto.SHA256, digest[:], sig); err != nil {
		return googleIdentity{}, errors.New("id token signature invalid")
	}
	claimsRaw, err := base64.RawURLEncoding.DecodeString(parts[1])
	if err != nil {
		return googleIdentity{}, err
	}
	var claims struct {
		googleIdentity
		Iss   string `json:"iss"`
		Aud   string `json:"aud"`
		Exp   int64  `json:"exp"`
		Nonce string `json:"nonce"`
	}
	if err := json.Unmarshal(claimsRaw, &claims); err != nil {
		return googleIdentity{}, err
	}
	if claims.Iss != "https://accounts.google.com" && claims.Iss != "accounts.google.com" {
		return googleIdentity{}, errors.New("id token issuer invalid")
	}
	if claims.Aud != s.cfg.GoogleClientID {
		return googleIdentity{}, errors.New("id token audience invalid")
	}
	if s.now().Unix() > claims.Exp {
		return googleIdentity{}, errors.New("id token expired")
	}
	if nonce != "" && claims.Nonce != nonce {
		return googleIdentity{}, errors.New("id token nonce invalid")
	}
	if claims.Sub == "" || claims.Email == "" {
		return googleIdentity{}, errors.New("id token missing subject/email")
	}
	return claims.googleIdentity, nil
}

// googleKey returns the JWKS RSA key for kid, caching for an hour and
// refetching once on unknown kid (key rotation).
func (s *Service) googleKey(ctx context.Context, kid string) (*rsa.PublicKey, error) {
	s.jwksMu.Lock()
	defer s.jwksMu.Unlock()
	if key, ok := s.jwksCache[kid]; ok && s.now().Sub(s.jwksAt) < time.Hour {
		return key, nil
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, s.googleJWKSURL, nil)
	if err != nil {
		return nil, err
	}
	resp, err := s.http.Do(req)
	if err != nil {
		return nil, err
	}
	defer func() { _ = resp.Body.Close() }()
	var jwks struct {
		Keys []struct {
			Kid string `json:"kid"`
			Kty string `json:"kty"`
			N   string `json:"n"`
			E   string `json:"e"`
		} `json:"keys"`
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 1<<20)).Decode(&jwks); err != nil {
		return nil, err
	}
	cache := make(map[string]*rsa.PublicKey, len(jwks.Keys))
	for _, k := range jwks.Keys {
		if k.Kty != "RSA" {
			continue
		}
		nRaw, err := base64.RawURLEncoding.DecodeString(k.N)
		if err != nil {
			continue
		}
		eRaw, err := base64.RawURLEncoding.DecodeString(k.E)
		if err != nil {
			continue
		}
		e := 0
		for _, b := range eRaw {
			e = e<<8 | int(b)
		}
		if e == 0 {
			continue
		}
		cache[k.Kid] = &rsa.PublicKey{N: new(big.Int).SetBytes(nRaw), E: e}
	}
	s.jwksCache = cache
	s.jwksAt = s.now()
	key, ok := cache[kid]
	if !ok {
		return nil, errors.New("google signing key not found")
	}
	return key, nil
}
