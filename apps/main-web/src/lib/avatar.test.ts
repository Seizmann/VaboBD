import { afterEach, describe, expect, it, vi } from "vitest";
import { avatarSourceFromProfile, mediaUrlFrom, resolveAvatarUrl, safeImageUrl } from "./avatar";

describe("avatar response parsing", () => {
  it("reads the {media:{url}} wrapper and bare shapes", () => {
    expect(mediaUrlFrom({ media: { url: "https://media.vabobd.top/a.webp" } })).toContain("a.webp");
    expect(mediaUrlFrom({ url: "https://x/y.webp" })).toBe("https://x/y.webp");
    expect(mediaUrlFrom({ media: {} })).toBeNull();
    expect(mediaUrlFrom(null)).toBeNull();
  });
  it("reads {profile:{avatar_media_id}} and bare profiles", () => {
    expect(avatarSourceFromProfile({ profile: { avatar_media_id: "m1" } })?.avatar_media_id).toBe("m1");
    expect(avatarSourceFromProfile({ avatar_url: "https://x/a.webp" })?.avatar_url).toContain("a.webp");
    expect(avatarSourceFromProfile("junk")).toBeNull();
  });
});

describe("resolveAvatarUrl", () => {
  afterEach(() => vi.unstubAllGlobals());

  it("prefers a direct avatar_url without fetching", async () => {
    const fetchMock = vi.fn();
    vi.stubGlobal("fetch", fetchMock);
    await expect(resolveAvatarUrl({ avatar_url: "https://x/a.webp" })).resolves.toBe("https://x/a.webp");
    expect(fetchMock).not.toHaveBeenCalled();
  });

  it("resolves media id, then username via profile, with caching", async () => {
    const fetchMock = vi.fn((url: string) => {
      const body = url.includes("/users/")
        ? { profile: { avatar_media_id: "media-for-user" } }
        : { media: { url: "https://media.vabobd.top/avatar.webp" } };
      return Promise.resolve(new Response(JSON.stringify(body), { status: 200 }));
    });
    vi.stubGlobal("fetch", fetchMock);
    await expect(resolveAvatarUrl({ username: "rahim" })).resolves.toContain("avatar.webp");
    await expect(resolveAvatarUrl({ username: "rahim" })).resolves.toContain("avatar.webp");
    // profile + media once each; second call served from cache
    expect(fetchMock).toHaveBeenCalledTimes(2);
  });

  it("resolves null on API failure (initial-letter fallback)", async () => {
    vi.stubGlobal("fetch", () => Promise.reject(new TypeError("down")));
    await expect(resolveAvatarUrl({ avatar_media_id: "missing-media" })).resolves.toBeNull();
    await expect(resolveAvatarUrl({})).resolves.toBeNull();
  });
});

describe("safeImageUrl", () => {
  it("allows http(s), blob previews, data images, and relative paths", () => {
    expect(safeImageUrl("https://media.vabobd.top/a.webp")).toBe(
      "https://media.vabobd.top/a.webp",
    );
    expect(safeImageUrl("blob:http://localhost:3000/abc")).toBe(
      "blob:http://localhost:3000/abc",
    );
    expect(safeImageUrl("data:image/png;base64,AAAA")).toBe(
      "data:image/png;base64,AAAA",
    );
    expect(safeImageUrl("/avatars/a.png")).toBe("/avatars/a.png");
  });

  it("rejects scriptable and malformed URLs", () => {
    expect(safeImageUrl("javascript:alert(1)")).toBeNull();
    expect(safeImageUrl("data:text/html,<script>alert(1)</script>")).toBeNull();
    expect(safeImageUrl("//evil.example/a.png")).toBeNull();
    expect(safeImageUrl("not a url")).toBeNull();
    expect(safeImageUrl(null)).toBeNull();
    expect(safeImageUrl(undefined)).toBeNull();
  });
});
