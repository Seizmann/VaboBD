-- VaboBD — roadmap step 14 (payouts): user-cancelled state + one open
-- payout request per user, enforced by the database.
--
-- payout_requests shipped in 20261223000003 with statuses
-- pending/approved/paid/rejected. Step 14 adds 'cancelled' (user cancels
-- while pending; the debited Vabna is refunded through wallet_ledger).
-- No reference data changes: payout_min_vabna_mobile (5000) /
-- payout_min_vabna_bank (10000) settings and the initial exchange rate
-- were already seeded by 20261223000004.

set search_path = public, extensions;

alter table public.payout_requests
  drop constraint payout_requests_status_check;

alter table public.payout_requests
  add constraint payout_requests_status_check
  check (status in ('pending', 'approved', 'paid', 'rejected', 'cancelled'));

alter table public.payout_requests
  add column cancelled_at timestamptz;

alter table public.payout_requests
  add constraint payout_requests_cancelled_at_check
  check (status <> 'cancelled' or cancelled_at is not null);

-- At most one open (pending/approved) request per user. The backend also
-- checks under the wallet row lock; this index is the hard guarantee so
-- concurrent requests can never both debit.
create unique index payout_requests_one_open_per_user_idx
  on public.payout_requests (user_id)
  where status in ('pending', 'approved');
