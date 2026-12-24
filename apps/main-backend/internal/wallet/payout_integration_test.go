//go:build integration

package wallet

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/json"
	"fmt"
	"strings"
	"sync"
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"
)

// Payout integration tests (step 14): real PostgreSQL, parallel-safe
// (unique identities, no truncate, assertions scoped to own users).
// Money invariants: debit at request under the wallet lock, one open
// request, rate locked at request, refund exactly once on
// reject/cancel, finality (409 + no ledger change), moderator 403,
// ledger reconciliation after every lifecycle.

func seedBalance(t *testing.T, pool *pgxpool.Pool, userID string, balance int64) {
	t.Helper()
	ctx := context.Background()
	if _, err := pool.Exec(ctx, `
		insert into wallets (user_id, balance_vabna, lifetime_earned_vabna)
		values ($1::uuid, $2, $2)
		on conflict (user_id) do update
		  set balance_vabna = excluded.balance_vabna,
		      lifetime_earned_vabna = excluded.lifetime_earned_vabna`,
		userID, balance); err != nil {
		t.Fatal(err)
	}
	if balance > 0 {
		if _, err := pool.Exec(ctx, `
			insert into wallet_ledger
			  (wallet_user_id, bucket, entry_type, amount_vabna, idempotency_key, note)
			values ($1::uuid, 'balance', 'adjustment', $2, $3, 'payout test seed')`,
			userID, balance, "payout-seed-"+userID); err != nil {
			t.Fatal(err)
		}
	}
}

func assertReconciled(t *testing.T, pool *pgxpool.Pool, userID string) {
	t.Helper()
	var balance, pending, balanceSum, pendingSum int64
	err := pool.QueryRow(context.Background(), `
		select w.balance_vabna, w.pending_vabna,
		       coalesce((select sum(amount_vabna) from wallet_ledger
		                 where wallet_user_id = w.user_id and bucket = 'balance'), 0),
		       coalesce((select sum(amount_vabna) from wallet_ledger
		                 where wallet_user_id = w.user_id and bucket = 'pending'), 0)
		from wallets w where w.user_id = $1::uuid`, userID).
		Scan(&balance, &pending, &balanceSum, &pendingSum)
	if err != nil {
		t.Fatal(err)
	}
	if balance != balanceSum || pending != pendingSum {
		t.Fatalf("ledger not reconciled: balance=%d sum=%d pending=%d sum=%d",
			balance, balanceSum, pending, pendingSum)
	}
	if balance < 0 || pending < 0 {
		t.Fatalf("negative bucket: balance=%d pending=%d", balance, pending)
	}
}

