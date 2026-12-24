package wallet

// Payouts (roadmap step 14, REQUIREMENT.md §9): payout methods, payout
// requests with the rate locked at request time, admin approval, manual
// payment completion, rejection/cancellation refunds.
//
// Status names are the schema's (migration 20261223000003 +
// 20261224000007): pending (requested) -> approved -> paid (completed),
// or rejected / cancelled. Money movement:
//   - request: balance debited immediately (ledger payout_debit, -X)
//     in the same transaction that inserts the request, under the
//     wallet row lock, so concurrent requests cannot double-spend.
//   - paid: no ledger entry (already debited); lifetime_withdrawn += X.
//   - rejected / cancelled: refunded exactly once (ledger
//     payout_refund, +X, idempotency key payout-refund:<request id>).
// At most one open (pending/approved) request per user — checked under
// the wallet lock and enforced by a partial unique index.
//
// Method details are stored in payout_methods.encrypted_payload,
// AES-256-GCM encrypted under PAYOUT_ENCRYPTION_KEY (step 17;
// payout_crypto.go). Pre-encryption plaintext rows stay readable and
// are re-encrypted on owner/admin detail reads. Only the masked value
// is ever shown in list responses; the full number is returned only to
// the owner and to admins on the payout detail. See docs/payouts.md.

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/gofiber/fiber/v3"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/Seizmann/VaboBD/apps/main-backend/internal/auth"
)

const (
	maxPayoutMethodsPerUser = 10
	// Sanity cap so vabna*rate can never overflow int64 (rate is capped
	// at 10,000,000 poisha/100 Vabna by the admin rate endpoint).
	maxPayoutAmountVabna = 1_000_000_000_000
)

var (
	// Bangladeshi mobile: 01[3-9] followed by 8 digits.
	bdMobileRe = regexp.MustCompile(`^01[3-9][0-9]{8}$`)
	// Bank account: alphanumeric, 6-30 chars after stripping separators.
	bankAccountRe = regexp.MustCompile(`^[A-Za-z0-9]{6,30}$`)
)

func isMFS(methodType string) bool {
	return methodType == "bkash" || methodType == "nagad" || methodType == "rocket"
}

func validMethodType(methodType string) bool {
	return isMFS(methodType) || methodType == "bank"
}

// methodPayload is the stored payout-method detail.
type methodPayload struct {
	AccountNumber string `json:"account_number"`
	AccountName   string `json:"account_name"`
	BankName      string `json:"bank_name,omitempty"`
	BranchName    string `json:"branch_name,omitempty"`
}

type methodInput struct {
	MethodType    string `json:"method_type"`
	AccountNumber string `json:"account_number"`
	AccountName   string `json:"account_name"`
	BankName      string `json:"bank_name"`
	BranchName    string `json:"branch_name"`
}

// normalizeAccount strips spaces/hyphens people type into numbers.
func normalizeAccount(raw string) string {
	return strings.NewReplacer(" ", "", "-", "").Replace(strings.TrimSpace(raw))
}

// validateMethodInput returns (payload, masked, errCode, errMessage).
func validateMethodInput(in methodInput) (methodPayload, string, string, string) {
	in.MethodType = strings.ToLower(strings.TrimSpace(in.MethodType))
	if !validMethodType(in.MethodType) {
		return methodPayload{}, "", "invalid_method_type",
			"method_type must be bkash, nagad, rocket or bank"
	}
	payload := methodPayload{
		AccountNumber: normalizeAccount(in.AccountNumber),
		AccountName:   strings.TrimSpace(in.AccountName),
		BankName:      strings.TrimSpace(in.BankName),
		BranchName:    strings.TrimSpace(in.BranchName),
	}
	if utf8.RuneCountInString(payload.AccountName) < 2 ||
		utf8.RuneCountInString(payload.AccountName) > 100 {
		return methodPayload{}, "", "invalid_input",
			"account_name must be 2-100 characters"
	}
	if isMFS(in.MethodType) {
		if !bdMobileRe.MatchString(payload.AccountNumber) {
			return methodPayload{}, "", "invalid_account_number",
				"Mobile number must be a Bangladeshi number like 01XXXXXXXXX"
		}
		payload.BankName = ""
		payload.BranchName = ""
	} else {
		if !bankAccountRe.MatchString(payload.AccountNumber) {
			return methodPayload{}, "", "invalid_account_number",
				"Bank account number must be 6-30 letters/digits"
		}
		if payload.BankName == "" || utf8.RuneCountInString(payload.BankName) > 100 {
			return methodPayload{}, "", "invalid_input", "bank_name is required for bank payouts"
		}
		if payload.BranchName == "" || utf8.RuneCountInString(payload.BranchName) > 100 {
			return methodPayload{}, "", "invalid_input", "branch_name is required for bank payouts"
		}
	}
	return payload, maskAccount(in.MethodType, payload.AccountNumber), "", ""
}

