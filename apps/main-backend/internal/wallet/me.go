package wallet

import (
	"encoding/base64"
	"encoding/json"
	"errors"
	"regexp"
	"strconv"
	"time"

	"github.com/gofiber/fiber/v3"
	"github.com/jackc/pgx/v5"

	"github.com/Seizmann/VaboBD/apps/main-backend/internal/auth"
)

type walletResponse struct {
	BalanceVabna           int64        `json:"balance_vabna"`
	PendingVabna           int64        `json:"pending_vabna"`
	LifetimeEarnedVabna    int64        `json:"lifetime_earned_vabna"`
	LifetimeWithdrawnVabna int64        `json:"lifetime_withdrawn_vabna"`
	IsTrainer              bool         `json:"is_trainer"`
	Rate                   rateResponse `json:"rate"`
	ApproxBalancePoisha    int64        `json:"approx_balance_poisha"`
	ApproxPendingPoisha    int64        `json:"approx_pending_poisha"`
	MinPayoutMobileVabna   int64        `json:"min_payout_mobile_vabna"`
	MinPayoutBankVabna     int64        `json:"min_payout_bank_vabna"`
	VabnaPer1000Views      int64        `json:"vabna_per_1000_views"`
	HoldDays               int64        `json:"hold_days"`
	ValidViewSeconds       int64        `json:"valid_view_seconds"`
}

type rateResponse struct {
	BDTPoishaPer100Vabna int64     `json:"bdt_poisha_per_100_vabna"`
	EffectiveAt          time.Time `json:"effective_at"`
}

// myWallet: GET /api/v1/me/wallet. A missing wallet row reads as zeros
// (rows are auto-created by the first earning credit).
func (s *Service) myWallet(c fiber.Ctx) error {
	p := auth.PrincipalFrom(c)
	ctx := c.Context()
	var balance, pending, earned, withdrawn int64
	err := s.pool.QueryRow(ctx, `
		select balance_vabna, pending_vabna, lifetime_earned_vabna,
		       lifetime_withdrawn_vabna
		from wallets where user_id = $1::uuid`, p.ID).
		Scan(&balance, &pending, &earned, &withdrawn)
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return internalErr(c)
	}
	set := s.settings(ctx)
	rate := s.currentRate(ctx)
	return c.JSON(walletResponse{
		BalanceVabna:           balance,
		PendingVabna:           pending,
		LifetimeEarnedVabna:    earned,
		LifetimeWithdrawnVabna: withdrawn,
		IsTrainer:              p.TrainerStatus == "approved",
		Rate: rateResponse{
			BDTPoishaPer100Vabna: rate.BDTPoishaPer100Vabna,
			EffectiveAt:          rate.EffectiveAt,
		},
		ApproxBalancePoisha:  approxPoisha(balance, rate.BDTPoishaPer100Vabna),
		ApproxPendingPoisha:  approxPoisha(pending, rate.BDTPoishaPer100Vabna),
		MinPayoutMobileVabna: set.MinPayoutMobile,
		MinPayoutBankVabna:   set.MinPayoutBank,
		VabnaPer1000Views:    set.VabnaPer1000Views,
		HoldDays:             set.HoldDays,
		ValidViewSeconds:     set.ValidViewSeconds,
	})
}

// --- cursor pagination (same shape as admin/engagement) ---

type cursor struct {
	Nano int64  `json:"n"`
	ID   string `json:"i"`
}

var uuidRe = regexp.MustCompile(`^[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12}$`)

func encodeCursor(cur cursor) string {
	raw, _ := json.Marshal(cur)
	return base64.RawURLEncoding.EncodeToString(raw)
}

func decodeCursor(raw string) (cursor, error) {
	var cur cursor
	b, err := base64.RawURLEncoding.DecodeString(raw)
	if err != nil || json.Unmarshal(b, &cur) != nil || !uuidRe.MatchString(cur.ID) {
		return cur, errors.New("invalid cursor")
	}
	return cur, nil
}

type ledgerEntry struct {
	ID             string    `json:"id"`
	Bucket         string    `json:"bucket"`
	EntryType      string    `json:"entry_type"`
	AmountVabna    int64     `json:"amount_vabna"`
	Note           string    `json:"note"`
	EarningDailyID *string   `json:"earning_daily_id"`
	CreatedAt      time.Time `json:"created_at"`
}

