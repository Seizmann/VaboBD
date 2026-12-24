package wallet

import (
	"strings"
	"testing"
)

func fakeMobile(prefix string) string {
	// Clearly synthetic test number: 01X + eight zeros.
	return prefix + strings.Repeat("0", 8)
}

func TestValidateMethodInputMFS(t *testing.T) {
	payload, masked, code, _ := validateMethodInput(methodInput{
		MethodType: "bkash", AccountNumber: fakeMobile("017"),
		AccountName: "Test User",
	})
	if code != "" {
		t.Fatalf("valid bkash rejected: %s", code)
	}
	if payload.AccountNumber != fakeMobile("017") {
		t.Fatalf("payload number = %q", payload.AccountNumber)
	}
	if masked != "017•••••000" {
		t.Fatalf("masked = %q want 017•••••000", masked)
	}
	// Spaces/hyphens are normalized away.
	payload, _, code, _ = validateMethodInput(methodInput{
		MethodType: "nagad", AccountNumber: "018-0000 0000",
		AccountName: "Test User",
	})
	if code != "" || payload.AccountNumber != fakeMobile("018") {
		t.Fatalf("normalized nagad: code=%s number=%q", code, payload.AccountNumber)
	}
}

func TestValidateMethodInputRejectsBadMobile(t *testing.T) {
	bad := []string{
		"012" + strings.Repeat("0", 8), // 012 is not a mobile prefix
		"017" + strings.Repeat("0", 7), // too short
		"017" + strings.Repeat("0", 9), // too long
		"+88017" + strings.Repeat("0", 8),
		"abcdefghijk",
		"",
	}
	for _, number := range bad {
		_, _, code, _ := validateMethodInput(methodInput{
			MethodType: "rocket", AccountNumber: number, AccountName: "Test User",
		})
		if code != "invalid_account_number" {
			t.Errorf("number %q: code=%q want invalid_account_number", number, code)
		}
	}
}

func TestValidateMethodInputBank(t *testing.T) {
	payload, masked, code, _ := validateMethodInput(methodInput{
		MethodType: "bank", AccountNumber: "1234 5678 9012",
		AccountName: "Test User", BankName: "Test Bank", BranchName: "Dhaka",
	})
	if code != "" {
		t.Fatalf("valid bank rejected: %s", code)
	}
	if payload.AccountNumber != "123456789012" || masked != "••••9012" {
		t.Fatalf("bank payload=%+v masked=%q", payload, masked)
	}
	// Bank name and branch are required.
	for _, in := range []methodInput{
		{MethodType: "bank", AccountNumber: "123456789012", AccountName: "Test User", BranchName: "Dhaka"},
		{MethodType: "bank", AccountNumber: "123456789012", AccountName: "Test User", BankName: "Test Bank"},
		{MethodType: "bank", AccountNumber: "123", AccountName: "Test User", BankName: "B", BranchName: "D"},
	} {
		if _, _, code, _ := validateMethodInput(in); code == "" {
			t.Errorf("bank input %+v accepted, want rejection", in)
		}
	}
}

func TestValidateMethodInputRejectsBadTypeAndName(t *testing.T) {
	if _, _, code, _ := validateMethodInput(methodInput{
		MethodType: "paypal", AccountNumber: fakeMobile("017"), AccountName: "Test User",
	}); code != "invalid_method_type" {
		t.Fatalf("code=%q want invalid_method_type", code)
	}
	if _, _, code, _ := validateMethodInput(methodInput{
		MethodType: "bkash", AccountNumber: fakeMobile("017"), AccountName: "x",
	}); code != "invalid_input" {
		t.Fatalf("code=%q want invalid_input", code)
	}
}

func TestMaskAccount(t *testing.T) {
	if got := maskAccount("bkash", fakeMobile("019")); got != "019•••••000" {
		t.Fatalf("mfs mask=%q", got)
	}
	if got := maskAccount("bank", "9988776655"); got != "••••6655" {
		t.Fatalf("bank mask=%q", got)
	}
	if got := maskAccount("bank", "123"); got != "••••" {
		t.Fatalf("short mask=%q", got)
	}
}

func TestMinPayoutFor(t *testing.T) {
	set := defaultSettings()
	if minPayoutFor(set, "bkash") != 5000 || minPayoutFor(set, "nagad") != 5000 ||
		minPayoutFor(set, "rocket") != 5000 || minPayoutFor(set, "bank") != 10000 {
		t.Fatalf("minimums wrong: %+v", set)
	}
}

func TestFormatTaka(t *testing.T) {
	cases := map[int64]string{50000: "৳500", 50050: "৳500.50", 5: "৳0.05", 0: "৳0"}
	for poisha, want := range cases {
		if got := formatTaka(poisha); got != want {
			t.Errorf("formatTaka(%d)=%q want %q", poisha, got, want)
		}
	}
}
