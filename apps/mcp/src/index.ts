// VaboBD MCP server (REQUIREMENT §12, step 15): streamable HTTP transport,
// stateless (fresh server+transport per request), bearer-token auth.
// OAuth (mcp:read/mcp:write) is a documented follow-up; v1 uses a bearer
// token the owner configures in the MCP client. No DB credentials here.
import { timingSafeEqual } from "node:crypto";
import express from "express";
import { rateLimit } from "express-rate-limit";
import { StreamableHTTPServerTransport } from "@modelcontextprotocol/sdk/server/streamableHttp.js";
import { Backend } from "./backend.js";
import { createMcpServer } from "./server.js";

const port = Number(process.env.PORT ?? 8080);
const backendUrl = (process.env.BACKEND_INTERNAL_API_URL ?? "https://api.vabobd.top").replace(/\/$/, "");
const internalToken = process.env.INTERNAL_API_TOKEN ?? "";
const bearerToken = process.env.MCP_BEARER_TOKEN ?? "";

const backend = new Backend({ baseUrl: backendUrl, internalToken });
const app = express();
// Manufact terminates TLS in front of the container and sets
// X-Forwarded-For; without trust proxy express-rate-limit throws
// ERR_ERL_UNEXPECTED_X_FORWARDED_FOR and the process dies.
app.set("trust proxy", 1);
app.use(express.json({ limit: "16mb" }));

app.get(["/healthz", "/health"], (_req, res) => {
  res.json({ status: "ok", service: "vabobd-mcp" });
});

function authorized(req: express.Request): boolean {
  if (!bearerToken) return false;
  const got = (req.header("authorization") ?? "").replace(/^Bearer\s+/i, "");
  const a = Buffer.from(got);
  const b = Buffer.from(bearerToken);
  return a.length === b.length && timingSafeEqual(a, b);
}

const limiter = rateLimit({ windowMs: 60_000, limit: 120, standardHeaders: true, legacyHeaders: false });

app.post("/mcp", limiter, async (req, res) => {
  if (!bearerToken) {
    res.status(503).json({ error: "MCP_BEARER_TOKEN is not configured" });
    return;
  }
  if (!authorized(req)) {
    res.status(401).json({ error: "Unauthorized" });
    return;
  }
  const server = createMcpServer(backend);
  const transport = new StreamableHTTPServerTransport({
    sessionIdGenerator: undefined, // stateless
    enableJsonResponse: true,
  });
  res.on("close", () => {
    void transport.close();
    void server.close();
  });
  try {
    await server.connect(transport);
    await transport.handleRequest(req, res, req.body);
  } catch (err) {
    console.error("mcp request failed", err instanceof Error ? err.message : err);
    if (!res.headersSent) res.status(500).json({ error: "Internal server error" });
  }
});

// Stateless server: no SSE stream / session termination.
app.get("/mcp", (_req, res) => res.status(405).json({ error: "Method not allowed" }));
app.delete("/mcp", (_req, res) => res.status(405).json({ error: "Method not allowed" }));

app.listen(port, () => {
  console.log(`vabobd-mcp listening on :${port}, backend ${backendUrl}`);
});
