package wallet

import (
	"strings"
	"time"
	"unicode/utf8"

	"github.com/gofiber/fiber/v3"

	"github.com/Seizmann/VaboBD/apps/main-backend/internal/auth"
)

// Admin wallet API (§13 pattern): staff + confirmed TOTP for reads
// (moderators read-only), admin-only for the exchange-rate change,
// audit_log row in the same transaction as the rate insert.

type topEarner struct {
	UserID              string `json:"user_id"`
	Username            string `json:"username"`
	DisplayName         string `json:"display_name"`
	BalanceVabna        int64  `json:"balance_vabna"`
	PendingVabna        int64  `json:"pending_vabna"`
	LifetimeEarnedVabna int64  `json:"lifetime_earned_vabna"`
}

type adminLedgerEntry struct {
	ledgerEntry
	WalletUserID string `json:"wallet_user_id"`
	Username     string `json:"username"`
}

// adminOverview: GET /api/v1/admin/wallet/overview
func (s *Service) adminOverview(c fiber.Ctx) error {
	ctx := c.Context()
	var wallets, balance, pending, earned, withdrawn int64
	err := s.pool.QueryRow(ctx, `
		select count(*), coalesce(sum(balance_vabna), 0),
		       coalesce(sum(pending_vabna), 0),
		       coalesce(sum(lifetime_earned_vabna), 0),
		       coalesce(sum(lifetime_withdrawn_vabna), 0)
		from wallets`).Scan(&wallets, &balance, &pending, &earned, &withdrawn)
	if err != nil {
		return internalErr(c)
	}
	var earningPendingCount, earningPendingVabna, earningApprovedVabna, earningReversedVabna, validViewsTotal int64
	err = s.pool.QueryRow(ctx, `
		select count(*) filter (where status = 'pending'),
		       coalesce(sum(amount_vabna) filter (where status = 'pending'), 0),
		       coalesce(sum(amount_vabna) filter (where status = 'approved'), 0),
		       coalesce(sum(amount_vabna) filter (where status = 'reversed'), 0),
		       coalesce(sum(valid_views), 0)
		from earning_daily`).Scan(&earningPendingCount, &earningPendingVabna,
		&earningApprovedVabna, &earningReversedVabna, &validViewsTotal)
	if err != nil {
		return internalErr(c)
	}

	top := []topEarner{}
	rows, err := s.pool.Query(ctx, `
		select w.user_id::text, coalesce(p.username, ''), coalesce(p.display_name, ''),
		       w.balance_vabna, w.pending_vabna, w.lifetime_earned_vabna
		from wallets w
		left join profiles p on p.user_id = w.user_id
		order by w.lifetime_earned_vabna desc, w.user_id asc
		limit 10`)
	if err != nil {
		return internalErr(c)
	}
	for rows.Next() {
		var v topEarner
		if err := rows.Scan(&v.UserID, &v.Username, &v.DisplayName,
			&v.BalanceVabna, &v.PendingVabna, &v.LifetimeEarnedVabna); err != nil {
			rows.Close()
			return internalErr(c)
		}
		top = append(top, v)
	}
	rows.Close()
	if rows.Err() != nil {
		return internalErr(c)
	}

	recent := []adminLedgerEntry{}
	rows, err = s.pool.Query(ctx, `
		select l.id::text, l.bucket, l.entry_type, l.amount_vabna, l.note,
		       l.earning_daily_id::text, l.created_at,
		       l.wallet_user_id::text, coalesce(p.username, '')
		from wallet_ledger l
		left join profiles p on p.user_id = l.wallet_user_id
		order by l.created_at desc, l.id desc
		limit 20`)
	if err != nil {
		return internalErr(c)
	}
	for rows.Next() {
		var v adminLedgerEntry
		if err := rows.Scan(&v.ID, &v.Bucket, &v.EntryType, &v.AmountVabna,
			&v.Note, &v.EarningDailyID, &v.CreatedAt,
			&v.WalletUserID, &v.Username); err != nil {
			rows.Close()
			return internalErr(c)
		}
		recent = append(recent, v)
	}
	rows.Close()
	if rows.Err() != nil {
		return internalErr(c)
	}

	set := s.settings(ctx)
	rate := s.currentRate(ctx)
	return c.JSON(fiber.Map{
		"totals": fiber.Map{
			"wallets":                  wallets,
			"balance_vabna":            balance,
			"pending_vabna":            pending,
			"lifetime_earned_vabna":    earned,
			"lifetime_withdrawn_vabna": withdrawn,
			"earning_pending_count":    earningPendingCount,
			"earning_pending_vabna":    earningPendingVabna,
			"earning_approved_vabna":   earningApprovedVabna,
			"earning_reversed_vabna":   earningReversedVabna,
			"valid_views_total":        validViewsTotal,
		},
		"rate": fiber.Map{
			"bdt_poisha_per_100_vabna": rate.BDTPoishaPer100Vabna,
			"effective_at":             rate.EffectiveAt,
		},
		"settings": fiber.Map{
			"vabna_per_1000_views":    set.VabnaPer1000Views,
			"hold_days":               set.HoldDays,
			"valid_view_seconds":      set.ValidViewSeconds,
			"min_payout_mobile_vabna": set.MinPayoutMobile,
			"min_payout_bank_vabna":   set.MinPayoutBank,
		},
		"top_earners":   top,
		"recent_ledger": recent,
	})
}

