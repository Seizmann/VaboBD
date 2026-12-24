# Email (Brevo)

Transactional email only (REQUIREMENT.md §11) — no marketing/newsletter.
Producers enqueue rows into `email_outbox`; a worker inside the backend
process renders Bangla templates and sends through Brevo. Provider
downtime never loses mail.

## Brevo setup (owner, one-time)

1. Brevo dashboard → Settings → Senders, Domains & Dedicated IPs →
   Domains → add `vabobd.top`, add the DKIM/DMARC DNS records it shows in
   Cloudflare, wait for verification.
2. Sender: `no-reply@vabobd.top` (domain verified ⇒ no separate check).
3. Settings → SMTP & API → API Keys → generate a **new** key named
   `vabobd-blog`. Never reuse old keys, never paste the key in chat/PRs.
4. Home server `.env`: `BREVO_API_KEY=<key>` (optionally `EMAIL_FROM`,
   `EMAIL_FROM_NAME`), then `./infra/deploy.sh pull`.

Free plan: 300 emails/day — enough for launch.

## Env

| Var | Required | Default |
| --- | --- | --- |
| `BREVO_API_KEY` | no — absent disables the worker, mail stays `queued` | — |
| `EMAIL_FROM` | no | `no-reply@vabobd.top` |
| `EMAIL_FROM_NAME` | no | `VaboBD.top` |

## How it works

- Worker polls every 15s, claims up to 20 due rows with
  `FOR UPDATE SKIP LOCKED` (status `sending`), sends via
  `POST https://api.brevo.com/v3/smtp/email`, marks `sent` with
  `provider_message_id` + `sent_at`, and **purges `token`/`link` from the
  stored payload** after a successful send.
- Failures: `attempts` increments, exponential backoff 1m, 2m, 4m, …
  capped at 6h, give up (`failed`) after 8 attempts (~a day of outage).
  Brevo 4xx (except 408/429), unknown templates, and missing payload
  fields fail immediately — retrying cannot fix them. `last_error` never
  contains the API key.
- Rows stuck in `sending` for over 10 minutes (crash mid-send) are
  requeued automatically.
- Auth links are rebuilt from the first `ALLOWED_ORIGINS` origin at send
  time, so a stale/localhost link in an old payload can never reach a
  user. In production that is `https://vabobd.top/...`.
- Single backend instance is assumed; `SKIP LOCKED` keeps claiming safe
  regardless. Admin outbox viewer: admin SPA → system/email queue
  (payload token/link redacted there too).

## Templates

| Template | Trigger |
| --- | --- |
| `email_verification` | signup, resend verification |
| `password_reset` | forgot password |
| `post_approved` / `post_rejected` | moderation approve/reject (reason included) |
| `trainer_approved` / `trainer_rejected` | trainer application review, direct badge grant |
| `security_alert` | password changed (reset or change; new-device login alert deferred) |
| `payout_completed` | template ready; producer lands with payouts (step 14) |

Plain text + simple HTML (cream/green branding), no tracking pixels.
User-controlled values (post title, rejection reason) are HTML-escaped.

## Test it

1. Deploy with `BREVO_API_KEY` set; backend log shows `email worker started`.
2. Sign up with a fresh address on vabobd.top → verification email should
   arrive within ~15s. Click the link → account verified.
3. Admin SPA email queue shows the row `sent` with a provider message ID
   and the token purged from the payload.
