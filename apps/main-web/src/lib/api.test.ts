import { afterEach, describe, expect, it, vi } from "vitest";
import { ApiError, apiRequest, errorMessage, safeNext, formatCount, formatDate, notificationText, type NotificationItem } from "./api";

describe("errorMessage", () => {
  it("maps known codes to Bangla", () => {
    expect(errorMessage("invalid_credentials")).toContain("password");
    expect(errorMessage("email_taken")).toContain("account");
  });
  it("falls back for unknown codes", () => {
    expect(errorMessage("nope", "fallback")).toBe("fallback");
    expect(errorMessage("nope")).toContain("ভুল");
  });
});

describe("formatting", () => {
  it("formats dates in Bangla locale", () => {
    expect(formatDate("2026-12-23T10:00:00Z")).toMatch(/২০২৬/);
    expect(formatDate(null)).toBe("");
    expect(formatDate("junk")).toBe("");
  });
  it("formats counts with Bangla digits", () => {
    expect(formatCount(1234)).toMatch(/১/);
  });
});

describe("engagement", () => {
  it("maps engagement error codes to Bangla", () => {
    expect(errorMessage("too_many_links")).toContain("link");
    expect(errorMessage("duplicate_report")).toContain("report");
  });
  it("renders notification text per type", () => {
    const base: NotificationItem = {
      id: "1", type: "comment", payload: {}, read_at: null,
      created_at: "2026-12-23T10:00:00Z",
      actor: { username: "rahim", display_name: "রহিম" },
      post_slug: "x", post_title: "আমার পোস্ট", comment_id: null,
    };
    expect(notificationText(base)).toContain("রহিম");
    expect(notificationText(base)).toContain("মন্তব্য");
    expect(notificationText({ ...base, type: "follow", post_title: null })).toContain("follow");
    expect(
      notificationText({ ...base, type: "post_rejected", actor: null, payload: { reason: "spam" } }),
    ).toContain("spam");
  });
});

describe("safeNext", () => {
  it("accepts same-site paths and the OAuth authorize endpoint", () => {
    expect(safeNext("/wallet")).toBe("/wallet");
    const auth = "https://api.vabobd.top/oauth/authorize?client_id=x";
    expect(safeNext(auth)).toBe(auth);
  });
  it("rejects open redirects", () => {
    expect(safeNext("https://evil.example.com/")).toBeNull();
    expect(safeNext("//evil.example.com/")).toBeNull();
    expect(safeNext("https://api.vabobd.top/api/v1/auth/me")).toBeNull();
    expect(safeNext(null)).toBeNull();
  });
});

describe("apiRequest timeout (editor save hang)", () => {
  afterEach(() => vi.unstubAllGlobals());

  it("aborts a hung request with a Bangla timeout error, then retry works", async () => {
    let calls = 0;
    vi.stubGlobal("fetch", (_url: string, init: RequestInit) => {
      calls += 1;
      if (calls > 1) {
        return Promise.resolve(
          new Response(JSON.stringify({ post: { id: "p1" } }), { status: 200 }),
        );
      }
      // Hang until the AbortController fires, like a dead connection.
      return new Promise((_resolve, reject) => {
        init.signal?.addEventListener("abort", () =>
          reject(new DOMException("aborted", "AbortError")),
        );
      });
    });

    const err = await apiRequest("PATCH", "/api/v1/posts/p1", { title: "x" }, { timeoutMs: 10 })
      .catch((e: unknown) => e);
    expect(err).toBeInstanceOf(ApiError);
    expect((err as ApiError).code).toBe("timeout");
    expect((err as ApiError).message).toContain("আবার চেষ্টা");

    // No wedged state: the very next call goes through.
    await expect(
      apiRequest<{ post: { id: string } }>("PATCH", "/api/v1/posts/p1", { title: "x" }, { timeoutMs: 1000 }),
    ).resolves.toEqual({ post: { id: "p1" } });
  });

  it("still maps a plain network failure to the network error", async () => {
    vi.stubGlobal("fetch", () => Promise.reject(new TypeError("fetch failed")));
    const err = await apiRequest("GET", "/api/v1/categories").catch((e: unknown) => e);
    expect((err as ApiError).code).toBe("network");
  });
});
