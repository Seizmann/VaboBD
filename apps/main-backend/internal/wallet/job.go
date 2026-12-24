package wallet

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"time"

	"github.com/jackc/pgx/v5"
)

// Earning job (in-process, like the email worker): hourly plus a startup
// catch-up run. A session advisory lock makes concurrent instances safe;
// every money movement is additionally idempotent by unique constraint
// (earning_daily post+day, wallet_ledger idempotency_key, status gate
// under row lock), so a rerun can never double-credit.
const (
	jobInterval    = time.Hour
	jobBatchSize   = 500
	jobMaxBatches  = 100
	advisoryKeyOne = 727001 // arbitrary stable pair identifying this job
	advisoryKeyTwo = 13     // roadmap step 13
)

// Run processes immediately (catch-up) then hourly until ctx is cancelled.
func (s *Service) Run(ctx context.Context) {
	s.logger.Info("wallet earning job started")
	ticker := time.NewTicker(jobInterval)
	defer ticker.Stop()
	for {
		if err := s.ProcessOnce(ctx); err != nil && ctx.Err() == nil {
			s.logger.Error("wallet earning job cycle failed",
				slog.String("error", err.Error()))
		}
		select {
		case <-ctx.Done():
			s.logger.Info("wallet earning job stopped")
			return
		case <-ticker.C:
		}
	}
}

// earningAmount is the schema formula: amount and remainder_out from
// valid views, the per-1000 rate, and yesterday's carried remainder.
// 19 views at 50/1000 -> 0 Vabna, remainder 950; one more view next
// day -> (50+950)/1000 = 1 Vabna, remainder 0.
func earningAmount(validViews, ratePer1000, remainderIn int64) (amount, remainderOut int64) {
	total := validViews*ratePer1000 + remainderIn
	return total / 1000, total % 1000
}

// holdEligible reports whether a pending earning day may leave hold:
// day <= today(Dhaka) - holdDays.
func holdEligible(day, today time.Time, holdDays int64) bool {
	cutoff := today.AddDate(0, 0, -clampDays(holdDays))
	return !day.After(cutoff)
}

// clampDays bounds a settings day count before int conversion
// (settings are admin input; 10 years is beyond any sane hold).
func clampDays(days int64) int {
	if days < 0 {
		return 0
	}
	if days > 3650 {
		return 3650
	}
	return int(days)
}

// ProcessOnce runs one earning + hold-release cycle. Exported for tests.
// It is a no-op (nil) when another instance holds the advisory lock.
func (s *Service) ProcessOnce(ctx context.Context) error {
	conn, err := s.pool.Acquire(ctx)
	if err != nil {
		return err
	}
	defer conn.Release()

	var locked bool
	if err := conn.QueryRow(ctx,
		`select pg_try_advisory_lock($1, $2)`, advisoryKeyOne, advisoryKeyTwo).
		Scan(&locked); err != nil {
		return err
	}
	if !locked {
		return nil
	}
	defer func() {
		_, _ = conn.Exec(context.Background(),
			`select pg_advisory_unlock($1, $2)`, advisoryKeyOne, advisoryKeyTwo)
	}()

	set := s.settings(ctx)
	today := dhakaDay(s.now())
	var errs []error
	if err := s.processEarningDays(ctx, set, today); err != nil {
		errs = append(errs, err)
	}
	if err := s.processHoldReleases(ctx, set, today); err != nil {
		errs = append(errs, err)
	}
	return errors.Join(errs...)
}

type earningCandidate struct {
	PostID     string
	AuthorID   string
	Day        time.Time
	ValidViews int64
}

// processEarningDays creates earning_daily rows for completed Dhaka days
// (day < today) that have valid views and no row yet, oldest first so
// the remainder chain is built in day order per post. Validity was
// gated at ping time (trainer + published then), so a post hidden or a
// badge revoked afterwards still gets its pending row — the hold
// release reverses it if the post is no longer published (§9.2).
func (s *Service) processEarningDays(ctx context.Context, set walletSettings, today time.Time) error {
	var errs []error
	for batch := 0; batch < jobMaxBatches; batch++ {
		rows, err := s.pool.Query(ctx, `
			select pev.post_id::text, p.author_id::text, pev.view_date,
			       count(*) filter (where pev.is_valid)
			from post_earning_views pev
			join posts p on p.id = pev.post_id
			where pev.view_date < $1::date
			  and not exists (
			    select 1 from earning_daily ed
			    where ed.post_id = pev.post_id and ed.day = pev.view_date)
			  and not exists (
			    -- A later day already processed: the remainder chain
			    -- cannot be rebuilt backwards, so leave it (cannot
			    -- happen from live pings; view_date is the ping day).
			    select 1 from earning_daily ed
			    where ed.post_id = pev.post_id and ed.day > pev.view_date)
			group by pev.post_id, p.author_id, pev.view_date
			having count(*) filter (where pev.is_valid) > 0
			order by pev.view_date asc, pev.post_id asc
			limit $2`, today, jobBatchSize)
		if err != nil {
			return errors.Join(append(errs, err)...)
		}
		var candidates []earningCandidate
		for rows.Next() {
			var cand earningCandidate
			if err := rows.Scan(&cand.PostID, &cand.AuthorID, &cand.Day, &cand.ValidViews); err != nil {
				rows.Close()
				return errors.Join(append(errs, err)...)
			}
			candidates = append(candidates, cand)
		}
		rows.Close()
		if err := rows.Err(); err != nil {
			return errors.Join(append(errs, err)...)
		}
		if len(candidates) == 0 {
			break
		}
		for _, cand := range candidates {
			if err := s.creditEarningDay(ctx, cand, set); err != nil && !errors.Is(err, errSkip) {
				errs = append(errs, fmt.Errorf("earning %s %s: %w",
					cand.PostID, cand.Day.Format("2006-01-02"), err))
			}
		}
		if len(candidates) < jobBatchSize {
			break
		}
	}
	return errors.Join(errs...)
}

