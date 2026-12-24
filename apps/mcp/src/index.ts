// VaboBD MCP server (REQUIREMENT §12): streamable HTTP transport,
// stateless (fresh server+transport per request). Auth is OAuth 2.1
// (login + consent on vabobd.top, scopes mcp:read/mcp:write) with the
// legacy static bearer token still accepted. No DB credentials here.
import express from "express";
import { rateLimit } from "express-rate-limit";
import { StreamableHTTPServerTransport } from "@modelcontextprotocol/sdk/server/streamableHttp.js";
import { Backend } from "./backend.js";
import { createMcpServer } from "./server.js";
import { Authenticator, protectedResourceMetadata, wwwAuthenticate } from "./auth.js";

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

const authenticator = new Authenticator({
  legacyToken: bearerToken, backendUrl, internalToken,
});

// RFC 9728: MCP clients discover the authorization server from here and
// start the GitHub-style login + consent flow on vabobd.top.
app.get("/.well-known/oauth-protected-resource", (_req, res) => {
  res.json(protectedResourceMetadata());
});

const limiter = rateLimit({ windowMs: 60_000, limit: 120, standardHeaders: true, legacyHeaders: false });

app.post("/mcp", limiter, async (req, res) => {
  const auth = await authenticator.authorize(req.header("authorization"), req.body);
  if (!auth.ok) {
    res.set("WWW-Authenticate", wwwAuthenticate(auth.scope));
    res.status(auth.status).json({ error: auth.error });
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
