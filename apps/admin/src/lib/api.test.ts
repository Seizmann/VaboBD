import { afterEach, describe, expect, it, vi } from "vitest";
import {
  ApiError,
  apiRequest,
  errorMessage,
  listFrom,
  login,
  nextCursorFrom,
  unwrapData,
} from "./api";

function mockFetch(status: number, body: unknown) {
  const fn = vi.fn(async () => ({
    ok: status >= 200 && status < 300,
    status,
    json: async () => body,
  }));
  vi.stubGlobal("fetch", fn);
  return fn;
}

afterEach(() => {
  vi.unstubAllGlobals();
});

describe("errorMessage", () => {
  it("maps known codes to Bangla", () => {
    expect(errorMessage("totp_required")).toContain("6 সংখ্যার");
    expect(errorMessage("invalid_credentials")).toContain("ভুল");
    expect(errorMessage("forbidden")).toContain("অনুমতি");
  });

  it("falls back to the server message, then a generic one", () => {
    expect(errorMessage("weird_code", "Server said no")).toBe("Server said no");
    expect(errorMessage("weird_code")).toContain("ভুল হয়েছে");
  });
});

describe("apiRequest", () => {
  it("sends credentials and JSON body to the API base", async () => {
    const fetchFn = mockFetch(200, { status: "ok" });
    await apiRequest("POST", "/api/v1/auth/logout", {});
    const [url, init] = fetchFn.mock.calls[0] as unknown as [string, RequestInit];
    expect(url).toBe("https://api.vabobd.top/api/v1/auth/logout");
    expect(init.credentials).toBe("include");
    expect(init.method).toBe("POST");
    expect(init.body).toBe("{}");
  });

  it("throws ApiError with mapped Bangla message from the error envelope", async () => {
    mockFetch(401, { error: { code: "totp_required", message: "Enter your 2FA code" } });
    const err = await login("a@b.c", "pw").catch((e: unknown) => e);
    expect(err).toBeInstanceOf(ApiError);
    expect((err as ApiError).code).toBe("totp_required");
    expect((err as ApiError).status).toBe(401);
    expect((err as ApiError).message).toContain("6 সংখ্যার");
  });

  it("includes totp_code when provided", async () => {
    const fetchFn = mockFetch(200, { id: "1", role: "admin" });
    const me = await login("a@b.c", "pw", "123456");
    expect(me.role).toBe("admin");
    const [, init] = fetchFn.mock.calls[0] as unknown as [string, RequestInit];
    expect(JSON.parse(init.body as string)).toEqual({
      email: "a@b.c",
      password: "pw",
      totp_code: "123456",
    });
  });

  it("maps network failure to the network code", async () => {
    vi.stubGlobal(
      "fetch",
      vi.fn(async () => {
        throw new TypeError("fetch failed");
      }),
    );
    const err = await apiRequest("GET", "/api/v1/auth/me").catch((e: unknown) => e);
    expect(err).toBeInstanceOf(ApiError);
    expect((err as ApiError).code).toBe("network");
  });

  it("tolerates a non-JSON error body", async () => {
    vi.stubGlobal(
      "fetch",
      vi.fn(async () => ({
        ok: false,
        status: 502,
        json: async () => {
          throw new SyntaxError("not json");
        },
      })),
    );
    const err = await apiRequest("GET", "/api/v1/admin/stats").catch((e: unknown) => e);
    expect(err).toBeInstanceOf(ApiError);
    expect((err as ApiError).status).toBe(502);
  });
});

describe("unwrapData / listFrom", () => {
  it("unwraps {data} and passes bare objects through", () => {
    expect(unwrapData({ data: { a: 1 } })).toEqual({ a: 1 });
    expect(unwrapData({ a: 1 })).toEqual({ a: 1 });
  });

  it("finds lists under every accepted shape", () => {
    expect(listFrom([1, 2], "users")).toEqual([1, 2]);
    expect(listFrom({ users: [1] }, "users")).toEqual([1]);
    expect(listFrom({ data: [1] }, "users")).toEqual([1]);
    expect(listFrom({ data: { users: [1] } }, "users")).toEqual([1]);
    expect(listFrom({ items: [1] }, "users")).toEqual([1]);
    expect(listFrom({ nope: true }, "users")).toEqual([]);
    expect(listFrom(null, "users")).toEqual([]);
  });
});

describe("nextCursorFrom", () => {
  it("reads next_cursor at top level and under data", () => {
    expect(nextCursorFrom({ users: [], next_cursor: "abc" })).toBe("abc");
    expect(nextCursorFrom({ data: { next_cursor: "xyz" } })).toBe("xyz");
    expect(nextCursorFrom({ users: [], next_cursor: null })).toBeNull();
    expect(nextCursorFrom(null)).toBeNull();
  });
});