// creditEarningDay inserts one earning_daily row and, when amount > 0,
// the pending ledger credit + wallet update — all in one transaction.
// Amount 0 still records the row (remainder chain) with no ledger entry
// (wallet_ledger.amount_vabna <> 0).
func (s *Service) creditEarningDay(ctx context.Context, cand earningCandidate, set walletSettings) error {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback(ctx) }()

	var remainderIn int64
	err = tx.QueryRow(ctx, `
		select remainder_out from earning_daily
		where post_id = $1::uuid and day < $2::date
		order by day desc limit 1`, cand.PostID, cand.Day).Scan(&remainderIn)
	if errors.Is(err, pgx.ErrNoRows) {
		remainderIn = 0
	} else if err != nil {
		return err
	}
	amount, remainderOut := earningAmount(cand.ValidViews, set.VabnaPer1000Views, remainderIn)

	var earningID string
	err = tx.QueryRow(ctx, `
		insert into earning_daily
		  (post_id, author_id, day, valid_views, rate_vabna_per_1000_views,
		   remainder_in, remainder_out, amount_vabna, status)
		values ($1::uuid, $2::uuid, $3::date, $4, $5, $6, $7, $8, 'pending')
		on conflict (post_id, day) do nothing
		returning id::text`,
		cand.PostID, cand.AuthorID, cand.Day, cand.ValidViews,
		set.VabnaPer1000Views, remainderIn, remainderOut, amount).Scan(&earningID)
	if errors.Is(err, pgx.ErrNoRows) {
		return errSkip // already processed by a concurrent run
	}
	if err != nil {
		return err
	}

	if amount > 0 {
		if _, err := tx.Exec(ctx, `
			insert into wallets (user_id) values ($1::uuid)
			on conflict (user_id) do nothing`, cand.AuthorID); err != nil {
			return err
		}
		var ledgerID string
		err = tx.QueryRow(ctx, `
			insert into wallet_ledger
			  (wallet_user_id, bucket, entry_type, amount_vabna,
			   idempotency_key, earning_daily_id, note)
			values ($1::uuid, 'pending', 'earning', $2, $3, $4::uuid, $5)
			on conflict (idempotency_key) do nothing
			returning id::text`,
			cand.AuthorID, amount, "earning:"+earningID, earningID,
			"Earning "+cand.Day.Format("2006-01-02")).Scan(&ledgerID)
		if errors.Is(err, pgx.ErrNoRows) {
			return errSkip
		}
		if err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `
			update wallets
			set pending_vabna = pending_vabna + $2,
			    lifetime_earned_vabna = lifetime_earned_vabna + $2,
			    updated_at = now()
			where user_id = $1::uuid`, cand.AuthorID, amount); err != nil {
			return err
		}
	}
	return tx.Commit(ctx)
}

// processHoldReleases approves or reverses pending earning rows whose
// hold has elapsed, oldest first.
func (s *Service) processHoldReleases(ctx context.Context, set walletSettings, today time.Time) error {
	cutoff := today.AddDate(0, 0, -clampDays(set.HoldDays))
	var errs []error
	for batch := 0; batch < jobMaxBatches; batch++ {
		rows, err := s.pool.Query(ctx, `
			select id::text from earning_daily
			where status = 'pending' and day <= $1::date
			order by day asc, id asc
			limit $2`, cutoff, jobBatchSize)
		if err != nil {
			return errors.Join(append(errs, err)...)
		}
		var ids []string
		for rows.Next() {
			var id string
			if err := rows.Scan(&id); err != nil {
				rows.Close()
				return errors.Join(append(errs, err)...)
			}
			ids = append(ids, id)
		}
		rows.Close()
		if err := rows.Err(); err != nil {
			return errors.Join(append(errs, err)...)
		}
		if len(ids) == 0 {
			break
		}
		progressed := false
		for _, id := range ids {
			err := s.releaseHold(ctx, id)
			if errors.Is(err, errSkip) {
				continue
			}
			if err != nil {
				errs = append(errs, fmt.Errorf("hold release %s: %w", id, err))
				continue
			}
			progressed = true
		}
		if len(ids) < jobBatchSize || !progressed {
			break
		}
	}
	return errors.Join(errs...)
}

