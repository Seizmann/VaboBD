package auth

import (
	"context"
	"crypto"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"encoding/base32"
	"encoding/base64"
	"encoding/json"
	"math/big"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/Seizmann/VaboBD/apps/main-backend/internal/config"
)

func testService() *Service {
	return NewService(config.Config{
		BaseURL:           "https://api.vabobd.top",
		AllowedOrigins:    []string{"https://vabobd.top"},
		AuthEncryptionKey: []byte(strings.Repeat("0123456789abcdef", 2)),
		GoogleClientID:    "test-client-id",
	}, nil)
}

func TestPasswordHashVerify(t *testing.T) {
	hash, err := HashPassword("correct horse battery")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(hash, "$argon2id$v=19$m=65536,t=3,p=2$") {
		t.Errorf("hash format = %q", hash)
	}
	if !VerifyPassword("correct horse battery", hash) {
		t.Error("correct password rejected")
	}
	if VerifyPassword("wrong password", hash) {
		t.Error("wrong password accepted")
	}
	if VerifyPassword("x", "not-a-hash") || VerifyPassword("x", "$argon2id$v=19$m=0,t=0,p=0$AA$AA") {
		t.Error("malformed hash accepted")
	}
	other, _ := HashPassword("correct horse battery")
	if other == hash {
		t.Error("salts are not random")
	}
}

func TestValidation(t *testing.T) {
	for _, u := range []string{"sijan", "a_b9", "abc"} {
		if !validUsername(u) {
			t.Errorf("username %q should be valid", u)
		}
	}
	for _, u := range []string{"ab", "1abc", "Abc", "a-b", strings.Repeat("a", 33), ""} {
		if validUsername(u) {
			t.Errorf("username %q should be invalid", u)
		}
	}
	if !validEmail("a@b.co") || validEmail("a@b") || validEmail("a b@c.co") {
		t.Error("email validation wrong")
	}
	if !validPassword("12345678") || validPassword("1234567") || validPassword(strings.Repeat("x", 129)) {
		t.Error("password validation wrong")
	}
}

func TestTokenHashAndSigning(t *testing.T) {
	tok, err := randomToken(32)
	if err != nil || len(tok) < 40 {
		t.Fatalf("token = %q err=%v", tok, err)
	}
	h := tokenHash(tok)
	if h == tok || h != tokenHash(tok) {
		t.Error("token hash wrong")
	}
	key := []byte(strings.Repeat("0123456789abcdef", 2))
	signed := signValue(key, "payload123")
	got, ok := verifySigned(key, signed)
	if !ok || got != "payload123" {
		t.Errorf("verifySigned = %q,%v", got, ok)
	}
	if _, ok := verifySigned(key, signed+"x"); ok {
		t.Error("tampered signature accepted")
	}
	if _, ok := verifySigned([]byte(strings.Repeat("f", 32)), signed); ok {
		t.Error("wrong key accepted")
	}
}

func TestEncryptDecryptSecret(t *testing.T) {
	key := []byte(strings.Repeat("0123456789abcdef", 2))
	enc, err := encryptSecret(key, "active:JBSWY3DPEHPK3PXP")
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(enc, "JBSWY3DPEHPK3PXP") {
		t.Error("ciphertext leaks secret")
	}
	plain, err := decryptSecret(key, enc)
	if err != nil || plain != "active:JBSWY3DPEHPK3PXP" {
		t.Errorf("decrypt = %q err=%v", plain, err)
	}
	if _, err := decryptSecret([]byte(strings.Repeat("f", 32)), enc); err == nil {
		t.Error("wrong key decrypted")
	}
}