func ledgerCount(t *testing.T, pool *pgxpool.Pool, userID, entryType string) int64 {
	t.Helper()
	var n int64
	if err := pool.QueryRow(context.Background(), `
		select count(*) from wallet_ledger
		where wallet_user_id = $1::uuid and entry_type = $2`,
		userID, entryType).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

func makeStaff(t *testing.T, pool *pgxpool.Pool, c *client, userID, role string) {
	t.Helper()
	if _, err := pool.Exec(context.Background(),
		`update users set role = $2 where id = $1::uuid`, userID, role); err != nil {
		t.Fatal(err)
	}
	enableTOTP(t, c)
}

func addMethod(t *testing.T, c *client, methodType, number string) (int, map[string]any) {
	t.Helper()
	body := fmt.Sprintf(`{"method_type":%q,"account_number":%q,"account_name":"Test User"}`,
		methodType, number)
	if methodType == "bank" {
		body = fmt.Sprintf(`{"method_type":"bank","account_number":%q,`+
			`"account_name":"Test User","bank_name":"Test Bank","branch_name":"Dhaka"}`, number)
	}
	return c.do("POST", "/api/v1/me/payout-methods", body)
}

func methodIDOf(t *testing.T, body map[string]any) string {
	t.Helper()
	m, ok := body["payout_method"].(map[string]any)
	if !ok {
		t.Fatalf("no payout_method in %v", body)
	}
	id, _ := m["id"].(string)
	if id == "" {
		t.Fatalf("method id empty in %v", body)
	}
	return id
}

func payoutOf(t *testing.T, body map[string]any) map[string]any {
	t.Helper()
	p, ok := body["payout"].(map[string]any)
	if !ok {
		t.Fatalf("no payout in %v", body)
	}
	return p
}

func requestPayout(c *client, methodID string, amount int64) (int, map[string]any) {
	return c.do("POST", "/api/v1/me/payouts",
		fmt.Sprintf(`{"method_id":%q,"amount_vabna":%d}`, methodID, amount))
}

func TestIntegrationPayoutMethodsCRUD(t *testing.T) {
	pool, app, _ := setup(t)
	userC, userID := signupVerified(t, pool, app, "pmth")
	otherC, _ := signupVerified(t, pool, app, "poth")
	seedBalance(t, pool, userID, 20000)

	// Bad mobile numbers are rejected.
	for _, bad := range []string{"012" + strings.Repeat("0", 8), "017123", "abcdefghijk"} {
		status, body := addMethod(t, userC, "bkash", bad)
		if status != 400 || errCode(body) != "invalid_account_number" {
			t.Fatalf("bad mobile %q: %d %v", bad, status, body)
		}
	}
	// Unknown type rejected.
	if status, body := addMethod(t, userC, "paypal", fakeMobile("017")); status != 400 ||
		errCode(body) != "invalid_method_type" {
		t.Fatalf("bad type: %d %v", status, body)
	}

	status, body := addMethod(t, userC, "bkash", fakeMobile("017"))
	if status != 201 {
		t.Fatalf("create method: %d %v", status, body)
	}
	methodID := methodIDOf(t, body)
	if payoutMethod := body["payout_method"].(map[string]any); payoutMethod["masked_value"] != "017•••••000" ||
		payoutMethod["account_number"] != fakeMobile("017") {
		t.Fatalf("create response: %v", payoutMethod)
	}

	// List is masked: full number must not appear anywhere.
	status, body = userC.do("GET", "/api/v1/me/payout-methods", "")
	methods := body["payout_methods"].([]any)
	if status != 200 || len(methods) != 1 {
		t.Fatalf("list methods: %d %v", status, body)
	}
	listed := methods[0].(map[string]any)
	if listed["masked_value"] != "017•••••000" {
		t.Fatalf("listed masked: %v", listed)
	}
	if _, leaked := listed["account_number"]; leaked {
		t.Fatalf("list leaked account_number: %v", listed)
	}

	// Own detail shows full; another user gets 404 everywhere.
	status, body = userC.do("GET", "/api/v1/me/payout-methods/"+methodID, "")
	if status != 200 ||
		body["payout_method"].(map[string]any)["account_number"] != fakeMobile("017") {
		t.Fatalf("own detail: %d %v", status, body)
	}
	if status, _ := otherC.do("GET", "/api/v1/me/payout-methods/"+methodID, ""); status != 404 {
		t.Fatalf("other detail status=%d want 404", status)
	}
	if status, _ := otherC.do("DELETE", "/api/v1/me/payout-methods/"+methodID, ""); status != 404 {
		t.Fatalf("other delete status=%d want 404", status)
	}
	// Other user cannot request a payout to this method.
	if status, _ := requestPayout(otherC, methodID, 5000); status != 400 {
		t.Fatalf("other payout status=%d want 400", status)
	}

	// Update works, then an open payout blocks update + delete.
	status, body = userC.do("PATCH", "/api/v1/me/payout-methods/"+methodID,
		fmt.Sprintf(`{"method_type":"nagad","account_number":%q,"account_name":"Test User"}`,
			fakeMobile("018")))
	if status != 200 || body["payout_method"].(map[string]any)["masked_value"] != "018•••••000" {
		t.Fatalf("update method: %d %v", status, body)
	}
	status, body = requestPayout(userC, methodID, 5000)
	if status != 201 {
		t.Fatalf("request payout: %d %v", status, body)
	}
	payoutID := payoutOf(t, body)["id"].(string)
	if status, body := userC.do("DELETE", "/api/v1/me/payout-methods/"+methodID, ""); status != 409 ||
		errCode(body) != "method_in_use" {
		t.Fatalf("delete in-use method: %d %v", status, body)
	}
	if status, _ := userC.do("PATCH", "/api/v1/me/payout-methods/"+methodID,
		fmt.Sprintf(`{"method_type":"bkash","account_number":%q,"account_name":"Test User"}`,
			fakeMobile("019"))); status != 409 {
		t.Fatalf("update in-use method status=%d want 409", status)
	}

	// Cancel frees the method; delete then succeeds and it is unusable.
	if status, _ := userC.do("POST", "/api/v1/me/payouts/"+payoutID+"/cancel", ""); status != 200 {
		t.Fatalf("cancel status=%d want 200", status)
	}
	if status, _ := userC.do("DELETE", "/api/v1/me/payout-methods/"+methodID, ""); status != 200 {
		t.Fatalf("delete after cancel status=%d want 200", status)
	}
	if status, _ := userC.do("GET", "/api/v1/me/payout-methods/"+methodID, ""); status != 404 {
		t.Fatalf("deleted detail status=%d want 404", status)
	}
	if status, _ := requestPayout(userC, methodID, 5000); status != 400 {
		t.Fatalf("payout to deleted method status=%d want 400", status)
	}
	assertReconciled(t, pool, userID)
}

func TestIntegrationPayoutLifecyclePaid(t *testing.T) {
	pool, app, _ := setup(t)
	ctx := context.Background()
	userC, userID := signupVerified(t, pool, app, "ppay")
	adminC, adminID := signupVerified(t, pool, app, "padm")
	makeStaff(t, pool, adminC, adminID, "admin")
	seedBalance(t, pool, userID, 12000)

	_, body := addMethod(t, userC, "bkash", fakeMobile("017"))
	methodID := methodIDOf(t, body)

	// Current rate from the wallet read; payout must lock exactly it.
	_, walletBody := userC.do("GET", "/api/v1/me/wallet", "")
	rate := int64(walletBody["rate"].(map[string]any)["bdt_poisha_per_100_vabna"].(float64))

	status, body := requestPayout(userC, methodID, 5000)
	if status != 201 {
		t.Fatalf("request: %d %v", status, body)
	}
	payout := payoutOf(t, body)
	payoutID := payout["id"].(string)
	if payout["status"] != "pending" ||
		int64(payout["locked_rate_poisha_per_100_vabna"].(float64)) != rate ||
		int64(payout["bdt_amount_poisha"].(float64)) != 5000*rate/100 {
		t.Fatalf("payout lock: %v rate %d", payout, rate)
	}
	// Debited immediately.
	balance, _, _ := walletOf(t, pool, userID)
	if balance != 7000 {
		t.Fatalf("balance after request=%d want 7000", balance)
	}
	assertReconciled(t, pool, userID)

	// One open request at a time.
	if status, body := requestPayout(userC, methodID, 5000); status != 409 ||
		errCode(body) != "payout_open_exists" {
		t.Fatalf("second open request: %d %v", status, body)
	}
	// Complete before approve is 409; approve twice is 409.
	if status, _ := adminC.do("POST", "/api/v1/admin/payouts/"+payoutID+"/complete",
		`{"transaction_id":"TRXTEST1"}`); status != 409 {
		t.Fatalf("complete pending status=%d want 409", status)
	}
	if status, body := adminC.do("POST", "/api/v1/admin/payouts/"+payoutID+"/approve", ""); status != 200 ||
		payoutOf(t, body)["status"] != "approved" {
		t.Fatalf("approve: %d %v", status, body)
	}
	if status, _ := adminC.do("POST", "/api/v1/admin/payouts/"+payoutID+"/approve", ""); status != 409 {
		t.Fatalf("approve twice status=%d want 409", status)
	}
	// User cannot cancel an approved payout.
	if status, _ := userC.do("POST", "/api/v1/me/payouts/"+payoutID+"/cancel", ""); status != 409 {
		t.Fatalf("cancel approved status=%d want 409", status)
	}
	// External reference is required.
	if status, body := adminC.do("POST", "/api/v1/admin/payouts/"+payoutID+"/complete", `{}`); status != 400 ||
		errCode(body) != "transaction_id_required" {
		t.Fatalf("complete without reference: %d %v", status, body)
	}
	status, body = adminC.do("POST", "/api/v1/admin/payouts/"+payoutID+"/complete",
		`{"transaction_id":"TRXTEST1"}`)
	if status != 200 || payoutOf(t, body)["status"] != "paid" ||
		payoutOf(t, body)["transaction_id"] != "TRXTEST1" {
		t.Fatalf("complete: %d %v", status, body)
	}

	// Finality: second complete / reject / cancel all 409, no ledger change.
	ledgerBefore := ledgerCount(t, pool, userID, "payout_debit") +
		ledgerCount(t, pool, userID, "payout_refund")
	if status, _ := adminC.do("POST", "/api/v1/admin/payouts/"+payoutID+"/complete",
		`{"transaction_id":"TRXTEST2"}`); status != 409 {
		t.Fatalf("complete twice status=%d want 409", status)
	}
	if status, _ := adminC.do("POST", "/api/v1/admin/payouts/"+payoutID+"/reject",
		`{"reason":"late"}`); status != 409 {
		t.Fatalf("reject paid status=%d want 409", status)
	}
	if status, _ := userC.do("POST", "/api/v1/me/payouts/"+payoutID+"/cancel", ""); status != 409 {
		t.Fatalf("cancel paid status=%d want 409", status)
	}
	ledgerAfter := ledgerCount(t, pool, userID, "payout_debit") +
		ledgerCount(t, pool, userID, "payout_refund")
	if ledgerBefore != 1 || ledgerAfter != 1 {
		t.Fatalf("payout ledger entries before=%d after=%d want 1/1", ledgerBefore, ledgerAfter)
	}

	balance, _, _ = walletOf(t, pool, userID)
	var withdrawn int64
	if err := pool.QueryRow(ctx,
		`select lifetime_withdrawn_vabna from wallets where user_id=$1::uuid`, userID).
		Scan(&withdrawn); err != nil {
		t.Fatal(err)
	}
	if balance != 7000 || withdrawn != 5000 {
		t.Fatalf("balance=%d withdrawn=%d want 7000/5000", balance, withdrawn)
	}
	assertReconciled(t, pool, userID)

	// Notification + email queued in the completion transaction.
	var notifs, emails, audits int64
	username := "ppay" + runSuffix
	if err := pool.QueryRow(ctx, `
		select count(*) from notifications
		where user_id=$1::uuid and type='payout_completed'`, userID).Scan(&notifs); err != nil {
		t.Fatal(err)
	}
	if err := pool.QueryRow(ctx, `
		select count(*) from email_outbox
		where to_email=$1 and template='payout_completed'`,
		username+"@example.com").Scan(&emails); err != nil {
		t.Fatal(err)
	}
	if err := pool.QueryRow(ctx, `
		select count(*) from audit_log
		where entity_id=$1 and action in
		  ('payout.requested','payout.approved','payout.completed')`,
		payoutID).Scan(&audits); err != nil {
		t.Fatal(err)
	}
	if notifs != 1 || emails != 1 || audits != 3 {
		t.Fatalf("notifs=%d emails=%d audits=%d want 1/1/3", notifs, emails, audits)
	}

	// Own history shows the paid payout.
	status, body = userC.do("GET", "/api/v1/me/payouts", "")
	if status != 200 || len(body["payouts"].([]any)) != 1 ||
		body["payouts"].([]any)[0].(map[string]any)["status"] != "paid" {
		t.Fatalf("my payouts: %d %v", status, body)
	}
}

func TestIntegrationPayoutRejectAndCancelRefundOnce(t *testing.T) {
	pool, app, _ := setup(t)
	ctx := context.Background()
	userC, userID := signupVerified(t, pool, app, "pref")
	adminC, adminID := signupVerified(t, pool, app, "prad")
	makeStaff(t, pool, adminC, adminID, "admin")
	seedBalance(t, pool, userID, 15000)
	_, body := addMethod(t, userC, "nagad", fakeMobile("018"))
	methodID := methodIDOf(t, body)

	// Reject path: refund exactly once.
	_, body = requestPayout(userC, methodID, 5000)
	rejectID := payoutOf(t, body)["id"].(string)
	if balance, _, _ := walletOf(t, pool, userID); balance != 10000 {
		t.Fatalf("balance after request=%d want 10000", balance)
	}
	if status, body := adminC.do("POST", "/api/v1/admin/payouts/"+rejectID+"/reject", `{}`); status != 400 ||
		errCode(body) != "reason_required" {
		t.Fatalf("reject without reason: %d %v", status, body)
	}
	if status, body := adminC.do("POST", "/api/v1/admin/payouts/"+rejectID+"/reject",
		`{"reason":"Number mismatch"}`); status != 200 ||
		payoutOf(t, body)["status"] != "rejected" {
		t.Fatalf("reject: %d %v", status, body)
	}
	if balance, _, _ := walletOf(t, pool, userID); balance != 15000 {
		t.Fatalf("balance after reject=%d want 15000", balance)
	}
	if status, _ := adminC.do("POST", "/api/v1/admin/payouts/"+rejectID+"/reject",
		`{"reason":"again"}`); status != 409 {
		t.Fatalf("reject twice status=%d want 409", status)
	}
	if status, _ := userC.do("POST", "/api/v1/me/payouts/"+rejectID+"/cancel", ""); status != 409 {
		t.Fatalf("cancel rejected status=%d want 409", status)
	}
	if n := ledgerCount(t, pool, userID, "payout_refund"); n != 1 {
		t.Fatalf("refund entries=%d want 1", n)
	}
	assertReconciled(t, pool, userID)

	// Rejection email + notification.
	var emails int64
	if err := pool.QueryRow(ctx, `
		select count(*) from email_outbox
		where to_email=$1 and template='payout_rejected'`,
		"pref"+runSuffix+"@example.com").Scan(&emails); err != nil {
		t.Fatal(err)
	}
	if emails != 1 {
		t.Fatalf("payout_rejected emails=%d want 1", emails)
	}

	// Cancel path: refund exactly once.
	_, body = requestPayout(userC, methodID, 6000)
	cancelID := payoutOf(t, body)["id"].(string)
	if balance, _, _ := walletOf(t, pool, userID); balance != 9000 {
		t.Fatalf("balance after second request=%d want 9000", balance)
	}
	if status, body := userC.do("POST", "/api/v1/me/payouts/"+cancelID+"/cancel", ""); status != 200 ||
		payoutOf(t, body)["status"] != "cancelled" {
		t.Fatalf("cancel: %d %v", status, body)
	}
	if balance, _, _ := walletOf(t, pool, userID); balance != 15000 {
		t.Fatalf("balance after cancel=%d want 15000", balance)
	}
	if status, _ := userC.do("POST", "/api/v1/me/payouts/"+cancelID+"/cancel", ""); status != 409 {
		t.Fatalf("cancel twice status=%d want 409", status)
	}
	if status, _ := adminC.do("POST", "/api/v1/admin/payouts/"+cancelID+"/reject",
		`{"reason":"late"}`); status != 409 {
		t.Fatalf("reject cancelled status=%d want 409", status)
	}
	if n := ledgerCount(t, pool, userID, "payout_refund"); n != 2 {
		t.Fatalf("refund entries=%d want 2 (one per request)", n)
	}
	if n := ledgerCount(t, pool, userID, "payout_debit"); n != 2 {
		t.Fatalf("debit entries=%d want 2", n)
	}
	assertReconciled(t, pool, userID)
}

func TestIntegrationPayoutMinimumsAndInsufficient(t *testing.T) {
	pool, app, _ := setup(t)
	userC, userID := signupVerified(t, pool, app, "pmin")
	seedBalance(t, pool, userID, 9000)
	_, body := addMethod(t, userC, "rocket", fakeMobile("019"))
	mobileID := methodIDOf(t, body)
	_, body = addMethod(t, userC, "bank", "123456789012")
	bankID := methodIDOf(t, body)

	// Below mobile minimum (5000).
	if status, body := requestPayout(userC, mobileID, 4999); status != 422 ||
		errCode(body) != "below_minimum" {
		t.Fatalf("below mobile min: %d %v", status, body)
	}
	// Below bank minimum (10000) even though balance covers 9000.
	if status, body := requestPayout(userC, bankID, 9000); status != 422 ||
		errCode(body) != "below_minimum" {
		t.Fatalf("below bank min: %d %v", status, body)
	}
	// Above balance (pending/hold never counts; only balance bucket).
	if status, body := requestPayout(userC, mobileID, 9001); status != 422 ||
		errCode(body) != "insufficient_balance" {
		t.Fatalf("insufficient: %d %v", status, body)
	}
	// Zero/negative amounts.
	if status, _ := requestPayout(userC, mobileID, 0); status != 400 {
		t.Fatalf("zero amount status=%d want 400", status)
	}
	// Nothing debited by the failures.
	if balance, _, _ := walletOf(t, pool, userID); balance != 9000 {
		t.Fatalf("balance=%d want 9000", balance)
	}
	if n := ledgerCount(t, pool, userID, "payout_debit"); n != 0 {
		t.Fatalf("debit entries=%d want 0", n)
	}
	assertReconciled(t, pool, userID)
}

func TestIntegrationPayoutConcurrentRequestsCannotDoubleSpend(t *testing.T) {
	pool, app, _ := setup(t)
	userC, userID := signupVerified(t, pool, app, "pcon")
	// Balance covers exactly one 5000 request.
	seedBalance(t, pool, userID, 5000)
	_, body := addMethod(t, userC, "bkash", fakeMobile("017"))
	methodID := methodIDOf(t, body)

	const attempts = 8
	statuses := make([]int, attempts)
	var wg sync.WaitGroup
	for i := 0; i < attempts; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			// Separate client per goroutine (own cookie map copy).
			cookies := map[string]string{}
			for n, v := range userC.cookies {
				cookies[n] = v
			}
			c := &client{t: t, app: app, cookies: cookies}
			status, _ := c.do("POST", "/api/v1/me/payouts",
				fmt.Sprintf(`{"method_id":%q,"amount_vabna":5000,"idempotency_key":%q}`,
					methodID, fmt.Sprintf("concurrent-%s-%d", runSuffix, i)))
			statuses[i] = status
		}(i)
	}
	wg.Wait()

	created, conflicts := 0, 0
	for _, status := range statuses {
		switch status {
		case 201:
			created++
		case 409, 422:
			conflicts++
		default:
			t.Fatalf("unexpected concurrent status %d (all: %v)", status, statuses)
		}
	}
	if created != 1 || conflicts != attempts-1 {
		t.Fatalf("created=%d conflicts=%d want 1/%d (statuses %v)",
			created, conflicts, attempts-1, statuses)
	}
	if balance, _, _ := walletOf(t, pool, userID); balance != 0 {
		t.Fatalf("balance=%d want 0 (total debited <= balance)", balance)
	}
	if n := ledgerCount(t, pool, userID, "payout_debit"); n != 1 {
		t.Fatalf("debit entries=%d want exactly 1", n)
	}
	var open int64
	if err := pool.QueryRow(context.Background(), `
		select count(*) from payout_requests
		where user_id=$1::uuid and status in ('pending','approved')`, userID).
		Scan(&open); err != nil {
		t.Fatal(err)
	}
	if open != 1 {
		t.Fatalf("open requests=%d want 1", open)
	}
	assertReconciled(t, pool, userID)
}