// maskAccount: MFS keeps first 3 + last 3 (017•••••678), bank keeps
// last 4 (••••1234). The full number never appears in list responses.
func maskAccount(methodType, account string) string {
	if isMFS(methodType) && len(account) == 11 {
		return account[:3] + "•••••" + account[8:]
	}
	if len(account) > 4 {
		return "••••" + account[len(account)-4:]
	}
	return "••••"
}

type payoutMethodResponse struct {
	ID            string    `json:"id"`
	MethodType    string    `json:"method_type"`
	MaskedValue   string    `json:"masked_value"`
	AccountName   string    `json:"account_name"`
	BankName      string    `json:"bank_name,omitempty"`
	AccountNumber string    `json:"account_number,omitempty"` // detail only
	BranchName    string    `json:"branch_name,omitempty"`    // detail only
	CreatedAt     time.Time `json:"created_at"`
	UpdatedAt     time.Time `json:"updated_at"`
}

func methodResponse(id, methodType, masked string, p methodPayload, created, updated time.Time, full bool) payoutMethodResponse {
	out := payoutMethodResponse{
		ID: id, MethodType: methodType, MaskedValue: masked,
		AccountName: p.AccountName, BankName: p.BankName,
		CreatedAt: created, UpdatedAt: updated,
	}
	if full {
		out.AccountNumber = p.AccountNumber
		out.BranchName = p.BranchName
	}
	return out
}

// --- own payout methods ---

// listPayoutMethods: GET /api/v1/me/payout-methods (masked).
func (s *Service) listPayoutMethods(c fiber.Ctx) error {
	p := auth.PrincipalFrom(c)
	rows, err := s.pool.Query(c.Context(), `
		select id::text, method_type, masked_value, encrypted_payload,
		       created_at, updated_at
		from payout_methods
		where user_id = $1::uuid and deleted_at is null
		order by created_at asc`, p.ID)
	if err != nil {
		return internalErr(c)
	}
	defer rows.Close()
	items := []payoutMethodResponse{}
	for rows.Next() {
		var id, methodType, masked string
		var raw []byte
		var created, updated time.Time
		if err := rows.Scan(&id, &methodType, &masked, &raw, &created, &updated); err != nil {
			return internalErr(c)
		}
		// Name fields come from the decrypted payload; the account
		// number/branch never enter a list response. A row that will
		// not decrypt (e.g. wrong key after rotation) is listed with
		// empty name fields rather than failing the whole list — the
		// masked value still identifies it, and the detail endpoint
		// surfaces the error.
		payload, _, err := s.decodeMethodPayload(p.ID, raw)
		if err != nil {
			payload = methodPayload{}
		}
		items = append(items, methodResponse(id, methodType, masked, payload, created, updated, false))
	}
	if rows.Err() != nil {
		return internalErr(c)
	}
	return c.JSON(fiber.Map{"payout_methods": items})
}

