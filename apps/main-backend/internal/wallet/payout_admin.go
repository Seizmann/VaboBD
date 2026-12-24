package wallet

// Admin payout API (roadmap step 14): ADMIN ONLY, including reads —
// moderators cannot touch money (§4.1/§13), so every route here sits
// behind requireStaff (staff + confirmed TOTP) and requireAdmin.
// Payment itself is manual: the admin pays from the bKash/Nagad/Rocket
// app or bank, then marks the request paid with the external
// transaction reference (docs/payouts.md).

import (
	"context"
	"errors"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/gofiber/fiber/v3"
	"github.com/jackc/pgx/v5"

	"github.com/Seizmann/VaboBD/apps/main-backend/internal/auth"
)

var payoutStatuses = map[string]bool{
	"pending": true, "approved": true, "paid": true,
	"rejected": true, "cancelled": true,
}

const adminPayoutSelect = `
	select pr.id::text, pr.payout_method_id::text, pm.method_type, pm.masked_value,
	       pr.vabna_amount, pr.locked_rate_poisha_per_100_vabna, pr.bdt_amount_poisha,
	       pr.status, pr.transaction_id, pr.rejection_reason,
	       pr.created_at, pr.approved_at, pr.paid_at, pr.rejected_at, pr.cancelled_at,
	       pr.user_id::text, coalesce(p.username, ''), coalesce(p.display_name, '')
	from payout_requests pr
	join payout_methods pm on pm.id = pr.payout_method_id
	left join profiles p on p.user_id = pr.user_id`

func scanAdminPayout(row pgx.Row) (payoutResponse, error) {
	var v payoutResponse
	err := row.Scan(&v.ID, &v.MethodID, &v.MethodType, &v.MaskedValue,
		&v.AmountVabna, &v.LockedRatePoishaPer100Vabna, &v.BDTAmountPoisha,
		&v.Status, &v.TransactionID, &v.RejectionReason,
		&v.CreatedAt, &v.ApprovedAt, &v.PaidAt, &v.RejectedAt, &v.CancelledAt,
		&v.UserID, &v.Username, &v.DisplayName)
	return v, err
}

// adminListPayouts: GET /api/v1/admin/payouts?status=pending (masked
// destinations; full destination is on the detail endpoint only).
// Response includes per-status counts for the queue tabs.
func (s *Service) adminListPayouts(c fiber.Ctx) error {
	status := strings.TrimSpace(c.Query("status"))
	if status != "" && !payoutStatuses[status] {
		return writeErr(c, fiber.StatusBadRequest, "invalid_status", "Unknown payout status")
	}
	limit := clampLimit(c.Query("limit"), 50)
	ctx := c.Context()

	counts := map[string]int64{
		"pending": 0, "approved": 0, "paid": 0, "rejected": 0, "cancelled": 0,
	}
	rows, err := s.pool.Query(ctx, `
		select status, count(*) from payout_requests group by status`)
	if err != nil {
		return internalErr(c)
	}
	for rows.Next() {
		var st string
		var n int64
		if err := rows.Scan(&st, &n); err != nil {
			rows.Close()
			return internalErr(c)
		}
		counts[st] = n
	}
	rows.Close()
	if rows.Err() != nil {
		return internalErr(c)
	}

	query := adminPayoutSelect
	args := []any{}
	if status != "" {
		query += ` where pr.status = $1`
		args = append(args, status)
	}
	// Open queue oldest-first (pay in request order); history newest-first.
	if status == "pending" || status == "approved" {
		query += ` order by pr.created_at asc, pr.id asc`
	} else {
		query += ` order by pr.created_at desc, pr.id desc`
	}
	args = append(args, limit)
	query += ` limit $` + strconv.Itoa(len(args))

	rows, err = s.pool.Query(ctx, query, args...)
	if err != nil {
		return internalErr(c)
	}
	defer rows.Close()
	items := []payoutResponse{}
	for rows.Next() {
		v, err := scanAdminPayout(rows)
		if err != nil {
			return internalErr(c)
		}
		items = append(items, v)
	}
	if rows.Err() != nil {
		return internalErr(c)
	}
	return c.JSON(fiber.Map{"payouts": items, "counts": counts})
}

// adminGetPayout: GET /api/v1/admin/payouts/:id — full destination
// (account number/name, bank/branch) so the admin can pay manually.
func (s *Service) adminGetPayout(c fiber.Ctx) error {
	id := c.Params("id")
	if !uuidRe.MatchString(id) {
		return notFound(c)
	}
	ctx := c.Context()
	v, err := scanAdminPayout(s.pool.QueryRow(ctx,
		adminPayoutSelect+` where pr.id = $1::uuid`, id))
	if errors.Is(err, pgx.ErrNoRows) {
		return notFound(c)
	}
	if err != nil {
		return internalErr(c)
	}
	var raw []byte
	var email, methodID, ownerID string
	err = s.pool.QueryRow(ctx, `
		select pm.encrypted_payload, u.email, pm.id::text, pm.user_id::text
		from payout_requests pr
		join payout_methods pm on pm.id = pr.payout_method_id
		join users u on u.id = pr.user_id
		where pr.id = $1::uuid`, id).Scan(&raw, &email, &methodID, &ownerID)
	if err != nil {
		return internalErr(c)
	}
	payload, legacy, err := s.decodeMethodPayload(ownerID, raw)
	if err != nil {
		// Wrong/missing key or corrupt row: plain 500, no detail leak.
		return internalErr(c)
	}
	if legacy {
		s.migrateLegacyPayload(ctx, methodID, ownerID, raw, payload)
	}
	v.AccountNumber = payload.AccountNumber
	v.AccountName = payload.AccountName
	v.BankName = payload.BankName
	v.BranchName = payload.BranchName
	v.Email = email
	return c.JSON(fiber.Map{"payout": v})
}

