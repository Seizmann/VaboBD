# Security Policy

## Reporting a vulnerability

**Do not open a public GitHub issue for security problems.**

Report vulnerabilities privately through GitHub's private vulnerability reporting:

1. Open the repository's **Security** tab.
2. Choose **Report a vulnerability** (GitHub Security Advisories).

Please include:

- a description of the issue and its impact;
- affected component (`apps/main-web`, `apps/admin`, `apps/main-backend`, `apps/mcp`, packages, or infra);
- reproduction steps or a proof of concept;
- the commit or branch you tested;
- any suggested fix.

Never include real secrets, credentials, or personal data in a report. If you accidentally exposed a secret, say so (do not paste the value) and rotate it.

## Response

VaboBD is pre-launch, maintained by the project owner on a best-effort basis. There is no bug bounty programme. Reports are acknowledged and triaged as soon as possible.

## Scope

In scope: all code in this repository (`apps/`, `packages/`, `infra/`, `supabase/`), including authentication, session handling, authorization, the Vabna wallet and payouts, the media pipeline, the MCP server and its internal API, and admin functionality.

Out of scope: denial-of-service and spam tests against production, social engineering, vulnerabilities in third-party services (report those to the vendor), and issues that require access to accounts or secrets you do not own.

High-risk areas deserve extra care and review: custom authentication, session revocation, wallet ledger and payout logic, admin/moderator permissions, upload handling, and MCP authorization.

## Supported versions

Pre-v1: only the latest commit on `main` is supported with security fixes.

## Secrets policy

This repository is public. Never commit secrets; `.env` files are never committed and `.env.example` contains variable names only. Only the Go backend on the home server holds database, storage, and email credentials. Frontend, admin, and MCP must never contain database or storage secrets.