// createPayoutMethod: POST /api/v1/me/payout-methods
func (s *Service) createPayoutMethod(c fiber.Ctx) error {
	p := auth.PrincipalFrom(c)
	var in methodInput
	if !bindJSON(c, &in) {
		return writeErr(c, fiber.StatusBadRequest, "invalid_input", "Invalid JSON body")
	}
	payload, masked, code, message := validateMethodInput(in)
	if code != "" {
		return writeErr(c, fiber.StatusBadRequest, code, message)
	}
	raw, err := s.encodeMethodPayload(p.ID, payload)
	if errors.Is(err, errPayoutNotConfigured) {
		return payoutNotConfigured(c)
	}
	if err != nil {
		return internalErr(c)
	}
	ctx := c.Context()
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return internalErr(c)
	}
	defer func() { _ = tx.Rollback(ctx) }()

	var count int64
	if err := tx.QueryRow(ctx, `
		select count(*) from payout_methods
		where user_id = $1::uuid and deleted_at is null`, p.ID).Scan(&count); err != nil {
		return internalErr(c)
	}
	if count >= maxPayoutMethodsPerUser {
		return writeErr(c, fiber.StatusConflict, "too_many_methods",
			"Too many payout methods; delete one first")
	}
	var id string
	var created, updated time.Time
	err = tx.QueryRow(ctx, `
		insert into payout_methods (user_id, method_type, encrypted_payload, masked_value)
		values ($1::uuid, $2, $3, $4)
		returning id::text, created_at, updated_at`,
		p.ID, strings.ToLower(strings.TrimSpace(in.MethodType)), raw, masked).
		Scan(&id, &created, &updated)
	if err != nil {
		return internalErr(c)
	}
	if err := auditTx(ctx, tx, p.ID, "payout.method_created", "payout_method", id,
		map[string]any{"method_type": in.MethodType, "masked_value": masked}); err != nil {
		return internalErr(c)
	}
	if err := tx.Commit(ctx); err != nil {
		return internalErr(c)
	}
	return c.Status(fiber.StatusCreated).JSON(fiber.Map{
		"payout_method": methodResponse(id, strings.ToLower(strings.TrimSpace(in.MethodType)),
			masked, payload, created, updated, true),
	})
}

// getPayoutMethod: GET /api/v1/me/payout-methods/:id (own, full detail).
func (s *Service) getPayoutMethod(c fiber.Ctx) error {
	p := auth.PrincipalFrom(c)
	id := c.Params("id")
	if !uuidRe.MatchString(id) {
		return notFound(c)
	}
	var methodType, masked string
	var raw []byte
	var created, updated time.Time
	err := s.pool.QueryRow(c.Context(), `
		select method_type, masked_value, encrypted_payload, created_at, updated_at
		from payout_methods
		where id = $1::uuid and user_id = $2::uuid and deleted_at is null`,
		id, p.ID).Scan(&methodType, &masked, &raw, &created, &updated)
	if errors.Is(err, pgx.ErrNoRows) {
		return notFound(c)
	}
	if err != nil {
		return internalErr(c)
	}
	payload, legacy, err := s.decodeMethodPayload(p.ID, raw)
	if err != nil {
		// Wrong/missing key or corrupt row: plain 500, no detail leak.
		return internalErr(c)
	}
	if legacy {
		s.migrateLegacyPayload(c.Context(), id, p.ID, raw, payload)
	}
	return c.JSON(fiber.Map{
		"payout_method": methodResponse(id, methodType, masked, payload, created, updated, true),
	})
}

// methodHasOpenRequest reports whether an open payout uses the method.
func methodHasOpenRequest(ctx context.Context, tx pgx.Tx, methodID string) (bool, error) {
	var open bool
	err := tx.QueryRow(ctx, `
		select exists(
		  select 1 from payout_requests
		  where payout_method_id = $1::uuid
		    and status in ('pending', 'approved'))`, methodID).Scan(&open)
	return open, err
}