// releaseHold settles one pending earning_daily row in one transaction:
// post still published -> approved + two hold_release legs
// (pending -X, balance +X); post hidden/deleted/rejected (any
// non-published state) -> reversed + earning_reversal of the original
// credit. Amount 0 rows only change status (no ledger rows allowed).
//
// Note: the wallet_ledger bucket/source contract (migration
// 20261223000003) requires earning_daily_id IS NULL for hold_release,
// so the link lives in the idempotency key and note instead.
func (s *Service) releaseHold(ctx context.Context, earningID string) error {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback(ctx) }()

	var authorID, status, postStatus string
	var amount int64
	var postDeleted bool
	err = tx.QueryRow(ctx, `
		select ed.author_id::text, ed.status, ed.amount_vabna,
		       p.status, p.deleted_at is not null
		from earning_daily ed
		join posts p on p.id = ed.post_id
		where ed.id = $1::uuid
		for update of ed`, earningID).
		Scan(&authorID, &status, &amount, &postStatus, &postDeleted)
	if errors.Is(err, pgx.ErrNoRows) {
		return errSkip
	}
	if err != nil {
		return err
	}
	if status != "pending" {
		return errSkip // settled by a concurrent run
	}

	if postStatus != "published" || postDeleted {
		if amount > 0 {
			var originalID string
			err = tx.QueryRow(ctx, `
				select id::text from wallet_ledger
				where idempotency_key = $1`, "earning:"+earningID).Scan(&originalID)
			if err != nil {
				return fmt.Errorf("original earning entry missing: %w", err)
			}
			var reversalID string
			err = tx.QueryRow(ctx, `
				insert into wallet_ledger
				  (wallet_user_id, bucket, entry_type, amount_vabna,
				   idempotency_key, reverses_entry_id, earning_daily_id, note)
				values ($1::uuid, 'pending', 'earning_reversal', $2, $3,
				        $4::uuid, $5::uuid, 'Post no longer published at hold release')
				on conflict (idempotency_key) do nothing
				returning id::text`,
				authorID, -amount, "reversal:"+earningID, originalID, earningID).
				Scan(&reversalID)
			if errors.Is(err, pgx.ErrNoRows) {
				return errSkip
			}
			if err != nil {
				return err
			}
			if _, err := tx.Exec(ctx, `
				update wallets
				set pending_vabna = pending_vabna - $2,
				    lifetime_earned_vabna = lifetime_earned_vabna - $2,
				    updated_at = now()
				where user_id = $1::uuid`, authorID, amount); err != nil {
				return err
			}
		}
		if _, err := tx.Exec(ctx, `
			update earning_daily
			set status = 'reversed', reversal_reason = 'post_not_published',
			    updated_at = now()
			where id = $1::uuid`, earningID); err != nil {
			return err
		}
		return tx.Commit(ctx)
	}

	if amount > 0 {
		legs := []struct {
			bucket string
			amount int64
			key    string
		}{
			{"pending", -amount, "hold:" + earningID + ":pending"},
			{"balance", amount, "hold:" + earningID + ":balance"},
		}
		for _, leg := range legs {
			var legID string
			err = tx.QueryRow(ctx, `
				insert into wallet_ledger
				  (wallet_user_id, bucket, entry_type, amount_vabna,
				   idempotency_key, note)
				values ($1::uuid, $2, 'hold_release', $3, $4, $5)
				on conflict (idempotency_key) do nothing
				returning id::text`,
				authorID, leg.bucket, leg.amount, leg.key,
				"Hold release earning_daily:"+earningID).Scan(&legID)
			if errors.Is(err, pgx.ErrNoRows) {
				return errSkip
			}
			if err != nil {
				return err
			}
		}
		if _, err := tx.Exec(ctx, `
			update wallets
			set pending_vabna = pending_vabna - $2,
			    balance_vabna = balance_vabna + $2,
			    updated_at = now()
			where user_id = $1::uuid`, authorID, amount); err != nil {
			return err
		}
	}
	if _, err := tx.Exec(ctx, `
		update earning_daily
		set status = 'approved', approved_at = now(), updated_at = now()
		where id = $1::uuid`, earningID); err != nil {
		return err
	}
	return tx.Commit(ctx)
}