// lockedPayout is the row state a transition needs, read FOR UPDATE.
type lockedPayout struct {
	userID     string
	status     string
	amount     int64
	bdtPoisha  int64
	methodType string
	masked     string
}

func lockPayout(ctx context.Context, tx pgx.Tx, id string) (lockedPayout, error) {
	var v lockedPayout
	err := tx.QueryRow(ctx, `
		select pr.user_id::text, pr.status, pr.vabna_amount, pr.bdt_amount_poisha,
		       pm.method_type, pm.masked_value
		from payout_requests pr
		join payout_methods pm on pm.id = pr.payout_method_id
		where pr.id = $1::uuid for update of pr`, id).
		Scan(&v.userID, &v.status, &v.amount, &v.bdtPoisha, &v.methodType, &v.masked)
	return v, err
}

func invalidState(c fiber.Ctx, message string) error {
	return writeErr(c, fiber.StatusConflict, "invalid_state", message)
}

// adminApprovePayout: POST /api/v1/admin/payouts/:id/approve
// pending -> approved. No money moves (already debited at request).
func (s *Service) adminApprovePayout(c fiber.Ctx) error {
	actor := auth.PrincipalFrom(c)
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

	locked, err := lockPayout(ctx, tx, id)
	if errors.Is(err, pgx.ErrNoRows) {
		return notFound(c)
	}
	if err != nil {
		return internalErr(c)
	}
	if locked.status != "pending" {
		return invalidState(c, "Only a pending payout can be approved")
	}
	if _, err := tx.Exec(ctx, `
		update payout_requests
		set status = 'approved', approved_by = $2::uuid, approved_at = now()
		where id = $1::uuid`, id, actor.ID); err != nil {
		return internalErr(c)
	}
	if err := auditTx(ctx, tx, actor.ID, "payout.approved", "payout_request", id,
		map[string]any{"user_id": locked.userID, "amount_vabna": locked.amount,
			"bdt_amount_poisha": locked.bdtPoisha}); err != nil {
		return internalErr(c)
	}
	if err := notifyPayoutTx(ctx, tx, locked.userID, actor.ID, "payout_approved", "",
		map[string]any{"payout_id": id, "amount_vabna": locked.amount,
			"bdt_amount_poisha": locked.bdtPoisha}); err != nil {
		return internalErr(c)
	}
	updated, err := scanAdminPayout(tx.QueryRow(ctx,
		adminPayoutSelect+` where pr.id = $1::uuid`, id))
	if err != nil {
		return internalErr(c)
	}
	if err := tx.Commit(ctx); err != nil {
		return internalErr(c)
	}
	return c.JSON(fiber.Map{"payout": updated})
}