func TestIntegrationPayoutIdempotencyAndRateLock(t *testing.T) {
	pool, app, _ := setup(t)
	userC, userID := signupVerified(t, pool, app, "pidm")
	adminC, adminID := signupVerified(t, pool, app, "piad")
	makeStaff(t, pool, adminC, adminID, "admin")
	seedBalance(t, pool, userID, 20000)
	_, body := addMethod(t, userC, "bkash", fakeMobile("017"))
	methodID := methodIDOf(t, body)

	_, walletBody := userC.do("GET", "/api/v1/me/wallet", "")
	rateAtRequest := int64(walletBody["rate"].(map[string]any)["bdt_poisha_per_100_vabna"].(float64))

	key := "idem-" + runSuffix
	status, body := userC.do("POST", "/api/v1/me/payouts",
		fmt.Sprintf(`{"method_id":%q,"amount_vabna":5000,"idempotency_key":%q}`, methodID, key))
	if status != 201 {
		t.Fatalf("request: %d %v", status, body)
	}
	payoutID := payoutOf(t, body)["id"].(string)

	// Replay with the same key: same payout, no second debit.
	status, body = userC.do("POST", "/api/v1/me/payouts",
		fmt.Sprintf(`{"method_id":%q,"amount_vabna":5000,"idempotency_key":%q}`, methodID, key))
	if status != 200 || payoutOf(t, body)["id"] != payoutID {
		t.Fatalf("idempotent replay: %d %v", status, body)
	}
	if balance, _, _ := walletOf(t, pool, userID); balance != 15000 {
		t.Fatalf("balance=%d want 15000 (single debit)", balance)
	}
	if n := ledgerCount(t, pool, userID, "payout_debit"); n != 1 {
		t.Fatalf("debit entries=%d want 1", n)
	}

	// Rate change after the request must not move the locked amount.
	newRate := rateAtRequest + 500
	status, _ = adminC.do("POST", "/api/v1/admin/wallet/exchange-rate",
		fmt.Sprintf(`{"bdt_poisha_per_100_vabna":%d,"reason":"payout rate lock test"}`, newRate))
	if status != 201 {
		t.Fatalf("rate change status=%d want 201", status)
	}
	defer func() {
		_, _ = adminC.do("POST", "/api/v1/admin/wallet/exchange-rate",
			fmt.Sprintf(`{"bdt_poisha_per_100_vabna":%d,"reason":"payout rate lock restore"}`, rateAtRequest))
	}()

	_, body = userC.do("GET", "/api/v1/me/payouts/"+payoutID, "")
	payout := payoutOf(t, body)
	if int64(payout["locked_rate_poisha_per_100_vabna"].(float64)) != rateAtRequest ||
		int64(payout["bdt_amount_poisha"].(float64)) != 5000*rateAtRequest/100 {
		t.Fatalf("locked payout moved with rate: %v (rate at request %d)", payout, rateAtRequest)
	}
	assertReconciled(t, pool, userID)
}