// adminRateHistory: GET /api/v1/admin/wallet/exchange-rates (staff read)
func (s *Service) adminRateHistory(c fiber.Ctx) error {
	limit := clampLimit(c.Query("limit"), 50)
	rows, err := s.pool.Query(c.Context(), `
		select r.id::text, r.bdt_poisha_per_100_vabna, r.effective_at,
		       r.created_by::text, p.username, r.reason, r.created_at
		from exchange_rates r
		left join profiles p on p.user_id = r.created_by
		order by r.effective_at desc, r.created_at desc
		limit $1`, limit)
	if err != nil {
		return internalErr(c)
	}
	defer rows.Close()
	items := []exchangeRate{}
	for rows.Next() {
		var v exchangeRate
		if err := rows.Scan(&v.ID, &v.BDTPoishaPer100Vabna, &v.EffectiveAt,
			&v.CreatedBy, &v.CreatedByUsername, &v.Reason, &v.CreatedAt); err != nil {
			return internalErr(c)
		}
		items = append(items, v)
	}
	if rows.Err() != nil {
		return internalErr(c)
	}
	return c.JSON(fiber.Map{"exchange_rates": items})
}

// adminSetRate: POST /api/v1/admin/wallet/exchange-rate (admin only).
// Inserts a new append-only row effective now — forward-only by
// construction; no past row is ever edited.
func (s *Service) adminSetRate(c fiber.Ctx) error {
	actor := auth.PrincipalFrom(c)
	var in struct {
		BDTPoishaPer100Vabna int64  `json:"bdt_poisha_per_100_vabna"`
		Reason               string `json:"reason"`
	}
	if !bindJSON(c, &in) {
		return writeErr(c, fiber.StatusBadRequest, "invalid_input", "Invalid JSON body")
	}
	in.Reason = strings.TrimSpace(in.Reason)
	if in.BDTPoishaPer100Vabna <= 0 || in.BDTPoishaPer100Vabna > 10000000 {
		return writeErr(c, fiber.StatusBadRequest, "invalid_input",
			"bdt_poisha_per_100_vabna must be between 1 and 10000000")
	}
	if in.Reason == "" {
		return writeErr(c, fiber.StatusBadRequest, "reason_required", "A reason is required")
	}
	if utf8.RuneCountInString(in.Reason) > 500 {
		return writeErr(c, fiber.StatusBadRequest, "invalid_input", "Reason is too long")
	}

	ctx := c.Context()
	previous := s.currentRate(ctx)
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return internalErr(c)
	}
	defer func() { _ = tx.Rollback(ctx) }()

	var created exchangeRate
	err = tx.QueryRow(ctx, `
		insert into exchange_rates (bdt_poisha_per_100_vabna, effective_at, created_by, reason)
		values ($1, now(), $2::uuid, $3)
		returning id::text, bdt_poisha_per_100_vabna, effective_at, reason, created_at`,
		in.BDTPoishaPer100Vabna, actor.ID, in.Reason).
		Scan(&created.ID, &created.BDTPoishaPer100Vabna, &created.EffectiveAt,
			&created.Reason, &created.CreatedAt)
	if err != nil {
		return internalErr(c)
	}
	if err := auditTx(ctx, tx, actor.ID, "wallet.exchange_rate_changed",
		"exchange_rate", created.ID, map[string]any{
			"from_poisha_per_100_vabna": previous.BDTPoishaPer100Vabna,
			"to_poisha_per_100_vabna":   created.BDTPoishaPer100Vabna,
			"reason":                    in.Reason,
			"effective_at":              created.EffectiveAt.Format(time.RFC3339),
		}); err != nil {
		return internalErr(c)
	}
	if err := tx.Commit(ctx); err != nil {
		return internalErr(c)
	}
	return c.Status(fiber.StatusCreated).JSON(fiber.Map{"exchange_rate": created})
}