// updatePayoutMethod: PATCH /api/v1/me/payout-methods/:id (full replace;
// blocked while an open payout references the method so the destination
// an admin is about to pay can never change under them).
func (s *Service) updatePayoutMethod(c fiber.Ctx) error {
	p := auth.PrincipalFrom(c)
	id := c.Params("id")
	if !uuidRe.MatchString(id) {
		return notFound(c)
	}
	var in methodInput
	if !bindJSON(c, &in) {
		return writeErr(c, fiber.StatusBadRequest, "invalid_input", "Invalid JSON body")
	}
	payload, masked, code, message := validateMethodInput(in)
	if code != "" {
		return writeErr(c, fiber.StatusBadRequest, code, message)
	}
	raw, err := s.encodeMethodPayload(p.ID, payload)
	if errors.Is(err, errPayoutNotConfigured) {
		return payoutNotConfigured(c)
	}
	if err != nil {
		return internalErr(c)
	}
	ctx := c.Context()
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return internalErr(c)
	}
	defer func() { _ = tx.Rollback(ctx) }()

	var existing string
	err = tx.QueryRow(ctx, `
		select id::text from payout_methods
		where id = $1::uuid and user_id = $2::uuid and deleted_at is null
		for update`, id, p.ID).Scan(&existing)
	if errors.Is(err, pgx.ErrNoRows) {
		return notFound(c)
	}
	if err != nil {
		return internalErr(c)
	}
	open, err := methodHasOpenRequest(ctx, tx, id)
	if err != nil {
		return internalErr(c)
	}
	if open {
		return writeErr(c, fiber.StatusConflict, "method_in_use",
			"An open payout request uses this method")
	}
	methodType := strings.ToLower(strings.TrimSpace(in.MethodType))
	var created, updated time.Time
	err = tx.QueryRow(ctx, `
		update payout_methods
		set method_type = $3, encrypted_payload = $4, masked_value = $5
		where id = $1::uuid and user_id = $2::uuid
		returning created_at, updated_at`,
		id, p.ID, methodType, raw, masked).Scan(&created, &updated)
	if err != nil {
		return internalErr(c)
	}
	if err := auditTx(ctx, tx, p.ID, "payout.method_updated", "payout_method", id,
		map[string]any{"method_type": methodType, "masked_value": masked}); err != nil {
		return internalErr(c)
	}
	if err := tx.Commit(ctx); err != nil {
		return internalErr(c)
	}
	return c.JSON(fiber.Map{
		"payout_method": methodResponse(id, methodType, masked, payload, created, updated, true),
	})
}

// deletePayoutMethod: DELETE /api/v1/me/payout-methods/:id (soft delete;
// blocked while an open payout references the method).
func (s *Service) deletePayoutMethod(c fiber.Ctx) error {
	p := auth.PrincipalFrom(c)
	id := c.Params("id")
	if !uuidRe.MatchString(id) {
		return notFound(c)
	}
	ctx := c.Context()
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return internalErr(c)
	}
	defer func() { _ = tx.Rollback(ctx) }()

	var methodType, masked string
	err = tx.QueryRow(ctx, `
		select method_type, masked_value from payout_methods
		where id = $1::uuid and user_id = $2::uuid and deleted_at is null
		for update`, id, p.ID).Scan(&methodType, &masked)
	if errors.Is(err, pgx.ErrNoRows) {
		return notFound(c)
	}
	if err != nil {
		return internalErr(c)
	}
	open, err := methodHasOpenRequest(ctx, tx, id)
	if err != nil {
		return internalErr(c)
	}
	if open {
		return writeErr(c, fiber.StatusConflict, "method_in_use",
			"An open payout request uses this method")
	}
	if _, err := tx.Exec(ctx, `
		update payout_methods set deleted_at = now()
		where id = $1::uuid and user_id = $2::uuid`, id, p.ID); err != nil {
		return internalErr(c)
	}
	if err := auditTx(ctx, tx, p.ID, "payout.method_deleted", "payout_method", id,
		map[string]any{"method_type": methodType, "masked_value": masked}); err != nil {
		return internalErr(c)
	}
	if err := tx.Commit(ctx); err != nil {
		return internalErr(c)
	}
	return c.JSON(fiber.Map{"status": "deleted"})
}

// --- payout requests ---

type payoutResponse struct {
	ID                          string     `json:"id"`
	MethodID                    string     `json:"method_id"`
	MethodType                  string     `json:"method_type"`
	MaskedValue                 string     `json:"masked_value"`
	AmountVabna                 int64      `json:"amount_vabna"`
	LockedRatePoishaPer100Vabna int64      `json:"locked_rate_poisha_per_100_vabna"`
	BDTAmountPoisha             int64      `json:"bdt_amount_poisha"`
	Status                      string     `json:"status"`
	TransactionID               *string    `json:"transaction_id"`
	RejectionReason             *string    `json:"rejection_reason"`
	CreatedAt                   time.Time  `json:"created_at"`
	ApprovedAt                  *time.Time `json:"approved_at"`
	PaidAt                      *time.Time `json:"paid_at"`
	RejectedAt                  *time.Time `json:"rejected_at"`
	CancelledAt                 *time.Time `json:"cancelled_at"`
	// Admin only:
	UserID      string `json:"user_id,omitempty"`
	Username    string `json:"username,omitempty"`
	DisplayName string `json:"display_name,omitempty"`
	Email       string `json:"email,omitempty"`
	// Admin detail only (full destination to pay manually):
	AccountNumber string `json:"account_number,omitempty"`
	AccountName   string `json:"account_name,omitempty"`
	BankName      string `json:"bank_name,omitempty"`
	BranchName    string `json:"branch_name,omitempty"`
}