// adminCompletePayout: POST /api/v1/admin/payouts/:id/complete
// {transaction_id} — approved -> paid after the admin has paid
// manually. The external reference (e.g. bKash TrxID) is required.
// No ledger entry: the debit happened at request time;
// lifetime_withdrawn is credited here. A second complete is 409.
func (s *Service) adminCompletePayout(c fiber.Ctx) error {
	actor := auth.PrincipalFrom(c)
	id := c.Params("id")
	if !uuidRe.MatchString(id) {
		return notFound(c)
	}
	var in struct {
		TransactionID     string `json:"transaction_id"`
		ExternalReference string `json:"external_reference"`
	}
	if !bindJSON(c, &in) {
		return writeErr(c, fiber.StatusBadRequest, "invalid_input", "Invalid JSON body")
	}
	reference := strings.TrimSpace(in.TransactionID)
	if reference == "" {
		reference = strings.TrimSpace(in.ExternalReference)
	}
	if reference == "" {
		return writeErr(c, fiber.StatusBadRequest, "transaction_id_required",
			"The external transaction reference (e.g. bKash TrxID) is required")
	}
	if utf8.RuneCountInString(reference) > 128 {
		return writeErr(c, fiber.StatusBadRequest, "invalid_input",
			"transaction_id is too long")
	}

	ctx := c.Context()
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return internalErr(c)
	}
	defer func() { _ = tx.Rollback(ctx) }()

	locked, err := lockPayout(ctx, tx, id)
	if errors.Is(err, pgx.ErrNoRows) {
		return notFound(c)
	}
	if err != nil {
		return internalErr(c)
	}
	if locked.status != "approved" {
		return invalidState(c, "Only an approved payout can be completed")
	}
	if _, err := tx.Exec(ctx, `
		update payout_requests
		set status = 'paid', paid_at = now(), transaction_id = $2
		where id = $1::uuid`, id, reference); err != nil {
		return internalErr(c)
	}
	if _, err := tx.Exec(ctx, `
		insert into wallets (user_id) values ($1::uuid)
		on conflict (user_id) do nothing`, locked.userID); err != nil {
		return internalErr(c)
	}
	var withdrawn int64
	if err := tx.QueryRow(ctx, `
		select lifetime_withdrawn_vabna from wallets
		where user_id = $1::uuid for update`, locked.userID).Scan(&withdrawn); err != nil {
		return internalErr(c)
	}
	if _, err := tx.Exec(ctx, `
		update wallets
		set lifetime_withdrawn_vabna = lifetime_withdrawn_vabna + $2
		where user_id = $1::uuid`, locked.userID, locked.amount); err != nil {
		return internalErr(c)
	}
	if err := auditTx(ctx, tx, actor.ID, "payout.completed", "payout_request", id,
		map[string]any{"user_id": locked.userID, "amount_vabna": locked.amount,
			"bdt_amount_poisha": locked.bdtPoisha, "transaction_id": reference,
			"method_type": locked.methodType, "masked_value": locked.masked}); err != nil {
		return internalErr(c)
	}
	if err := notifyPayoutTx(ctx, tx, locked.userID, actor.ID, "payout_completed",
		"payout_completed", map[string]any{
			"payout_id": id, "amount": formatTaka(locked.bdtPoisha),
			"amount_vabna": locked.amount, "bdt_amount_poisha": locked.bdtPoisha,
			"transaction_id": reference,
		}); err != nil {
		return internalErr(c)
	}
	updated, err := scanAdminPayout(tx.QueryRow(ctx,
		adminPayoutSelect+` where pr.id = $1::uuid`, id))
	if err != nil {
		return internalErr(c)
	}
	if err := tx.Commit(ctx); err != nil {
		return internalErr(c)
	}
	return c.JSON(fiber.Map{"payout": updated})
}

// adminRejectPayout: POST /api/v1/admin/payouts/:id/reject {reason}
// pending|approved -> rejected, refunding the debit exactly once.
func (s *Service) adminRejectPayout(c fiber.Ctx) error {
	actor := auth.PrincipalFrom(c)
	id := c.Params("id")
	if !uuidRe.MatchString(id) {
		return notFound(c)
	}
	var in struct {
		Reason string `json:"reason"`
	}
	if !bindJSON(c, &in) {
		return writeErr(c, fiber.StatusBadRequest, "invalid_input", "Invalid JSON body")
	}
	reason := strings.TrimSpace(in.Reason)
	if reason == "" {
		return writeErr(c, fiber.StatusBadRequest, "reason_required", "A reason is required")
	}
	if utf8.RuneCountInString(reason) > 500 {
		return writeErr(c, fiber.StatusBadRequest, "invalid_input", "Reason is too long")
	}

	ctx := c.Context()
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return internalErr(c)
	}
	defer func() { _ = tx.Rollback(ctx) }()

	locked, err := lockPayout(ctx, tx, id)
	if errors.Is(err, pgx.ErrNoRows) {
		return notFound(c)
	}
	if err != nil {
		return internalErr(c)
	}
	if locked.status != "pending" && locked.status != "approved" {
		return invalidState(c, "Only a pending or approved payout can be rejected")
	}
	if _, err := tx.Exec(ctx, `
		update payout_requests
		set status = 'rejected', rejected_at = now(), rejection_reason = $2
		where id = $1::uuid`, id, reason); err != nil {
		return internalErr(c)
	}
	if err := refundPayoutTx(ctx, tx, locked.userID, id, locked.amount, actor.ID,
		"Payout rejected: "+reason); err != nil {
		return internalErr(c)
	}
	if err := auditTx(ctx, tx, actor.ID, "payout.rejected", "payout_request", id,
		map[string]any{"user_id": locked.userID, "amount_vabna": locked.amount,
			"bdt_amount_poisha": locked.bdtPoisha, "reason": reason}); err != nil {
		return internalErr(c)
	}
	if err := notifyPayoutTx(ctx, tx, locked.userID, actor.ID, "payout_rejected",
		"payout_rejected", map[string]any{
			"payout_id": id, "amount": formatTaka(locked.bdtPoisha),
			"amount_vabna": locked.amount, "bdt_amount_poisha": locked.bdtPoisha,
			"reason": reason,
		}); err != nil {
		return internalErr(c)
	}
	updated, err := scanAdminPayout(tx.QueryRow(ctx,
		adminPayoutSelect+` where pr.id = $1::uuid`, id))
	if err != nil {
		return internalErr(c)
	}
	if err := tx.Commit(ctx); err != nil {
		return internalErr(c)
	}
	return c.JSON(fiber.Map{"payout": updated})
}
