# Payouts

Roadmap step 14 (REQUIREMENT.md §9). A user with a withdrawable Vabna
balance requests a payout to a saved bKash/Nagad/Rocket/bank method; an
admin approves, pays **manually** from the mobile-banking app or bank,
and marks the request paid with the external transaction reference.
There is no payment-gateway integration and no user-to-user Vabna
transfer in v1.

## Rules (owner decisions, §9.1)

| Rule | Value | Setting key |
| --- | --- | --- |
| Minimum payout, bKash/Nagad/Rocket | 5,000 Vabna | `payout_min_vabna_mobile` |
| Minimum payout, bank | 10,000 Vabna | `payout_min_vabna_bank` |
| Rate | Locked at payout-request time | `exchange_rates` (latest in effect) |
| BDT amount | `floor(vabna × poisha_per_100_vabna / 100)`, integer poisha | enforced by a DB check constraint |
| Open requests | One per user at a time (pending or approved) | partial unique index + wallet row lock |
| Who can request | Anyone with a withdrawable balance (earning itself is Trainer-only upstream) | — |
| Who can approve/pay | Admin only, with confirmed TOTP. Moderators get 403 on **every** payout endpoint, reads included (§4.1: moderators cannot touch money) | — |

Settings and the initial exchange rate were seeded by migration
`20261223000004`. Step 14 adds one migration,
`20261224000007_payouts_cancelled.sql`: the `cancelled` status +
`cancelled_at`, and the one-open-request partial unique index. No new
environment variables.

Rounding: the BDT amount floors to whole poisha, so at most 99/100
poisha of value stays with the platform. This is the formula the
`payout_requests` check constraint has enforced since step 2.

## Flow and money movement

Statuses are the schema's names: `pending` (requested) → `approved` →
`paid` (completed), or `rejected` / `cancelled`.

1. **Request** — `POST /api/v1/me/payouts {method_id, amount_vabna}`.
   In one transaction, under the wallet row lock
   (`SELECT … FOR UPDATE`): checks one-open-request, method ownership,
   minimum for the method type, and `amount ≤ balance_vabna` (the hold/
   pending bucket never counts); locks the current exchange rate;
   inserts the request; **debits the balance immediately**
   (`wallet_ledger` `payout_debit`, −X, idempotency key
   `payout-debit:<request id>`); writes the audit row. Concurrent
   requests serialize on the wallet lock, so they cannot double-spend.
   An optional `Idempotency-Key` header (or `idempotency_key` field)
   makes client retries safe: a replay by the same user returns the
   original request with no second debit.
2. **Approve** — `POST /api/v1/admin/payouts/:id/approve`
   (pending → approved). No money moves. In-app notification to the user.
3. **Pay manually, then complete** —
   `POST /api/v1/admin/payouts/:id/complete {transaction_id}`.
   The admin first sends the money from the bKash/Nagad/Rocket app or
   bank to the destination shown on the admin detail view, then records
   the TrxID/reference here (required, approved → paid). No ledger
   entry — the debit happened at request time;
   `lifetime_withdrawn_vabna` is credited here. Notification +
   `payout_completed` email are queued in the same transaction.
4. **Reject** — `POST /api/v1/admin/payouts/:id/reject {reason}`
   (pending/approved → rejected). The debit is **refunded exactly
   once** (`payout_refund`, +X, idempotency key
   `payout-refund:<request id>`). Notification + `payout_rejected`
   email with the reason.
5. **Cancel** — `POST /api/v1/me/payouts/:id/cancel`, only while
   pending. Same exactly-once refund as rejection.

Finality: approve/complete/reject/cancel on a request in the wrong or
a final state returns **409 `invalid_state`** and changes nothing — no
double refund, no double credit. Every transition is audit-logged in
the same transaction (`payout.requested/approved/completed/rejected/
cancelled`, plus `payout.method_created/updated/deleted`).

Invariant at every step: per wallet and bucket,
`sum(wallet_ledger.amount_vabna) = wallets.<bucket>_vabna`, and
balances never go negative. The integration tests assert this after
each lifecycle.

## Payout methods

`GET/POST /api/v1/me/payout-methods`, `GET/PATCH/DELETE
/api/v1/me/payout-methods/:id` (own methods only; other users' methods
404).

- Types: `bkash | nagad | rocket | bank`. MFS numbers must match
  `01[3-9]` + 8 digits (spaces/hyphens stripped). Bank requires bank
  name, branch name, and a 6–30 char alphanumeric account number.
  Account name is always required. Max 10 active methods per user.
- **Masking**: list responses (user and admin) only ever show the
  masked value — MFS `017•••••678`, bank `••••1234`. The full number
  is returned only on the owner's own detail and on the admin payout
  detail (the admin needs it to pay manually).
- Soft delete (`deleted_at`). A method with an open payout request
  cannot be edited or deleted (409 `method_in_use`), so the
  destination an admin is about to pay cannot change under them.

### Account-data storage — read before real money moves

Per the step-14 owner instruction, method details are stored as a JSON
payload in `payout_methods.encrypted_payload` **without encryption**
for now, to avoid a new deploy-time secret. This is a deliberate,
flagged deviation from REQUIREMENT.md §9.2, which requires encrypted
payout details with `PAYOUT_ENCRYPTION_KEY` (already listed in §15.4).
The column name is kept so the encryption follow-up needs no schema
change: encrypt the same JSON payload (AES-GCM, key from
`PAYOUT_ENCRYPTION_KEY`), decrypt on owner/admin detail reads, and
re-encrypt existing rows. **Do that before payouts carry real money**,
and treat database backups as containing payout account numbers until
then. Masking, admin-only+TOTP access, and audit logging already limit
exposure through the API.

## Admin queue

`GET /api/v1/admin/payouts?status=pending|approved|paid|rejected|cancelled`
(admin-only; masked destinations; per-status counts for tabs; open
queue oldest-first). `GET /api/v1/admin/payouts/:id` returns the full
destination + user email for manual payment.

Admin SPA: **Payout** page (nav visible to admins only) with status
tabs, detail view, approve, complete-with-TrxID, and reject-with-reason.
Main web: `/wallet` gains methods management, the request form (approx
৳ at the current rate, minimum, available balance), and history with
Bangla status labels; pending requests can be cancelled there.

## Manual payment checklist (admin)

1. Open the Payout queue, check the pending request (user, amount,
   locked ৳). Reject with a reason if anything looks wrong — the
   Vabna refunds automatically.
2. Approve. Open **বিস্তারিত** (detail) for the full number/account.
3. Send the exact locked ৳ amount from the bKash/Nagad/Rocket app or
   bank. Double-check the number and account name before sending —
   mobile-banking sends are not reversible.
4. Enter the TrxID/reference and mark **সম্পন্ন** (complete). The user
   gets a notification and email with the TrxID.
5. If the send fails, reject with the reason instead of completing;
   the user can fix their method and request again.
