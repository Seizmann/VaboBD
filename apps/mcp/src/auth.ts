// OAuth resource-server auth for the MCP endpoint (REQUIREMENT §12).
// Two credential kinds: the legacy static MCP_BEARER_TOKEN (full access,
// owner-configured) and OAuth 2.1 access tokens issued by the backend
// authorization server after login + consent on vabobd.top. OAuth tokens
// are validated through the backend internal API and cached <=60s.
import { timingSafeEqual } from "node:crypto";

export const RESOURCE_URL = "https://mcp.vabobd.top/mcp";
export const RESOURCE_METADATA_URL =
  "https://mcp.vabobd.top/.well-known/oauth-protected-resource";
export const AUTHORIZATION_SERVER = "https://api.vabobd.top";

export const READ_TOOLS = new Set([
  "search_posts", "list_posts", "get_post",
  "list_categories", "list_tags", "get_stats",
]);
export const WRITE_TOOLS = new Set(["upload_image", "create_post"]);

export interface TokenInfo {
  active: boolean;
  scopes?: string[];
  username?: string;
  role?: string;
}

export type AuthResult =
  | { ok: true; scopes: string[]; legacy: boolean }
  | { ok: false; status: 401 | 403; error: string; scope?: string };

export function protectedResourceMetadata() {
  return {
    resource: RESOURCE_URL,
    authorization_servers: [AUTHORIZATION_SERVER],
    scopes_supported: ["mcp:read", "mcp:write"],
    bearer_methods_supported: ["header"],
  };
}

export function wwwAuthenticate(scope?: string): string {
  const base = `Bearer resource_metadata="${RESOURCE_METADATA_URL}"`;
  return scope ? `${base}, scope="${scope}"` : base;
}

/** Scope a JSON-RPC request needs, or null for non-tool methods. */
export function requiredScope(body: unknown): string | null {
  const req = body as { method?: string; params?: { name?: string } } | null;
  if (!req || req.method !== "tools/call") return null;
  const name = req.params?.name ?? "";
  if (WRITE_TOOLS.has(name)) return "mcp:write";
  return "mcp:read";
}

export class Authenticator {
  private cache = new Map<string, { info: TokenInfo; until: number }>();

  constructor(
    private opts: {
      legacyToken: string;
      backendUrl: string;
      internalToken: string;
      fetchFn?: typeof fetch;
      cacheMs?: number;
    },
  ) {}

  private isLegacy(token: string): boolean {
    if (!this.opts.legacyToken || !token) return false;
    const a = Buffer.from(token);
    const b = Buffer.from(this.opts.legacyToken);
    return a.length === b.length && timingSafeEqual(a, b);
  }

  private async validateOAuth(token: string): Promise<TokenInfo> {
    const hit = this.cache.get(token);
    if (hit && hit.until > Date.now()) return hit.info;
    const fetchFn = this.opts.fetchFn ?? fetch;
    let info: TokenInfo = { active: false };
    try {
      const res = await fetchFn(`${this.opts.backendUrl}/api/v1/internal/oauth/validate`, {
        method: "POST",
        headers: {
          "Content-Type": "application/json",
          Authorization: `Bearer ${this.opts.internalToken}`,
        },
        body: JSON.stringify({ token }),
        signal: AbortSignal.timeout(10_000),
      });
      if (res.ok) info = (await res.json()) as TokenInfo;
    } catch {
      info = { active: false };
    }
    this.cache.set(token, { info, until: Date.now() + (this.opts.cacheMs ?? 60_000) });
    return info;
  }

  async authorize(authHeader: string | undefined, body: unknown): Promise<AuthResult> {
    const token = (authHeader ?? "").replace(/^Bearer\s+/i, "").trim();
    if (!token) {
      return { ok: false, status: 401, error: "Unauthorized" };
    }
    let scopes: string[];
    let legacy = false;
    if (this.isLegacy(token)) {
      scopes = ["mcp:read", "mcp:write"];
      legacy = true;
    } else {
      const info = await this.validateOAuth(token);
      if (!info.active) return { ok: false, status: 401, error: "Unauthorized" };
      scopes = info.scopes ?? [];
    }
    const need = requiredScope(body);
    if (need && !scopes.includes(need)) {
      return { ok: false, status: 403, error: "insufficient_scope", scope: need };
    }
    return { ok: true, scopes, legacy };
  }
}
