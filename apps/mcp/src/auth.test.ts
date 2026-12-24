import { describe, expect, it } from "vitest";
import {
  Authenticator, protectedResourceMetadata, requiredScope, wwwAuthenticate,
} from "./auth.js";

const legacy = "legacy-token-for-test";

function makeAuth(scopes: string[] | null) {
  const fetchFn = async () =>
    new Response(JSON.stringify(
      scopes ? { active: true, scopes, username: "sijan", role: "admin" }
             : { active: false },
    ), { status: 200, headers: { "Content-Type": "application/json" } });
  return new Authenticator({
    legacyToken: legacy, backendUrl: "https://api.example.com",
    internalToken: "internal", fetchFn: fetchFn as typeof fetch,
  });
}

const call = (name: string) => ({ method: "tools/call", params: { name } });

describe("protected resource metadata", () => {
  it("points at the backend authorization server", () => {
    const meta = protectedResourceMetadata();
    expect(meta.resource).toBe("https://mcp.vabobd.top/mcp");
    expect(meta.authorization_servers).toEqual(["https://api.vabobd.top"]);
    expect(meta.scopes_supported).toContain("mcp:write");
  });
  it("builds WWW-Authenticate with resource_metadata", () => {
    expect(wwwAuthenticate()).toContain("resource_metadata=");
    expect(wwwAuthenticate("mcp:write")).toContain('scope="mcp:write"');
  });
});

describe("requiredScope", () => {
  it("maps tools to scopes", () => {
    expect(requiredScope(call("create_post"))).toBe("mcp:write");
    expect(requiredScope(call("upload_image"))).toBe("mcp:write");
    expect(requiredScope(call("search_posts"))).toBe("mcp:read");
    expect(requiredScope({ method: "tools/list" })).toBeNull();
  });
});

describe("Authenticator", () => {
  it("legacy token has full access", async () => {
    const auth = makeAuth(null);
    const res = await auth.authorize(`Bearer ${legacy}`, call("create_post"));
    expect(res.ok).toBe(true);
  });
  it("missing token is 401", async () => {
    const res = await makeAuth(null).authorize(undefined, call("get_stats"));
    expect(res).toMatchObject({ ok: false, status: 401 });
  });
  it("inactive OAuth token is 401", async () => {
    const res = await makeAuth(null).authorize("Bearer nope", call("get_stats"));
    expect(res).toMatchObject({ ok: false, status: 401 });
  });
  it("read-only OAuth token cannot write", async () => {
    const auth = makeAuth(["mcp:read"]);
    expect((await auth.authorize("Bearer t", call("search_posts"))).ok).toBe(true);
    const res = await auth.authorize("Bearer t", call("create_post"));
    expect(res).toMatchObject({ ok: false, status: 403, scope: "mcp:write" });
  });
  it("write OAuth token can write", async () => {
    const auth = makeAuth(["mcp:read", "mcp:write"]);
    expect((await auth.authorize("Bearer t", call("create_post"))).ok).toBe(true);
  });
});
