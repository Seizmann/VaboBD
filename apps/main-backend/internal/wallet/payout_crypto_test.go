package wallet

import (
	"bytes"
	"crypto/rand"
	"encoding/json"
	"errors"
	"strings"
	"testing"
)

// Payout payload encryption unit tests (step 17). Keys are generated at
// runtime — no secret literals in the repo (gitleaks).

func testPayoutKey(t *testing.T) []byte {
	t.Helper()
	key := make([]byte, 32)
	if _, err := rand.Read(key); err != nil {
		t.Fatal(err)
	}
	return key
}

func TestPayoutPayloadEncryptRoundtrip(t *testing.T) {
	svc := &Service{payoutKey: testPayoutKey(t)}
	want := methodPayload{
		AccountNumber: fakeMobile("017"), AccountName: "Test User",
		BankName: "Test Bank", BranchName: "Dhaka",
	}
	raw, err := svc.encodeMethodPayload("user-1", want)
	if err != nil {
		t.Fatal(err)
	}
	var envelope encryptedPayloadEnvelope
	if err := json.Unmarshal(raw, &envelope); err != nil {
		t.Fatal(err)
	}
	if envelope.V != 1 || envelope.Alg != "aes-256-gcm" ||
		envelope.Nonce == "" || envelope.Ciphertext == "" {
		t.Fatalf("envelope = %+v", envelope)
	}
	// The stored blob must not contain the account number or name.
	if bytes.Contains(raw, []byte(want.AccountNumber)) ||
		bytes.Contains(raw, []byte(want.AccountName)) {
		t.Fatalf("stored payload leaks plaintext: %s", raw)
	}
	got, legacy, err := svc.decodeMethodPayload("user-1", raw)
	if err != nil || legacy {
		t.Fatalf("decode: legacy=%v err=%v", legacy, err)
	}
	if got != want {
		t.Fatalf("roundtrip = %+v want %+v", got, want)
	}
	// Random nonce: encrypting twice gives different blobs.
	raw2, err := svc.encodeMethodPayload("user-1", want)
	if err != nil {
		t.Fatal(err)
	}
	if bytes.Equal(raw, raw2) {
		t.Fatal("two encryptions produced identical blobs (nonce reuse?)")
	}
}

func TestPayoutPayloadWrongKeyAndWrongOwnerFail(t *testing.T) {
	svc := &Service{payoutKey: testPayoutKey(t)}
	raw, err := svc.encodeMethodPayload("user-1",
		methodPayload{AccountNumber: fakeMobile("017"), AccountName: "Test User"})
	if err != nil {
		t.Fatal(err)
	}
	other := &Service{payoutKey: testPayoutKey(t)}
	if _, _, err := other.decodeMethodPayload("user-1", raw); err == nil {
		t.Fatal("decode with wrong key succeeded")
	}
	// AAD binds the payload to its owner.
	if _, _, err := svc.decodeMethodPayload("user-2", raw); err == nil {
		t.Fatal("decode for wrong owner succeeded")
	}
	// Tampered ciphertext fails.
	tampered := strings.Replace(string(raw), `"ciphertext":"`, `"ciphertext":"A`, 1)
	if _, _, err := svc.decodeMethodPayload("user-1", []byte(tampered)); err == nil {
		t.Fatal("decode of tampered payload succeeded")
	}
}

func TestPayoutPayloadLegacyPlaintextDecodes(t *testing.T) {
	legacyRaw, err := json.Marshal(methodPayload{
		AccountNumber: fakeMobile("018"), AccountName: "Legacy User",
	})
	if err != nil {
		t.Fatal(err)
	}
	// Readable with and without a configured key.
	for _, svc := range []*Service{{}, {payoutKey: testPayoutKey(t)}} {
		got, legacy, err := svc.decodeMethodPayload("user-1", legacyRaw)
		if err != nil || !legacy {
			t.Fatalf("legacy decode: legacy=%v err=%v", legacy, err)
		}
		if got.AccountNumber != fakeMobile("018") || got.AccountName != "Legacy User" {
			t.Fatalf("legacy payload = %+v", got)
		}
	}
}

func TestPayoutPayloadNoKeyNeverStoresPlaintext(t *testing.T) {
	svc := &Service{}
	if _, err := svc.encodeMethodPayload("user-1",
		methodPayload{AccountNumber: fakeMobile("017"), AccountName: "Test User"},
	); !errors.Is(err, errPayoutNotConfigured) {
		t.Fatalf("encode without key err = %v, want errPayoutNotConfigured", err)
	}
	// Encrypted rows are unreadable without the key (error, not empty).
	withKey := &Service{payoutKey: testPayoutKey(t)}
	raw, err := withKey.encodeMethodPayload("user-1",
		methodPayload{AccountNumber: fakeMobile("017"), AccountName: "Test User"})
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := svc.decodeMethodPayload("user-1", raw); !errors.Is(err, errPayoutNotConfigured) {
		t.Fatalf("decode without key err = %v, want errPayoutNotConfigured", err)
	}
}

func TestPayoutPayloadGarbageRejected(t *testing.T) {
	svc := &Service{payoutKey: testPayoutKey(t)}
	for _, raw := range []string{
		`not json`,
		`{}`,
		`{"v":2,"alg":"aes-256-gcm","nonce":"AA==","ciphertext":"AA=="}`,
		`{"v":1,"alg":"rot13","nonce":"AA==","ciphertext":"AA=="}`,
	} {
		if _, _, err := svc.decodeMethodPayload("user-1", []byte(raw)); err == nil {
			t.Errorf("decode %q succeeded, want error", raw)
		}
	}
}