func TestIntegrationPayoutAdminOnlyModeratorForbidden(t *testing.T) {
	pool, app, _ := setup(t)
	userC, userID := signupVerified(t, pool, app, "pmod")
	modC, modID := signupVerified(t, pool, app, "pmdo")
	adminC, adminID := signupVerified(t, pool, app, "pmad")
	makeStaff(t, pool, modC, modID, "moderator")
	makeStaff(t, pool, adminC, adminID, "admin")
	seedBalance(t, pool, userID, 10000)
	_, body := addMethod(t, userC, "bkash", fakeMobile("017"))
	methodID := methodIDOf(t, body)
	_, body = requestPayout(userC, methodID, 5000)
	payoutID := payoutOf(t, body)["id"].(string)

	guest := &client{t: t, app: app}
	if status, _ := guest.do("GET", "/api/v1/admin/payouts", ""); status != 401 {
		t.Fatalf("guest admin payouts status=%d want 401", status)
	}
	// Regular user and moderator: 403 on every payout endpoint, reads too.
	for _, c := range []*client{userC, modC} {
		if status, _ := c.do("GET", "/api/v1/admin/payouts", ""); status != 403 {
			t.Fatalf("admin list status=%d want 403", status)
		}
		if status, _ := c.do("GET", "/api/v1/admin/payouts/"+payoutID, ""); status != 403 {
			t.Fatalf("admin detail status=%d want 403", status)
		}
		if status, _ := c.do("POST", "/api/v1/admin/payouts/"+payoutID+"/approve", ""); status != 403 {
			t.Fatalf("approve status=%d want 403", status)
		}
		if status, _ := c.do("POST", "/api/v1/admin/payouts/"+payoutID+"/complete",
			`{"transaction_id":"X"}`); status != 403 {
			t.Fatalf("complete status=%d want 403", status)
		}
		if status, _ := c.do("POST", "/api/v1/admin/payouts/"+payoutID+"/reject",
			`{"reason":"x"}`); status != 403 {
			t.Fatalf("reject status=%d want 403", status)
		}
	}
	// The moderator attempts changed nothing.
	_, body = userC.do("GET", "/api/v1/me/payouts/"+payoutID, "")
	if payoutOf(t, body)["status"] != "pending" {
		t.Fatalf("payout status after moderator attempts: %v", body)
	}

	// Admin list (masked) + detail (full destination) work.
	status, body := adminC.do("GET", "/api/v1/admin/payouts?status=pending", "")
	if status != 200 || body["counts"] == nil {
		t.Fatalf("admin list: %d %v", status, body)
	}
	found := false
	for _, item := range body["payouts"].([]any) {
		row := item.(map[string]any)
		if row["id"] == payoutID {
			found = true
			if row["masked_value"] != "017•••••000" {
				t.Fatalf("admin list masked: %v", row)
			}
			if _, leaked := row["account_number"]; leaked {
				t.Fatalf("admin list leaked account_number: %v", row)
			}
		}
	}
	if !found {
		t.Fatal("pending payout not in admin queue")
	}
	if status, _ := adminC.do("GET", "/api/v1/admin/payouts?status=bogus", ""); status != 400 {
		t.Fatalf("bogus status filter=%d want 400", status)
	}
	status, body = adminC.do("GET", "/api/v1/admin/payouts/"+payoutID, "")
	if status != 200 || payoutOf(t, body)["account_number"] != fakeMobile("017") {
		t.Fatalf("admin detail: %d %v", status, body)
	}
	assertReconciled(t, pool, userID)
}

