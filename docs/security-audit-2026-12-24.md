# Dependency audit — 2026-12-24

Step-17 hardening audit run against `main` at `5a9de0a`. The weekly CI
workflow (`.github/workflows/weekly.yml`, job `dependency-audit`) already
runs `pnpm audit --audit-level=high` and `govulncheck ./...`; this document
records one manual run and its findings so they are not lost between CI runs.

## JavaScript / TypeScript (pnpm workspace)

`pnpm audit` (pnpm 11.2.2, the pinned `packageManager`) could not complete
from the machine this audit ran on: the npm registry audit endpoint
(`POST /-/npm/v1/security/advisories/bulk`) was rejected with `403
policy_denied` by that machine's egress proxy. That is a limitation of the
audit environment, **not** a clean result — CI's weekly `pnpm audit` remains
the authoritative run.

Fallback used instead: every package+version in `pnpm-lock.yaml`
(651 unique packages) was queried against the OSV database
(`api.osv.dev/v1/querybatch`, npm ecosystem). Exactly **one** hit:

| Package | Version | Advisory | Severity | Reachability |
|---|---|---|---|---|
| `esbuild` | 0.27.7 | GHSA-g7r4-m6w7-qqqr — arbitrary file read when running the development server on Windows (introduced 0.27.3, fixed 0.28.1) | Low (CVSS 3.1 `AV:L/AC:H/PR:L/UI:N/S:U/C:N/I:L/A:N`) | **Not reachable.** Direct devDependency of `apps/mcp` only, used as a build-time bundler (`esbuild src/index.ts --bundle …`). Its dev server is never run, it is not part of the shipped MCP runtime, and production/CI are Linux. A fixed 0.28.2 already exists elsewhere in the tree (via Vite). |

Action: no emergency bump. Raise `apps/mcp` `esbuild` from `^0.27.2` to
`^0.28.1` (or newer) in the next dependency-update PR so the advisory clears
entirely; weekly CI gates at `--audit-level=high`, so this Low does not fail
CI meanwhile. No high/critical JavaScript findings.

## Go (`apps/main-backend`)

`govulncheck ./...` (latest, Go 1.27.0 toolchain as pinned by `go.mod`)
reported:

- **16 vulnerabilities in the Go standard library**, all with call traces
  into backend code, **all fixed by Go 1.27.5** (six of them already fixed
  in 1.27.2, one in 1.27.3, one in 1.27.4, the rest in 1.27.5).
- 5 further vulnerabilities in imported packages that the code does not
  appear to call, and 0 in required-but-unused modules.

| ID | Summary | Fixed in |
|---|---|---|
| GO-2026-7052 | Excessive CPU in `ReverseProxy` forwarding many trailers (`net/http/httputil`) | 1.27.5 |
| GO-2026-7051 | Excessive CPU in IDNA processing (`net/http`) | 1.27.5 |
| GO-2026-7049 | HTTPS proxy HTTP/2 connection pooled under target authority (`net/http`) | 1.27.5 |
| GO-2026-7039 | Small field names pin large `Content-Disposition` headers in memory (`mime/multipart`) | 1.27.5 |
| GO-2026-7038 | Excessive memory from unused JSON errors in decoding (`encoding/json`) | 1.27.5 |
| GO-2026-7037 | Excessive allocations in media-type parsing (`net/http`, `httputil`, `mime/multipart`) | 1.27.5 |
| GO-2026-6859 | HTTP/1 server crash via `MaxBytesReader` header race (`net/http`) | 1.27.4 |
| GO-2026-6809 | Distrust compromised intermediate certificates (`crypto/x509`) | 1.27.3 |
| GO-2026-6617 | HTTP/2 server crash via HPACK encoder race (`net/http`) | 1.27.2 |
| GO-2026-6613 | HTTP/1 server connection desynchronization after 2xx CONNECT (`net/http`) | 1.27.2 |
| GO-2026-6611 | Excessive CPU from repeated HTTP/2 initial-window changes (`net/http`) | 1.27.2 |
| GO-2026-6610 | HTTP/2 transport accepts malformed framing headers (`net/http`) | 1.27.2 |
| GO-2026-6608 | Memory-limit bypass parsing MIME headers (`net/textproto`, `mime/multipart`) | 1.27.2 |
| GO-2026-6607 | Reject malformed ECH outer extension references (`crypto/tls`) | 1.27.2 |
| GO-2026-6605 | HTTP/1 client connection desynchronization after CONNECT rejection (`net/http`) | 1.27.2 |
| GO-2026-6603 | HTTP/2 server memory exhaustion via Trailer headers (`net/http`) | 1.27.2 |

Reachability, honestly: the backend serves HTTP through Fiber/fasthttp, not
the `net/http` server, and sits behind Cloudflare Tunnel, so the HTTP/1+2
*server* crash/desync items are mostly reachable only through `net/http`
*client* paths (Brevo sends, MinIO/S3 storage calls, healthcheck) where
govulncheck found the traces. The multipart/JSON/media-type resource-
exhaustion items (GO-2026-7039, -7038, -7037, -6608) are the most relevant:
media upload parses multipart bodies from authenticated users. None of the
16 is an auth bypass or RCE; the class is denial of service / resource
exhaustion, plus one certificate-distrust update (GO-2026-6809).

**Fix (one line, not applied in the docs branch):** bump `go 1.27.0` to
`go 1.27.5` in `apps/main-backend/go.mod`. CI reads the version from
`go.mod` (`go-version-file`), so CI and govulncheck pick it up automatically.
The production image already floats on `golang:1.27-alpine`
(`apps/main-backend/Dockerfile`), so a freshly built image likely contains
the patched toolchain already — but "likely" is not verified, and CI/local
builds stay on 1.27.0 until `go.mod` moves. Apply the bump in its own small
PR with `go vet ./...` + `go test -race ./...`, then redeploy the backend so
production is provably on the patched toolchain. No third-party Go module
updates are required by this audit.

## Summary

- JavaScript: 0 high/critical; 1 Low (`esbuild`, dev-only, not reachable).
  `pnpm audit` itself was blocked by the audit machine's egress policy and
  must be confirmed green in weekly CI.
- Go: 16 stdlib vulnerabilities reachable in traces, all fixed by the
  Go 1.27.5 patch release; one-line `go.mod` bump + redeploy recommended.
  No vulnerable third-party module calls.
- Nothing in this audit blocks launch; the Go bump should land before it.
