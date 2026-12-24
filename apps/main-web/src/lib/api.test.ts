import { afterEach, describe, expect, it, vi } from "vitest";
import { ApiError, apiRequest, errorMessage, resolvePostImages, safeNext, formatCount, formatDate, notificationHref, notificationText, type NotificationItem, type Post } from "./api";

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
    expect(notificationText({ ...base, type: "account_verified", actor: null })).toContain("verified");
    expect(notificationText({ ...base, type: "verification_removed", actor: null })).toContain("সরিয়ে");
    // Trainer / payout / application types must not fall through to
    // the generic label.
    expect(notificationText({ ...base, type: "trainer_approved", actor: null })).toContain("Trainer");
    expect(
      notificationText({ ...base, type: "trainer_approved", actor: null, payload: { founding: true } }),
    ).toContain("Founding Trainer");
    expect(
      notificationText({ ...base, type: "trainer_rejected", actor: null, payload: { reason: "কম পোস্ট" } }),
    ).toContain("কম পোস্ট");
    expect(notificationText({ ...base, type: "trainer_revoked", actor: null })).toContain("সরিয়ে");
    expect(notificationText({ ...base, type: "trainer_application_submitted" })).toContain("আবেদন");
    expect(notificationText({ ...base, type: "payout_approved", actor: null })).toContain("payout");
    expect(
      notificationText({
        ...base, type: "payout_completed", actor: null,
        payload: { amount: "৳50", transaction_id: "ABC123" },
      }),
    ).toContain("ABC123");
    expect(
      notificationText({ ...base, type: "payout_rejected", actor: null, payload: { reason: "ভুল নম্বর" } }),
    ).toContain("ভুল নম্বর");
  });
  it("links notifications to the right place", () => {
    const base: NotificationItem = {
      id: "1", type: "comment", payload: {}, read_at: null,
      created_at: "2026-12-23T10:00:00Z",
      actor: { username: "rahim", display_name: "রহিম" },
      post_slug: "x", post_title: "আমার পোস্ট", comment_id: "c1",
    };
    expect(notificationHref(base)).toBe("/post/x#comment-c1");
    expect(notificationHref({ ...base, type: "like", comment_id: null })).toBe("/post/x");
    expect(notificationHref({ ...base, type: "post_rejected" })).toBe("/my-posts");
    expect(notificationHref({ ...base, type: "follow", post_slug: null })).toBe("/@rahim");
    expect(notificationHref({ ...base, type: "payout_completed", post_slug: null })).toBe("/wallet");
    expect(notificationHref({ ...base, type: "trainer_approved", post_slug: null })).toBe("/trainer/apply");
    expect(notificationHref({ ...base, type: "account_verified", post_slug: null })).toBeNull();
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

describe("resolvePostImages (load-more featured images)", () => {
  afterEach(() => vi.unstubAllGlobals());

  const makePost = (overrides: Partial<Post> = {}): Post => ({
    id: "p1",
    title: "পোস্ট",
    slug: "post",
    excerpt: "",
    category: { name: "টিপস", slug: "tips" },
    tags: [],
    author: { username: "rahim", display_name: "রহিম" },
    featured_media_id: "m1",
    is_featured: false,
    is_ai_generated: false,
    view_count: 0,
    published_at: "2026-12-23T10:00:00Z",
    created_at: "2026-12-23T10:00:00Z",
    updated_at: "2026-12-23T10:00:00Z",
    ...overrides,
  });

  it("maps featured_media_id to image_url from {media:{url}}", async () => {
    const fetchMock = vi.fn(async () =>
      new Response(
        JSON.stringify({ media: { url: "https://media.example.com/a.webp", alt_text: "ছবি" } }),
        { status: 200 },
      ),
    );
    vi.stubGlobal("fetch", fetchMock);

    const [post] = await resolvePostImages([makePost()]);
    expect(post.image_url).toBe("https://media.example.com/a.webp");
    expect(post.image_alt).toBe("ছবি");
    expect(fetchMock).toHaveBeenCalledTimes(1);
    const [url, init] = fetchMock.mock.calls[0] as unknown as [string, RequestInit];
    expect(url).toContain("/api/v1/media/m1");
    // Browser fetch must not carry Next-only options.
    expect(init).not.toHaveProperty("next");
  });

  it("fetches a shared featured image only once", async () => {
    const fetchMock = vi.fn(async () =>
      new Response(JSON.stringify({ media: { url: "https://media.example.com/a.webp" } }), {
        status: 200,
      }),
    );
    vi.stubGlobal("fetch", fetchMock);

    const posts = await resolvePostImages([makePost(), makePost({ id: "p2" })]);
    expect(posts.map((p) => p.image_url)).toEqual([
      "https://media.example.com/a.webp",
      "https://media.example.com/a.webp",
    ]);
    expect(fetchMock).toHaveBeenCalledTimes(1);
  });

  it("leaves posts without featured media (or already resolved) untouched", async () => {
    const fetchMock = vi.fn(async () => new Response("{}", { status: 200 }));
    vi.stubGlobal("fetch", fetchMock);

    const noMedia = makePost({ featured_media_id: null });
    const resolved = makePost({ image_url: "https://media.example.com/b.webp" });
    const posts = await resolvePostImages([noMedia, resolved]);
    expect(posts[0]).toBe(noMedia);
    expect(posts[1]).toBe(resolved);
    expect(fetchMock).not.toHaveBeenCalled();
  });

  it("keeps the placeholder when media is missing or fetch fails", async () => {
    vi.stubGlobal("fetch", async () => new Response("{}", { status: 404 }));
    const [missing] = await resolvePostImages([makePost()]);
    expect(missing.image_url).toBeUndefined();

    vi.stubGlobal("fetch", () => Promise.reject(new TypeError("fetch failed")));
    const [failed] = await resolvePostImages([makePost()]);
    expect(failed.image_url).toBeUndefined();
    expect(failed.featured_media_id).toBe("m1");
  });
});
