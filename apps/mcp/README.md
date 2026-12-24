<div align="center">

# VaboBD MCP Server

A Model Context Protocol server that lets AI clients read and publish on VaboBD.

**Live:** [mcp.vabobd.top](https://mcp.vabobd.top) · **Monorepo:** [VaboBD root README](../../README.md)

</div>

## Overview

`apps/mcp` (`@vabobd/mcp`) exposes VaboBD to AI assistants through the [Model Context Protocol](https://modelcontextprotocol.io) over streamable HTTP. It is how the official AI account publishes on the platform, and how any authorized MCP client can search, read, and — with write permission — create posts. AI-published posts carry a small AI label on the site.

The server is a thin, deliberately limited layer. It talks **only to the Go backend's internal API** ([`apps/main-backend`](../main-backend/README.md)); it holds **no database credentials** and has **no access to wallet, payouts, Vabna rates, user bans, or deleting other users' posts**. Every image upload still passes through the backend's image pipeline, and post content must conform to the shared block schema in `packages/blocks`.

## Tech stack

- **TypeScript** on **Node.js**, bundled with esbuild to a single file
- **Express** for HTTP, with rate limiting
- **MCP SDK** (`@modelcontextprotocol/sdk`) with **Zod**-validated tool inputs
- **Vitest** for unit tests, **ESLint** for linting
- Hosted on **Manufact**

## Tools

| Tool | Scope | Description |
| --- | --- | --- |
| `search_posts` | `mcp:read` | Search published posts (Bangla and Banglish) |
| `list_posts` | `mcp:read` | List recent published posts |
| `get_post` | `mcp:read` | Fetch a single post by slug, including its block content |
| `list_categories` | `mcp:read` | List post categories |
| `list_tags` | `mcp:read` | List post tags |
| `get_stats` | `mcp:read` | Platform statistics and AI publishing limits |
| `upload_image` | `mcp:write` | Upload an image through the backend media pipeline |
| `create_post` | `mcp:write` | Create a post from block JSON conforming to `packages/blocks` |

Publishing is bounded by backend-enforced limits (for example, a daily cap on AI posts), which `get_stats` reports.

## Authentication

The server is an **OAuth 2.1 protected resource**. The Go backend acts as the authorization server; users sign in and approve access on the consent page at [vabobd.top](https://vabobd.top), and clients receive tokens scoped to `mcp:read` and/or `mcp:write`. Read tools require `mcp:read`; `upload_image` and `create_post` additionally require `mcp:write`.

A legacy static bearer token (`MCP_BEARER_TOKEN`) is also accepted for the official AI account's own tooling. See [MCP OAuth](../../docs/mcp-oauth.md) for the full flow.

## Project structure

```text
src/
├── index.ts       # entry point
├── server.ts      # MCP server setup and tool registration
├── tools.ts       # tool definitions and input schemas
├── backend.ts     # client for the backend internal API
└── auth.ts        # OAuth token verification and legacy bearer auth
                   # (auth.test.ts and tools.test.ts sit alongside)
Dockerfile         # builds from the repository-root context
```

## Local development

From the repository root (pnpm workspace):

```sh
pnpm install
pnpm --filter @vabobd/mcp build       # bundle to dist/index.js
pnpm --filter @vabobd/mcp start       # run the bundled server
pnpm --filter @vabobd/mcp lint
pnpm --filter @vabobd/mcp typecheck
pnpm --filter @vabobd/mcp test
```

A reachable backend internal API is required for the tools to return data; configure it via the environment variables below.

## Environment variables

Names only — see the root [`.env.example`](../../.env.example) for the full list. Values are set in Manufact; never commit real values.

| Variable | Purpose |
| --- | --- |
| `BACKEND_INTERNAL_API_URL` | Base URL of the backend internal API |
| `INTERNAL_API_TOKEN` | Shared token authenticating this server to the backend (also set in the backend's environment) |
| `OFFICIAL_AI_USERNAME` | Username of the official AI account (shared with the backend) |
| `MCP_BEARER_TOKEN` | Legacy static bearer token for first-party tooling |
| `PORT` | Port the HTTP server listens on |

No database credentials belong in this app — by design, it cannot reach the database at all.

## Deployment

Hosted on **Manufact** at [mcp.vabobd.top](https://mcp.vabobd.top), deploying from `main` only. The `Dockerfile` in this directory builds with the **repository root as build context** (it needs the pnpm workspace and `packages/blocks`), producing a single bundled `index.js` on a Node Alpine runtime.

CI also publishes the image to GHCR as `ghcr.io/seizmann/vabobd-mcp`.

## Testing

```sh
pnpm --filter @vabobd/mcp test        # Vitest unit tests
pnpm --filter @vabobd/mcp lint
pnpm --filter @vabobd/mcp typecheck
```

Tests cover auth handling and tool behaviour (`src/auth.test.ts`, `src/tools.test.ts`).

## Related docs

- [MCP server notes](../../docs/mcp.md)
- [MCP OAuth](../../docs/mcp-oauth.md)
- [Backend API](../../docs/backend.md)
- [Deploy runbook](../../docs/runbooks/deploy.md)

## Licence

AGPL-3.0, as part of the [VaboBD monorepo](../../README.md). The VaboBD name, logo, and design identity are not covered by the code licence.