const payoutSelect = `
	select pr.id::text, pr.payout_method_id::text, pm.method_type, pm.masked_value,
	       pr.vabna_amount, pr.locked_rate_poisha_per_100_vabna, pr.bdt_amount_poisha,
	       pr.status, pr.transaction_id, pr.rejection_reason,
	       pr.created_at, pr.approved_at, pr.paid_at, pr.rejected_at, pr.cancelled_at
	from payout_requests pr
	join payout_methods pm on pm.id = pr.payout_method_id`

func scanPayout(row pgx.Row) (payoutResponse, error) {
	var v payoutResponse
	err := row.Scan(&v.ID, &v.MethodID, &v.MethodType, &v.MaskedValue,
		&v.AmountVabna, &v.LockedRatePoishaPer100Vabna, &v.BDTAmountPoisha,
		&v.Status, &v.TransactionID, &v.RejectionReason,
		&v.CreatedAt, &v.ApprovedAt, &v.PaidAt, &v.RejectedAt, &v.CancelledAt)
	return v, err
}

func randomKey(prefix string) string {
	buf := make([]byte, 16)
	if _, err := rand.Read(buf); err != nil {
		// crypto/rand failure is effectively impossible; fall back to a
		// time-based key rather than failing a money request.
		return fmt.Sprintf("%s%d", prefix, time.Now().UnixNano())
	}
	return prefix + hex.EncodeToString(buf)
}

// querier is satisfied by both *pgxpool.Pool and pgx.Tx.
type querier interface {
	Query(ctx context.Context, sql string, args ...any) (pgx.Rows, error)
	QueryRow(ctx context.Context, sql string, args ...any) pgx.Row
}

func (s *Service) settingsQ(ctx context.Context, q querier) walletSettings {
	out := defaultSettings()
	rows, err := q.Query(ctx, `
		select key, value from settings where key in (
		  'earning_vabna_per_1000_valid_views', 'earning_hold_days',
		  'valid_view_seconds', 'payout_min_vabna_mobile',
		  'payout_min_vabna_bank')`)
	if err != nil {
		return out
	}
	defer rows.Close()
	for rows.Next() {
		var key string
		var raw []byte
		if err := rows.Scan(&key, &raw); err != nil {
			continue
		}
		v, ok := parseSettingInt(raw)
		if !ok {
			continue
		}
		switch key {
		case "earning_vabna_per_1000_valid_views":
			out.VabnaPer1000Views = v
		case "earning_hold_days":
			out.HoldDays = v
		case "valid_view_seconds":
			out.ValidViewSeconds = v
		case "payout_min_vabna_mobile":
			out.MinPayoutMobile = v
		case "payout_min_vabna_bank":
			out.MinPayoutBank = v
		}
	}
	return out
}

func (s *Service) currentRateQ(ctx context.Context, q querier) exchangeRate {
	var r exchangeRate
	err := q.QueryRow(ctx, `
		select id::text, bdt_poisha_per_100_vabna, effective_at, reason, created_at
		from exchange_rates
		where effective_at <= $1
		order by effective_at desc, created_at desc
		limit 1`, s.now()).Scan(&r.ID, &r.BDTPoishaPer100Vabna, &r.EffectiveAt, &r.Reason, &r.CreatedAt)
	if err != nil {
		return exchangeRate{
			BDTPoishaPer100Vabna: defaultRatePoishaPer100,
			EffectiveAt:          time.Unix(0, 0).UTC(),
		}
	}
	return r
}

// minPayoutFor returns the configured minimum for a method type.
func minPayoutFor(set walletSettings, methodType string) int64 {
	if methodType == "bank" {
		return set.MinPayoutBank
	}
	return set.MinPayoutMobile
}

func isUniqueViolation(err error) bool {
	var pgErr *pgconn.PgError
	return errors.As(err, &pgErr) && pgErr.Code == "23505"
}