// myLedger: GET /api/v1/me/wallet/ledger, newest first, cursor paginated.
func (s *Service) myLedger(c fiber.Ctx) error {
	p := auth.PrincipalFrom(c)
	limit := clampLimit(c.Query("limit"), 20)
	var cur *cursor
	if raw := c.Query("cursor"); raw != "" {
		decoded, err := decodeCursor(raw)
		if err != nil {
			return writeErr(c, fiber.StatusBadRequest, "invalid_cursor", "Invalid cursor")
		}
		cur = &decoded
	}
	args := []any{p.ID}
	where := "wallet_user_id = $1::uuid"
	if cur != nil {
		args = append(args, time.Unix(0, cur.Nano).UTC(), cur.ID)
		where += " and (created_at, id) < ($2, $3::uuid)"
	}
	args = append(args, limit+1)
	rows, err := s.pool.Query(c.Context(), `
		select id::text, bucket, entry_type, amount_vabna, note,
		       earning_daily_id::text, created_at
		from wallet_ledger where `+where+`
		order by created_at desc, id desc
		limit $`+strconv.Itoa(len(args)), args...)
	if err != nil {
		return internalErr(c)
	}
	defer rows.Close()
	items := []ledgerEntry{}
	for rows.Next() {
		var v ledgerEntry
		if err := rows.Scan(&v.ID, &v.Bucket, &v.EntryType, &v.AmountVabna,
			&v.Note, &v.EarningDailyID, &v.CreatedAt); err != nil {
			return internalErr(c)
		}
		items = append(items, v)
	}
	if rows.Err() != nil {
		return internalErr(c)
	}
	next := ""
	if len(items) > limit {
		last := items[limit-1]
		items = items[:limit]
		next = encodeCursor(cursor{Nano: last.CreatedAt.UnixNano(), ID: last.ID})
	}
	return c.JSON(fiber.Map{"entries": items, "next_cursor": next})
}

type earningRow struct {
	ID           string     `json:"id"`
	PostID       string     `json:"post_id"`
	PostTitle    string     `json:"post_title"`
	PostSlug     string     `json:"post_slug"`
	Day          string     `json:"day"`
	ValidViews   int64      `json:"valid_views"`
	RatePer1000  int64      `json:"rate_vabna_per_1000_views"`
	AmountVabna  int64      `json:"amount_vabna"`
	Status       string     `json:"status"`
	RemainderOut int64      `json:"remainder_out"`
	ApprovedAt   *time.Time `json:"approved_at"`
}

// myEarning: GET /api/v1/me/earning — recent daily earning rows plus
// all-time totals by status.
func (s *Service) myEarning(c fiber.Ctx) error {
	p := auth.PrincipalFrom(c)
	ctx := c.Context()
	limit := clampLimit(c.Query("limit"), 30)

	rows, err := s.pool.Query(ctx, `
		select ed.id::text, ed.post_id::text, p.title, p.slug, ed.day,
		       ed.valid_views, ed.rate_vabna_per_1000_views, ed.amount_vabna,
		       ed.status, ed.remainder_out, ed.approved_at
		from earning_daily ed
		join posts p on p.id = ed.post_id
		where ed.author_id = $1::uuid
		order by ed.day desc, ed.created_at desc
		limit $2`, p.ID, limit)
	if err != nil {
		return internalErr(c)
	}
	defer rows.Close()
	items := []earningRow{}
	for rows.Next() {
		var v earningRow
		var day time.Time
		if err := rows.Scan(&v.ID, &v.PostID, &v.PostTitle, &v.PostSlug, &day,
			&v.ValidViews, &v.RatePer1000, &v.AmountVabna, &v.Status,
			&v.RemainderOut, &v.ApprovedAt); err != nil {
			return internalErr(c)
		}
		v.Day = day.Format("2006-01-02")
		items = append(items, v)
	}
	if rows.Err() != nil {
		return internalErr(c)
	}

	var validViews, pending, approved, reversed int64
	err = s.pool.QueryRow(ctx, `
		select coalesce(sum(valid_views), 0),
		       coalesce(sum(amount_vabna) filter (where status = 'pending'), 0),
		       coalesce(sum(amount_vabna) filter (where status = 'approved'), 0),
		       coalesce(sum(amount_vabna) filter (where status = 'reversed'), 0)
		from earning_daily where author_id = $1::uuid`, p.ID).
		Scan(&validViews, &pending, &approved, &reversed)
	if err != nil {
		return internalErr(c)
	}
	return c.JSON(fiber.Map{
		"earning": items,
		"totals": fiber.Map{
			"valid_views":    validViews,
			"pending_vabna":  pending,
			"approved_vabna": approved,
			"reversed_vabna": reversed,
		},
	})
}
