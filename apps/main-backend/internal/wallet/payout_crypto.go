package wallet

// Payout method details at rest (REQUIREMENT.md §9.2, step 17 hardening):
// the methodPayload JSON is encrypted with AES-256-GCM under
// PAYOUT_ENCRYPTION_KEY and stored in the existing
// payout_methods.encrypted_payload column as a versioned envelope:
//
//	{"v":1,"alg":"aes-256-gcm","nonce":"<base64>","ciphertext":"<base64>"}
//
// Rows written before encryption existed hold the plaintext payload JSON
// (no "v"/"alg" marker). Those legacy rows stay readable; when the
// owner detail or the admin payout detail reads one and a key is
// configured, the row is re-encrypted in place (migrate-on-read,
// best-effort). The GCM additional data binds the ciphertext to the
// owning user, so a payload copied onto another user's row will not
// decrypt.
//
// When no key is configured, creating/updating a method fails with 503
// payout_not_configured — new account details are never stored
// unencrypted. A wrong key fails decryption; detail endpoints answer a
// plain 500 internal_error (no detail leak), while list endpoints omit
// the name fields for that row instead of failing the whole list.

import (
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"errors"

	"github.com/gofiber/fiber/v3"
)

var errPayoutNotConfigured = errors.New("payout encryption key not configured")

type encryptedPayloadEnvelope struct {
	V          int    `json:"v"`
	Alg        string `json:"alg"`
	Nonce      string `json:"nonce"`
	Ciphertext string `json:"ciphertext"`
}

func payoutAAD(userID string) []byte {
	return []byte("vabobd:payout_method:v1:" + userID)
}

// encodeMethodPayload encrypts payload for storage. It never falls back
// to plaintext: without a key it returns errPayoutNotConfigured.
func (s *Service) encodeMethodPayload(userID string, payload methodPayload) ([]byte, error) {
	if len(s.payoutKey) != 32 {
		return nil, errPayoutNotConfigured
	}
	plain, err := json.Marshal(payload)
	if err != nil {
		return nil, err
	}
	block, err := aes.NewCipher(s.payoutKey)
	if err != nil {
		return nil, err
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return nil, err
	}
	nonce := make([]byte, gcm.NonceSize())
	if _, err := rand.Read(nonce); err != nil {
		return nil, err
	}
	sealed := gcm.Seal(nil, nonce, plain, payoutAAD(userID))
	return json.Marshal(encryptedPayloadEnvelope{
		V:          1,
		Alg:        "aes-256-gcm",
		Nonce:      base64.StdEncoding.EncodeToString(nonce),
		Ciphertext: base64.StdEncoding.EncodeToString(sealed),
	})
}

// decodeMethodPayload reads a stored payload. legacy=true means the row
// still holds pre-encryption plaintext JSON. Encrypted rows need the
// configured key; a missing or wrong key is an error, never a silent
// empty payload.
func (s *Service) decodeMethodPayload(userID string, raw []byte) (payload methodPayload, legacy bool, err error) {
	var envelope encryptedPayloadEnvelope
	if err := json.Unmarshal(raw, &envelope); err != nil {
		return methodPayload{}, false, err
	}
	if envelope.V == 0 && envelope.Alg == "" {
		// Legacy plaintext payload (step 14 rows).
		if err := json.Unmarshal(raw, &payload); err != nil {
			return methodPayload{}, false, err
		}
		if payload.AccountNumber == "" {
			return methodPayload{}, false, errors.New("stored payout payload is empty")
		}
		return payload, true, nil
	}
	if envelope.V != 1 || envelope.Alg != "aes-256-gcm" {
		return methodPayload{}, false, errors.New("unsupported payout payload version")
	}
	if len(s.payoutKey) != 32 {
		return methodPayload{}, false, errPayoutNotConfigured
	}
	nonce, err := base64.StdEncoding.DecodeString(envelope.Nonce)
	if err != nil {
		return methodPayload{}, false, err
	}
	sealed, err := base64.StdEncoding.DecodeString(envelope.Ciphertext)
	if err != nil {
		return methodPayload{}, false, err
	}
	block, err := aes.NewCipher(s.payoutKey)
	if err != nil {
		return methodPayload{}, false, err
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return methodPayload{}, false, err
	}
	if len(nonce) != gcm.NonceSize() {
		return methodPayload{}, false, errors.New("stored payout payload nonce has wrong size")
	}
	plain, err := gcm.Open(nil, nonce, sealed, payoutAAD(userID))
	if err != nil {
		return methodPayload{}, false, err
	}
	if err := json.Unmarshal(plain, &payload); err != nil {
		return methodPayload{}, false, err
	}
	return payload, false, nil
}

// migrateLegacyPayload re-encrypts a plaintext row in place when a key
// is configured. Best-effort: failures are swallowed (the read that
// triggered this already succeeded) and nothing secret is logged. The
// compare-and-swap on the old payload avoids clobbering a concurrent
// update.
func (s *Service) migrateLegacyPayload(ctx context.Context, methodID, userID string, oldRaw []byte, payload methodPayload) {
	if len(s.payoutKey) != 32 {
		return
	}
	encoded, err := s.encodeMethodPayload(userID, payload)
	if err != nil {
		return
	}
	_, _ = s.pool.Exec(ctx, `
		update payout_methods set encrypted_payload = $3
		where id = $1::uuid and user_id = $2::uuid
		  and encrypted_payload = $4`,
		methodID, userID, encoded, oldRaw)
}

// payoutNotConfigured is the 503 for create/update without a key.
func payoutNotConfigured(c fiber.Ctx) error {
	return writeErr(c, fiber.StatusServiceUnavailable, "payout_not_configured",
		"Payout methods are temporarily unavailable")
}