// createPayout: POST /api/v1/me/payouts {method_id, amount_vabna}.
// Anyone with a withdrawable balance may request (earning itself is
// Trainer-only upstream). The rate locks here; later rate changes never
// move a requested payout. Optional Idempotency-Key header (or
// idempotency_key body field) makes client retries safe: a replay by
// the same user returns the original request without a second debit.
func (s *Service) createPayout(c fiber.Ctx) error {
	p := auth.PrincipalFrom(c)
	var in struct {
		MethodID       string `json:"method_id"`
		PayoutMethodID string `json:"payout_method_id"`
		AmountVabna    int64  `json:"amount_vabna"`
		IdempotencyKey string `json:"idempotency_key"`
	}
	if !bindJSON(c, &in) {
		return writeErr(c, fiber.StatusBadRequest, "invalid_input", "Invalid JSON body")
	}
	methodID := strings.TrimSpace(in.MethodID)
	if methodID == "" {
		methodID = strings.TrimSpace(in.PayoutMethodID)
	}
	if !uuidRe.MatchString(methodID) {
		return writeErr(c, fiber.StatusBadRequest, "invalid_input", "method_id is required")
	}
	if in.AmountVabna <= 0 || in.AmountVabna > maxPayoutAmountVabna {
		return writeErr(c, fiber.StatusBadRequest, "invalid_input",
			"amount_vabna must be a positive integer")
	}
	idemKey := strings.TrimSpace(c.Get("Idempotency-Key"))
	if idemKey == "" {
		idemKey = strings.TrimSpace(in.IdempotencyKey)
	}
	if len(idemKey) > 200 {
		return writeErr(c, fiber.StatusBadRequest, "invalid_input", "Idempotency-Key is too long")
	}
	if idemKey == "" {
		idemKey = randomKey("payout:")
	}

	ctx := c.Context()
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return internalErr(c)
	}
	defer func() { _ = tx.Rollback(ctx) }()

	// Ensure + lock the wallet row: this serializes all payout requests
	// for the user, so the balance check and debit are atomic.
	if _, err := tx.Exec(ctx, `
		insert into wallets (user_id) values ($1::uuid)
		on conflict (user_id) do nothing`, p.ID); err != nil {
		return internalErr(c)
	}
	var balance int64
	if err := tx.QueryRow(ctx, `
		select balance_vabna from wallets where user_id = $1::uuid for update`,
		p.ID).Scan(&balance); err != nil {
		return internalErr(c)
	}

	// Idempotent replay: same key + same user returns the original.
	existing, err := scanPayout(tx.QueryRow(ctx,
		payoutSelect+` where pr.idempotency_key = $1 and pr.user_id = $2::uuid`,
		idemKey, p.ID))
	if err == nil {
		return c.JSON(fiber.Map{"payout": existing})
	}
	if !errors.Is(err, pgx.ErrNoRows) {
		return internalErr(c)
	}

	// One open request at a time (also a partial unique index).
	var openID string
	err = tx.QueryRow(ctx, `
		select id::text from payout_requests
		where user_id = $1::uuid and status in ('pending', 'approved')
		limit 1`, p.ID).Scan(&openID)
	if err == nil {
		return writeErr(c, fiber.StatusConflict, "payout_open_exists",
			"You already have an open payout request")
	}
	if !errors.Is(err, pgx.ErrNoRows) {
		return internalErr(c)
	}

	// Method must be the user's own and not deleted; lock it so a
	// concurrent delete/update cannot change the destination.
	var methodType, masked string
	err = tx.QueryRow(ctx, `
		select method_type, masked_value from payout_methods
		where id = $1::uuid and user_id = $2::uuid and deleted_at is null
		for update`, methodID, p.ID).Scan(&methodType, &masked)
	if errors.Is(err, pgx.ErrNoRows) {
		return writeErr(c, fiber.StatusBadRequest, "invalid_method",
			"Payout method not found")
	}
	if err != nil {
		return internalErr(c)
	}

	set := s.settingsQ(ctx, tx)
	if min := minPayoutFor(set, methodType); in.AmountVabna < min {
		return writeErr(c, fiber.StatusUnprocessableEntity, "below_minimum",
			fmt.Sprintf("Minimum payout for %s is %d Vabna", methodType, min))
	}
	if in.AmountVabna > balance {
		return writeErr(c, fiber.StatusUnprocessableEntity, "insufficient_balance",
			"Amount exceeds your withdrawable balance")
	}

	rate := s.currentRateQ(ctx, tx)
	// Integer floor: floor(vabna * poishaPer100 / 100), the same formula
	// the payout_requests check constraint enforces. The sub-poisha
	// remainder (at most 99/100 poisha) stays with the platform.
	bdtPoisha := approxPoisha(in.AmountVabna, rate.BDTPoishaPer100Vabna)

	var payoutID string
	err = tx.QueryRow(ctx, `
		insert into payout_requests
		  (user_id, payout_method_id, vabna_amount,
		   locked_rate_poisha_per_100_vabna, bdt_amount_poisha, idempotency_key)
		values ($1::uuid, $2::uuid, $3, $4, $5, $6)
		returning id::text`,
		p.ID, methodID, in.AmountVabna, rate.BDTPoishaPer100Vabna, bdtPoisha, idemKey).
		Scan(&payoutID)
	if isUniqueViolation(err) {
		// Lost a race against the one-open index or the idempotency key.
		return writeErr(c, fiber.StatusConflict, "payout_open_exists",
			"You already have an open payout request")
	}
	if err != nil {
		return internalErr(c)
	}
	if _, err := tx.Exec(ctx, `
		update wallets set balance_vabna = balance_vabna - $2
		where user_id = $1::uuid`, p.ID, in.AmountVabna); err != nil {
		return internalErr(c)
	}
	if _, err := tx.Exec(ctx, `
		insert into wallet_ledger
		  (wallet_user_id, bucket, entry_type, amount_vabna,
		   idempotency_key, payout_request_id, note, created_by)
		values ($1::uuid, 'balance', 'payout_debit', $2, $3, $4::uuid,
		        'Payout requested', $1::uuid)`,
		p.ID, -in.AmountVabna, "payout-debit:"+payoutID, payoutID); err != nil {
		return internalErr(c)
	}
	if err := auditTx(ctx, tx, p.ID, "payout.requested", "payout_request", payoutID,
		map[string]any{
			"method_type": methodType, "masked_value": masked,
			"amount_vabna": in.AmountVabna, "bdt_amount_poisha": bdtPoisha,
			"locked_rate_poisha_per_100_vabna": rate.BDTPoishaPer100Vabna,
		}); err != nil {
		return internalErr(c)
	}
	created, err := scanPayout(tx.QueryRow(ctx, payoutSelect+` where pr.id = $1::uuid`, payoutID))
	if err != nil {
		return internalErr(c)
	}
	if err := tx.Commit(ctx); err != nil {
		return internalErr(c)
	}
	return c.Status(fiber.StatusCreated).JSON(fiber.Map{"payout": created})
}

