# MCP OAuth 2.1

GitHub-style authorization for the VaboBD MCP server. An AI client connects
to `https://mcp.vabobd.top/mcp`, discovers the authorization server, and
sends the user to VaboBD itself to log in and approve — exactly like
"Sign in with GitHub" sends you to github.com.

## Flow

```text
AI client                MCP (mcp.vabobd.top)      Backend (api.vabobd.top)     vabobd.top
    |  POST /mcp (no token)      |                          |                       |
    |--------------------------->|  401 + WWW-Authenticate  |                       |
    |  GET /.well-known/oauth-protected-resource            |                       |
    |--------------------------->|  authorization_servers   |                       |
    |  GET /.well-known/oauth-authorization-server          |                       |
    |------------------------------------------------------>|  endpoints            |
    |  POST /oauth/register (dynamic client registration)   |                       |
    |------------------------------------------------------>|  client_id            |
    |  browser: GET /oauth/authorize?client_id&redirect_uri&code_challenge(S256)    |
    |------------------------------------------------------>|  no session?          |
    |  302 vabobd.top/login?next=<authorize URL>             |                       |
    |------------------------------------------------------------------------------>|
    |  login, back to /oauth/authorize, 302 /oauth/consent?request_id=...          |
    |------------------------------------------------------------------------------>|
    |  Allow (admin only)        |                          |  one-time code        |
    |  302 redirect_uri?code&state                          |                       |
    |  POST /oauth/token (code + PKCE verifier)             |                       |
    |------------------------------------------------------>|  access + refresh     |
    |  POST /mcp Bearer <access token>                      |                       |
    |--------------------------->|  validate via internal API (cached 60s)          |
```

## Connecting a client

- **Claude / ChatGPT / Muse custom connector:** add the server URL
  `https://mcp.vabobd.top/mcp` and choose OAuth. Discovery is automatic;
  you will be sent to vabobd.top to log in (if needed) and approve.
- Scopes: `mcp:read` (search/read posts, stats) and `mcp:write`
  (upload images, publish as the official AI account). Write implies read.
- Only an **admin** VaboBD account can approve, because write access
  publishes as the official account. Other accounts see an explanation
  on the consent page and can only deny.

## Security notes

- PKCE S256 is mandatory for every client, public or confidential.
- Redirect URIs must be https (http only for loopback) and match the
  registered URI exactly. Authorization errors are never redirected to
  an unvalidated URI.
- Codes are single-use, live 10 minutes, and burn on any exchange
  attempt. Access tokens live 1 hour; refresh tokens 30 days with
  rotation and reuse detection (reusing a rotated refresh token revokes
  the whole token family).
- Codes, tokens and client secrets are stored as SHA-256 hashes only.
  OAuth tables are RLS deny-all like the rest of the schema.
- Dynamic registration is rate-limited (10/hour/IP). Consent requires
  the session cookie plus the normal CSRF Origin check, and every grant
  is audit-logged.
- The MCP server validates OAuth tokens through the backend internal
  API (`INTERNAL_API_TOKEN`) and caches results for at most 60 seconds,
  so revocation takes effect within a minute.
- Revoke with `POST /oauth/revoke` (access or refresh token).

## Legacy bearer token

The static `MCP_BEARER_TOKEN` still works with full access so existing
connections keep running. Deprecation path: once every client is on
OAuth, remove `MCP_BEARER_TOKEN` from the Manufact environment; the
server then accepts OAuth tokens only. No code change needed.

## Deploy

Migration applies through the Supabase GitHub integration. Backend:
`./infra/deploy.sh pull` on the home server. MCP: Manufact auto-deploys
production from `main` (preview deployments are off). Main web:
Vercel auto-deploys. No new environment variables.