// --- step 17: payout method encryption at rest ---

func rawPayload(t *testing.T, pool *pgxpool.Pool, methodID string) []byte {
	t.Helper()
	var raw []byte
	if err := pool.QueryRow(context.Background(),
		`select encrypted_payload from payout_methods where id = $1::uuid`,
		methodID).Scan(&raw); err != nil {
		t.Fatal(err)
	}
	return raw
}

func TestIntegrationPayoutMethodEncryptionAtRest(t *testing.T) {
	pool, app, svc := setup(t)
	userC, _ := signupVerified(t, pool, app, "penc")

	status, body := addMethod(t, userC, "bank", "123456789012")
	if status != 201 {
		t.Fatalf("create bank method: %d %v", status, body)
	}
	methodID := methodIDOf(t, body)

	// Stored blob is the versioned envelope and contains no plaintext.
	raw := rawPayload(t, pool, methodID)
	if !bytes.Contains(raw, []byte(`"alg":"aes-256-gcm"`)) {
		t.Fatalf("stored payload is not an encrypted envelope: %s", raw)
	}
	for _, secret := range []string{"123456789012", "Test User", "Test Bank", "Dhaka"} {
		if bytes.Contains(raw, []byte(secret)) {
			t.Fatalf("stored payload leaks %q: %s", secret, raw)
		}
	}

	// List: masked, name fields decrypted server-side, no number/branch.
	status, body = userC.do("GET", "/api/v1/me/payout-methods", "")
	if status != 200 {
		t.Fatalf("list: %d %v", status, body)
	}
	listed := body["payout_methods"].([]any)[0].(map[string]any)
	if listed["masked_value"] != "••••9012" || listed["account_name"] != "Test User" ||
		listed["bank_name"] != "Test Bank" {
		t.Fatalf("listed method: %v", listed)
	}
	if _, leaked := listed["account_number"]; leaked {
		t.Fatalf("list leaked account_number: %v", listed)
	}
	if _, leaked := listed["branch_name"]; leaked {
		t.Fatalf("list leaked branch_name: %v", listed)
	}

	// Owner detail decrypts in full.
	status, body = userC.do("GET", "/api/v1/me/payout-methods/"+methodID, "")
	detail := body["payout_method"].(map[string]any)
	if status != 200 || detail["account_number"] != "123456789012" ||
		detail["branch_name"] != "Dhaka" {
		t.Fatalf("detail: %d %v", status, body)
	}

	// Wrong key: detail is a plain 500 with no detail leak; the list
	// still works with name fields omitted (masked value remains).
	goodKey := svc.payoutKey
	wrongKey := make([]byte, 32)
	if _, err := rand.Read(wrongKey); err != nil {
		t.Fatal(err)
	}
	svc.payoutKey = wrongKey
	status, body = userC.do("GET", "/api/v1/me/payout-methods/"+methodID, "")
	if status != 500 || errCode(body) != "internal_error" {
		t.Fatalf("wrong-key detail: %d %v", status, body)
	}
	status, body = userC.do("GET", "/api/v1/me/payout-methods", "")
	if status != 200 {
		t.Fatalf("wrong-key list: %d %v", status, body)
	}
	listed = body["payout_methods"].([]any)[0].(map[string]any)
	if listed["masked_value"] != "••••9012" || listed["account_name"] != "" {
		t.Fatalf("wrong-key listed method: %v", listed)
	}
	if _, leaked := listed["account_number"]; leaked {
		t.Fatalf("wrong-key list leaked account_number: %v", listed)
	}
	svc.payoutKey = goodKey
	if status, _ := userC.do("GET", "/api/v1/me/payout-methods/"+methodID, ""); status != 200 {
		t.Fatalf("detail after key restore status=%d want 200", status)
	}
}