func TestTOTP(t *testing.T) {
	// RFC 6238 test secret "12345678901234567890" in base32.
	secret := base32.StdEncoding.WithPadding(base32.NoPadding).EncodeToString([]byte("12345678901234567890"))
	at := time.Unix(59, 0) // RFC vector: 94287082 (8 digits) -> 287082 (6)
	code, err := totpCode(secret, at)
	if err != nil {
		t.Fatal(err)
	}
	if code != "287082" {
		t.Errorf("totpCode = %q, want 287082", code)
	}
	if !verifyTOTP(secret, code, at.Add(29*time.Second)) {
		t.Error("adjacent window rejected")
	}
	if verifyTOTP(secret, code, at.Add(2*time.Minute)) {
		t.Error("stale code accepted")
	}
	if verifyTOTP(secret, "000000", at) {
		t.Error("wrong code accepted")
	}
	gen, err := newTOTPSecret()
	if err != nil || len(gen) != 32 {
		t.Errorf("generated secret = %q err=%v", gen, err)
	}
}

func TestTOTPStepForReplayProtection(t *testing.T) {
	secret, err := newTOTPSecret()
	if err != nil {
		t.Fatal(err)
	}
	at := time.Unix(1_700_000_100, 0) // exact step boundary + 0s into step
	step := at.Unix() / 30
	codeAt := func(offset time.Duration) string {
		code, err := totpCode(secret, at.Add(offset))
		if err != nil {
			t.Fatal(err)
		}
		return code
	}
	// Current-step code reports the current step.
	if got, ok := verifyTOTPStep(secret, codeAt(0), at); !ok || got != step {
		t.Errorf("current code: step=%d ok=%v, want %d/true", got, ok, step)
	}
	// Previous-step code inside the skew window reports step-1, so once
	// the current step is consumed the older code is a replay.
	if got, ok := verifyTOTPStep(secret, codeAt(-30*time.Second), at); !ok || got != step-1 {
		t.Errorf("previous code: step=%d ok=%v, want %d/true", got, ok, step-1)
	}
	// Next-step code (fast authenticator clock) reports step+1.
	if got, ok := verifyTOTPStep(secret, codeAt(30*time.Second), at); !ok || got != step+1 {
		t.Errorf("next code: step=%d ok=%v, want %d/true", got, ok, step+1)
	}
	// The same code one step later still verifies but reports its
	// original step — consumeTOTP rejects it as <= last used.
	if got, ok := verifyTOTPStep(secret, codeAt(0), at.Add(30*time.Second)); !ok || got != step {
		t.Errorf("replayed code: step=%d ok=%v, want %d/true", got, ok, step)
	}
	if _, ok := verifyTOTPStep(secret, "000000", at); ok && codeAt(0) != "000000" {
		t.Error("wrong code accepted")
	}
	if _, ok := verifyTOTPStep(secret, "12345", at); ok {
		t.Error("short code accepted")
	}
}

func TestAttemptLimiterWindow(t *testing.T) {
	l := newAttemptLimiter()
	now := time.Now()
	l.now = func() time.Time { return now }
	for i := 0; i < 5; i++ {
		if !l.allow("k", 5, time.Hour) {
			t.Fatalf("attempt %d within limit rejected", i+1)
		}
	}
	if l.allow("k", 5, time.Hour) {
		t.Fatal("attempt over limit allowed")
	}
	// Other keys are independent.
	if !l.allow("other", 5, time.Hour) {
		t.Fatal("independent key rejected")
	}
	// Still capped near the end of the window; resets after it.
	now = now.Add(59 * time.Minute)
	if l.allow("k", 5, time.Hour) {
		t.Fatal("allowed before window reset")
	}
	now = now.Add(2 * time.Minute)
	if !l.allow("k", 5, time.Hour) {
		t.Fatal("not reset after window")
	}
}

func TestRateLimiterLockout(t *testing.T) {
	l := newRateLimiter()
	now := time.Now()
	l.now = func() time.Time { return now }
	for i := 0; i < maxFailuresBeforeLock-1; i++ {
		l.fail("k")
	}
	if l.locked("k") {
		t.Fatal("locked too early")
	}
	l.fail("k")
	if !l.locked("k") {
		t.Fatal("not locked after max failures")
	}
	now = now.Add(baseLockout + time.Second)
	if l.locked("k") {
		t.Fatal("still locked after lockout")
	}
	l.fail("k") // progressive: longer lock
	now = now.Add(baseLockout + time.Second)
	if !l.locked("k") {
		t.Fatal("progressive lockout not longer")
	}
	l.succeed("k")
	if l.locked("k") {
		t.Fatal("succeed did not reset")
	}
}

