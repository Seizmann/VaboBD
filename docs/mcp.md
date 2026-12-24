# MCP server and AI publishing (step 15)

`apps/mcp` is a TypeScript MCP server (streamable HTTP, stateless) deployed
on Manufact at `mcp.vabobd.top`. It holds **no database credentials**: reads
use the public API, writes use the backend internal API
(`/api/v1/internal/*`) authenticated with `INTERNAL_API_TOKEN`, acting as
the official AI account. Wallet, payouts, rates, bans and deleting others'
posts are unreachable through MCP.

AI posts publish **directly** with the small AI label (owner decision).
Safeguards in the backend: featured image required, duplicate-title check,
valid category, `ai_daily_post_limit` setting (default 3, Asia/Dhaka day),
`mcp_publishing_enabled` emergency switch (admin Settings page), audit log
entry per AI post/upload. One-click hide: admin/moderation hide works on AI
posts like any other.

## Tools

`search_posts`, `list_posts`, `get_post`, `list_categories`, `list_tags`,
`get_stats` (read-only), `upload_image` (base64, ≤10 MB, purpose
featured/inline/avatar — same pipeline as users: WebP, metadata stripped,
featured = 1200×630), `create_post` (animated blocks from
`packages/blocks`; no raw HTML). A `skill://publish-blog-post` resource
describes the publishing workflow.

## Auth (v1 default, flagged)

MCP client → server: bearer token `MCP_BEARER_TOKEN` (constant-time
compare; unset = `/mcp` returns 503). Server → backend:
`INTERNAL_API_TOKEN` (unset on backend = internal API 503). OAuth with
`mcp:read`/`mcp:write` scopes (REQUIREMENT §12 [DEFAULT]) is a follow-up
before any public connector listing; the bearer token must stay private.

## Owner setup

1. **Official AI account**: register on vabobd.top (e.g. username
   `vabobd`), verify email, then in Supabase SQL:
   `update public.users set is_official = true where email = '<email>';`
   Optionally pin it with `OFFICIAL_AI_USERNAME=vabobd` in the server `.env`.
2. **Tokens**: generate two different secrets, e.g.
   `openssl rand -hex 32` each.
   - Home server `.env`: `INTERNAL_API_TOKEN=<secret A>` (+ optional
     `OFFICIAL_AI_USERNAME`), then `./infra/deploy.sh pull`.
   - Manufact env: `INTERNAL_API_TOKEN=<secret A>`,
     `MCP_BEARER_TOKEN=<secret B>`,
     `BACKEND_INTERNAL_API_URL=https://api.vabobd.top`.
3. **Manufact project**: new project from `Seizmann/VaboBD`, root
   `apps/mcp`, Dockerfile `apps/mcp/Dockerfile` (build context = repo
   root), port 8080 (or set `PORT`). Domain `mcp.vabobd.top`
   (Cloudflare DNS record as Manufact instructs).
4. **Connect a client**: MCP URL `https://mcp.vabobd.top/mcp` with header
   `Authorization: Bearer <secret B>`.
5. **Test**: `get_stats`, then `upload_image` (featured) + `create_post`;
   the post appears immediately with the AI label. Admin Settings can
   lower `ai_daily_post_limit` or flip `mcp_publishing_enabled` off.

Health: `GET /healthz` on the MCP server (no auth).