// listMyPayouts: GET /api/v1/me/payouts (newest first).
func (s *Service) listMyPayouts(c fiber.Ctx) error {
	p := auth.PrincipalFrom(c)
	limit := clampLimit(c.Query("limit"), 20)
	rows, err := s.pool.Query(c.Context(),
		payoutSelect+` where pr.user_id = $1::uuid
		order by pr.created_at desc, pr.id desc limit $2`, p.ID, limit)
	if err != nil {
		return internalErr(c)
	}
	defer rows.Close()
	items := []payoutResponse{}
	for rows.Next() {
		v, err := scanPayout(rows)
		if err != nil {
			return internalErr(c)
		}
		items = append(items, v)
	}
	if rows.Err() != nil {
		return internalErr(c)
	}
	return c.JSON(fiber.Map{"payouts": items})
}

// getMyPayout: GET /api/v1/me/payouts/:id
func (s *Service) getMyPayout(c fiber.Ctx) error {
	p := auth.PrincipalFrom(c)
	id := c.Params("id")
	if !uuidRe.MatchString(id) {
		return notFound(c)
	}
	v, err := scanPayout(s.pool.QueryRow(c.Context(),
		payoutSelect+` where pr.id = $1::uuid and pr.user_id = $2::uuid`, id, p.ID))
	if errors.Is(err, pgx.ErrNoRows) {
		return notFound(c)
	}
	if err != nil {
		return internalErr(c)
	}
	return c.JSON(fiber.Map{"payout": v})
}