func insertLegacyMethod(t *testing.T, pool *pgxpool.Pool, userID, number string) string {
	t.Helper()
	plain, err := json.Marshal(methodPayload{
		AccountNumber: number, AccountName: "Legacy User",
	})
	if err != nil {
		t.Fatal(err)
	}
	var id string
	if err := pool.QueryRow(context.Background(), `
		insert into payout_methods (user_id, method_type, encrypted_payload, masked_value)
		values ($1::uuid, 'bkash', $2, $3) returning id::text`,
		userID, plain, maskAccount("bkash", number)).Scan(&id); err != nil {
		t.Fatal(err)
	}
	return id
}

func TestIntegrationPayoutMethodLegacyUpgradeAndNoKey(t *testing.T) {
	pool, app, svc := setup(t)
	userC, userID := signupVerified(t, pool, app, "pleg")
	adminC, adminID := signupVerified(t, pool, app, "plad")
	makeStaff(t, pool, adminC, adminID, "admin")

	// Legacy plaintext row: owner detail reads it and upgrades it.
	legacyID := insertLegacyMethod(t, pool, userID, fakeMobile("017"))
	status, body := userC.do("GET", "/api/v1/me/payout-methods/"+legacyID, "")
	if status != 200 ||
		body["payout_method"].(map[string]any)["account_number"] != fakeMobile("017") {
		t.Fatalf("legacy detail: %d %v", status, body)
	}
	raw := rawPayload(t, pool, legacyID)
	if !bytes.Contains(raw, []byte(`"alg":"aes-256-gcm"`)) ||
		bytes.Contains(raw, []byte(fakeMobile("017"))) {
		t.Fatalf("legacy row not upgraded: %s", raw)
	}

	// Legacy row reached through the admin payout detail also upgrades.
	seedBalance(t, pool, userID, 10000)
	legacy2ID := insertLegacyMethod(t, pool, userID, fakeMobile("018"))
	_, body = requestPayout(userC, legacy2ID, 5000)
	payoutID := payoutOf(t, body)["id"].(string)
	status, body = adminC.do("GET", "/api/v1/admin/payouts/"+payoutID, "")
	if status != 200 || payoutOf(t, body)["account_number"] != fakeMobile("018") {
		t.Fatalf("admin legacy detail: %d %v", status, body)
	}
	raw = rawPayload(t, pool, legacy2ID)
	if !bytes.Contains(raw, []byte(`"alg":"aes-256-gcm"`)) ||
		bytes.Contains(raw, []byte(fakeMobile("018"))) {
		t.Fatalf("legacy row not upgraded via admin detail: %s", raw)
	}

	// No key configured: create/update are 503 payout_not_configured,
	// legacy rows stay readable, encrypted rows fail closed (500).
	svc.payoutKey = nil
	if status, body := addMethod(t, userC, "bkash", fakeMobile("019")); status != 503 ||
		errCode(body) != "payout_not_configured" {
		t.Fatalf("create without key: %d %v", status, body)
	}
	if status, body := userC.do("PATCH", "/api/v1/me/payout-methods/"+legacyID,
		fmt.Sprintf(`{"method_type":"bkash","account_number":%q,"account_name":"Test User"}`,
			fakeMobile("019"))); status != 503 || errCode(body) != "payout_not_configured" {
		t.Fatalf("update without key: %d %v", status, body)
	}
	legacy3ID := insertLegacyMethod(t, pool, userID, fakeMobile("016"))
	if status, body := userC.do("GET", "/api/v1/me/payout-methods/"+legacy3ID, ""); status != 200 ||
		body["payout_method"].(map[string]any)["account_number"] != fakeMobile("016") {
		t.Fatalf("legacy detail without key: %d %v", status, body)
	}
	if status, body := userC.do("GET", "/api/v1/me/payout-methods/"+legacyID, ""); status != 500 ||
		errCode(body) != "internal_error" {
		t.Fatalf("encrypted detail without key: %d %v", status, body)
	}
	// The no-key create stored nothing.
	var count int64
	if err := pool.QueryRow(context.Background(), `
		select count(*) from payout_methods
		where user_id = $1::uuid and deleted_at is null`, userID).Scan(&count); err != nil {
		t.Fatal(err)
	}
	if count != 3 {
		t.Fatalf("method count=%d want 3 (no-key create stored a row)", count)
	}
}
