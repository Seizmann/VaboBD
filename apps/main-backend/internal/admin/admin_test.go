package admin

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestStaffGate(t *testing.T) {
	cases := []struct {
		role string
		totp bool
		code string // "" means allowed
	}{
		{"user", false, "forbidden"},
		{"user", true, "forbidden"},
		{"", true, "forbidden"},
		{"moderator", false, "totp_setup_required"},
		{"admin", false, "totp_setup_required"},
		{"moderator", true, ""},
		{"admin", true, ""},
	}
	for _, tc := range cases {
		status, code := staffGate(tc.role, tc.totp)
		if code != tc.code {
			t.Errorf("staffGate(%q, %v) = (%d, %q), want code %q", tc.role, tc.totp, status, code, tc.code)
		}
		if tc.code == "" && status != 0 {
			t.Errorf("staffGate(%q, %v) status = %d, want 0", tc.role, tc.totp, status)
		}
		if tc.code != "" && status != 403 {
			t.Errorf("staffGate(%q, %v) status = %d, want 403", tc.role, tc.totp, status)
		}
	}
}

func TestRoleChangeError(t *testing.T) {
	const actor = "11111111-1111-1111-1111-111111111111"
	const other = "22222222-2222-2222-2222-222222222222"
	cases := []struct {
		name                        string
		actorID, targetID, from, to string
		adminCount                  int64
		wantCode                    string
	}{
		{"promote user to admin", actor, other, "user", "admin", 1, ""},
		{"promote user to moderator", actor, other, "user", "moderator", 1, ""},
		{"demote other admin with spare", actor, other, "admin", "user", 2, ""},
		{"demote other admin to moderator with spare", actor, other, "admin", "moderator", 3, ""},
		{"self demote to user", actor, actor, "admin", "user", 5, "cannot_demote_self"},
		{"self demote to moderator", actor, actor, "admin", "moderator", 5, "cannot_demote_self"},
		{"self stays admin", actor, actor, "admin", "admin", 1, ""},
		{"demote last admin", actor, other, "admin", "user", 1, "last_admin"},
		{"demote last admin to moderator", actor, other, "admin", "moderator", 0, "last_admin"},
		{"moderator to user", actor, other, "moderator", "user", 1, ""},
	}
	for _, tc := range cases {
		_, code := roleChangeError(tc.actorID, tc.targetID, tc.from, tc.to, tc.adminCount)
		if code != tc.wantCode {
			t.Errorf("%s: code = %q, want %q", tc.name, code, tc.wantCode)
		}
	}
}

func TestStatusChangeError(t *testing.T) {
	const actor = "11111111-1111-1111-1111-111111111111"
	const other = "22222222-2222-2222-2222-222222222222"
	if _, code := statusChangeError(actor, actor, "suspended"); code != "cannot_change_own_status" {
		t.Errorf("self suspend code = %q", code)
	}
	if _, code := statusChangeError(actor, actor, "banned"); code != "cannot_change_own_status" {
		t.Errorf("self ban code = %q", code)
	}
	if _, code := statusChangeError(actor, actor, "active"); code != "" {
		t.Errorf("self reactivate code = %q", code)
	}
	if _, code := statusChangeError(actor, other, "banned"); code != "" {
		t.Errorf("ban other code = %q", code)
	}
}

func TestValidateSettingValue(t *testing.T) {
	cases := []struct {
		name     string
		existing string
		next     string
		wantErr  bool
	}{
		{"int to int", `5`, `10`, false},
		{"int to zero", `5`, `0`, false},
		{"int to string", `5`, `"10"`, true},
		{"int to bool", `5`, `true`, true},
		{"int to float", `5`, `1.5`, true},
		{"int to negative", `5`, `-1`, true},
		{"int to null", `5`, `null`, true},
		{"int to array", `5`, `[5]`, true},
		{"int huge", `5`, `10000000000000`, true},
		{"bool to bool", `true`, `false`, false},
		{"bool to int", `true`, `1`, true},
		{"bool to string", `true`, `"false"`, true},
		{"string to string", `"a"`, `"b"`, false},
		{"string too long", `"a"`, `"` + strings.Repeat("x", 2001) + `"`, true},
		{"array to array", `[1]`, `[2,3]`, false},
		{"object to object", `{"a":1}`, `{"b":2}`, false},
		{"object to array", `{"a":1}`, `[]`, true},
		{"invalid json", `5`, `{`, true},
		{"trailing data", `5`, `6 7`, true},
	}
	for _, tc := range cases {
		_, err := validateSettingValue(json.RawMessage(tc.existing), json.RawMessage(tc.next))
		if (err != nil) != tc.wantErr {
			t.Errorf("%s: err = %v, wantErr %v", tc.name, err, tc.wantErr)
		}
	}
	if expected, err := validateSettingValue(json.RawMessage(`5`), json.RawMessage(`"x"`)); err == nil || expected != "number" {
		t.Errorf("expected type = %q err = %v, want number", expected, err)
	}
}

func TestRedactPayload(t *testing.T) {
	raw := []byte(`{
		"token": "abc123",
		"link": "https://vabobd.top/verify?token=abc123",
		"name": "Sijan",
		"nested": {"reset_url": "https://x/?token=abc123", "count": 3},
		"list": [{"otp_code": "123456"}, {"note": "see https://x/?token=abc123"}],
		"plain_note": "hello"
	}`)
	out := string(redactPayload(raw))
	if strings.Contains(out, "abc123") || strings.Contains(out, "123456") {
		t.Errorf("redacted payload leaked a credential: %s", out)
	}
	for _, want := range []string{`"name":"Sijan"`, `"count":3`, `"plain_note":"hello"`, "[redacted]"} {
		if !strings.Contains(out, want) {
			t.Errorf("redacted payload %s missing %s", out, want)
		}
	}
	if got := string(redactPayload([]byte(`not json`))); got != `"[redacted]"` {
		t.Errorf("invalid payload = %s, want fully redacted", got)
	}
	if got := string(redactPayload([]byte(`{}`))); got != `{}` {
		t.Errorf("empty payload = %s", got)
	}
}

func TestCursorRoundTrip(t *testing.T) {
	in := cursor{Nano: 123456789, ID: "11111111-1111-1111-1111-111111111111"}
	out, err := decodeCursor(encodeCursor(in))
	if err != nil || out != in {
		t.Errorf("cursor = %+v err = %v", out, err)
	}
	if _, err := decodeCursor("not-a-cursor!!"); err == nil {
		t.Error("bad cursor accepted")
	}
	if _, err := decodeCursor(encodeCursor(cursor{Nano: 1, ID: "nope"})); err == nil {
		t.Error("cursor with non-UUID id accepted")
	}
}

func TestLikePatternEscapesWildcards(t *testing.T) {
	if got := likePattern(`50%_off\`); got != `%50\%\_off\\%` {
		t.Errorf("likePattern = %q", got)
	}
	if got := likePattern("sijan"); got != "%sijan%" {
		t.Errorf("likePattern = %q", got)
	}
}

func TestClampLimit(t *testing.T) {
	if clampLimit("", 20) != 20 || clampLimit("0", 20) != 20 ||
		clampLimit("-3", 20) != 20 || clampLimit("abc", 20) != 20 ||
		clampLimit("10", 20) != 10 || clampLimit("500", 20) != 50 {
		t.Error("clampLimit mismatch")
	}
}