// refundPayoutTx credits the debited Vabna back exactly once. Caller
// holds the payout_requests row lock and has already verified the
// transition is legal; the ledger idempotency key is the second guard.
func refundPayoutTx(ctx context.Context, tx pgx.Tx, userID, payoutID string, amount int64, actorID, note string) error {
	if _, err := tx.Exec(ctx, `
		insert into wallets (user_id) values ($1::uuid)
		on conflict (user_id) do nothing`, userID); err != nil {
		return err
	}
	var balance int64
	if err := tx.QueryRow(ctx, `
		select balance_vabna from wallets where user_id = $1::uuid for update`,
		userID).Scan(&balance); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, `
		update wallets set balance_vabna = balance_vabna + $2
		where user_id = $1::uuid`, userID, amount); err != nil {
		return err
	}
	_, err := tx.Exec(ctx, `
		insert into wallet_ledger
		  (wallet_user_id, bucket, entry_type, amount_vabna,
		   idempotency_key, payout_request_id, note, created_by)
		values ($1::uuid, 'balance', 'payout_refund', $2, $3, $4::uuid, $5,
		        nullif($6, '')::uuid)`,
		userID, amount, "payout-refund:"+payoutID, payoutID, note, actorID)
	return err
}

// cancelPayout: POST /api/v1/me/payouts/:id/cancel — only while pending;
// refunds the debit. Final/approved requests return 409.
func (s *Service) cancelPayout(c fiber.Ctx) error {
	p := auth.PrincipalFrom(c)
	id := c.Params("id")
	if !uuidRe.MatchString(id) {
		return notFound(c)
	}
	ctx := c.Context()
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return internalErr(c)
	}
	defer func() { _ = tx.Rollback(ctx) }()

	var status string
	var amount int64
	err = tx.QueryRow(ctx, `
		select status, vabna_amount from payout_requests
		where id = $1::uuid and user_id = $2::uuid for update`,
		id, p.ID).Scan(&status, &amount)
	if errors.Is(err, pgx.ErrNoRows) {
		return notFound(c)
	}
	if err != nil {
		return internalErr(c)
	}
	if status != "pending" {
		return writeErr(c, fiber.StatusConflict, "invalid_state",
			"Only a pending payout can be cancelled")
	}
	if _, err := tx.Exec(ctx, `
		update payout_requests set status = 'cancelled', cancelled_at = now()
		where id = $1::uuid`, id); err != nil {
		return internalErr(c)
	}
	if err := refundPayoutTx(ctx, tx, p.ID, id, amount, p.ID, "Payout cancelled by user"); err != nil {
		return internalErr(c)
	}
	if err := auditTx(ctx, tx, p.ID, "payout.cancelled", "payout_request", id,
		map[string]any{"amount_vabna": amount}); err != nil {
		return internalErr(c)
	}
	updated, err := scanPayout(tx.QueryRow(ctx, payoutSelect+` where pr.id = $1::uuid`, id))
	if err != nil {
		return internalErr(c)
	}
	if err := tx.Commit(ctx); err != nil {
		return internalErr(c)
	}
	return c.JSON(fiber.Map{"payout": updated})
}

// formatTaka renders poisha for email payloads: 50000 -> "৳500",
// 50050 -> "৳500.50".
func formatTaka(poisha int64) string {
	taka := poisha / 100
	paisa := poisha % 100
	if paisa == 0 {
		return fmt.Sprintf("৳%d", taka)
	}
	return fmt.Sprintf("৳%d.%02d", taka, paisa)
}

// notifyPayoutTx inserts the in-app notification and queues the email
// inside the money transaction, so a committed transition can never
// lose its notification (email worker retries delivery from the
// outbox). template "" means in-app only.
func notifyPayoutTx(ctx context.Context, tx pgx.Tx, recipientID, actorID, typ, template string, payload map[string]any) error {
	if recipientID != actorID {
		raw, err := json.Marshal(payload)
		if err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `
			insert into notifications (user_id, type, actor_id, payload)
			values ($1::uuid, $2, nullif($3, '')::uuid, $4::jsonb)`,
			recipientID, typ, actorID, string(raw)); err != nil {
			return err
		}
	}
	if template == "" {
		return nil
	}
	var addr string
	err := tx.QueryRow(ctx, `
		select email from users where id = $1::uuid and deleted_at is null`,
		recipientID).Scan(&addr)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil
	}
	if err != nil {
		return err
	}
	raw, err := json.Marshal(payload)
	if err != nil {
		return err
	}
	_, err = tx.Exec(ctx, `
		insert into email_outbox (to_email, template, payload)
		values ($1, $2, $3::jsonb)`, addr, template, string(raw))
	return err
}