// --- Google ID token verification with local RSA key + JWKS server ---

func signJWT(t *testing.T, key *rsa.PrivateKey, kid string, claims map[string]any) string {
	t.Helper()
	header, _ := json.Marshal(map[string]string{"alg": "RS256", "kid": kid, "typ": "JWT"})
	body, _ := json.Marshal(claims)
	input := base64.RawURLEncoding.EncodeToString(header) + "." +
		base64.RawURLEncoding.EncodeToString(body)
	digest := sha256.Sum256([]byte(input))
	sig, err := rsa.SignPKCS1v15(rand.Reader, key, crypto.SHA256, digest[:])
	if err != nil {
		t.Fatal(err)
	}
	return input + "." + base64.RawURLEncoding.EncodeToString(sig)
}

func TestVerifyGoogleIDToken(t *testing.T) {
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	jwks := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		e := big.NewInt(int64(key.E)).Bytes()
		_ = json.NewEncoder(w).Encode(map[string]any{"keys": []map[string]string{{
			"kid": "test-kid", "kty": "RSA",
			"n": base64.RawURLEncoding.EncodeToString(key.N.Bytes()),
			"e": base64.RawURLEncoding.EncodeToString(e),
		}}})
	}))
	defer jwks.Close()

	svc := testService()
	svc.googleJWKSURL = jwks.URL
	now := time.Now()
	svc.now = func() time.Time { return now }

	base := func() map[string]any {
		return map[string]any{
			"sub": "12345", "email": "user@example.com", "email_verified": true,
			"name": "Test User", "iss": "https://accounts.google.com",
			"aud": "test-client-id", "exp": now.Add(time.Hour).Unix(), "nonce": "n-1",
		}
	}
	id, err := svc.verifyGoogleIDToken(context.Background(), signJWT(t, key, "test-kid", base()), "n-1")
	if err != nil {
		t.Fatalf("valid token rejected: %v", err)
	}
	if id.Sub != "12345" || id.Email != "user@example.com" || !id.EmailVerified {
		t.Errorf("identity = %+v", id)
	}

	cases := map[string]func(map[string]any){
		"expired":   func(c map[string]any) { c["exp"] = now.Add(-time.Hour).Unix() },
		"wrong aud": func(c map[string]any) { c["aud"] = "other-client" },
		"wrong iss": func(c map[string]any) { c["iss"] = "https://evil.example" },
		"bad nonce": func(c map[string]any) { c["nonce"] = "other" },
	}
	for name, mutate := range cases {
		claims := base()
		mutate(claims)
		if _, err := svc.verifyGoogleIDToken(context.Background(), signJWT(t, key, "test-kid", claims), "n-1"); err == nil {
			t.Errorf("%s: token accepted", name)
		}
	}
	// Bad signature: sign with a different key under the same kid.
	otherKey, _ := rsa.GenerateKey(rand.Reader, 2048)
	if _, err := svc.verifyGoogleIDToken(context.Background(), signJWT(t, otherKey, "test-kid", base()), "n-1"); err == nil {
		t.Error("bad signature accepted")
	}
	if _, err := svc.verifyGoogleIDToken(context.Background(), "not.a.jwt", "n-1"); err == nil {
		t.Error("malformed token accepted")
	}
}

func TestPKCEChallengeShape(t *testing.T) {
	verifier, err := randomToken(48)
	if err != nil {
		t.Fatal(err)
	}
	sum := sha256.Sum256([]byte(verifier))
	challenge := base64.RawURLEncoding.EncodeToString(sum[:])
	if len(challenge) != 43 || strings.ContainsAny(challenge, "+/=") {
		t.Errorf("challenge = %q", challenge)
	}
}
