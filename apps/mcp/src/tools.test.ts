import { describe, expect, it, vi } from "vitest";
import { Backend } from "./backend.js";
import { createPostInput, decodeImageBase64, makeHandlers } from "./tools.js";

function fakeBackend(handler: (url: string, init?: RequestInit) => Response) {
  const calls: { url: string; init?: RequestInit }[] = [];
  const fetchFn = vi.fn(async (url: string | URL | Request, init?: RequestInit) => {
    calls.push({ url: String(url), init });
    return handler(String(url), init);
  });
  const backend = new Backend({
    baseUrl: "https://api.example.com",
    internalToken: "test-token",
    fetchFn: fetchFn as unknown as typeof fetch,
  });
  return { backend, calls };
}

describe("create_post handler", () => {
  it("publishes via internal API with serialized blocks and bearer token", async () => {
    const { backend, calls } = fakeBackend(() =>
      Response.json({ post: { slug: "hello", status: "published" } }, { status: 201 }),
    );
    const h = makeHandlers(backend);
    const res = await h.createPost({
      title: "হ্যালো",
      category_slug: "tips-and-tricks",
      tags: ["ai"],
      featured_media_id: "media-1",
      blocks: [
        { type: "heading", text: "শিরোনাম", animation: "none" },
        { type: "paragraph", text: "লেখা", animation: "fade" },
      ],
    });
    expect(res.isError).toBeUndefined();
    expect(calls[0]?.url).toBe("https://api.example.com/api/v1/internal/posts");
    const headers = calls[0]?.init?.headers as Record<string, string>;
    expect(headers.Authorization).toBe("Bearer test-token");
    const body = JSON.parse(String(calls[0]?.init?.body)) as {
      block_json: Record<string, unknown>[];
    };
    expect(body.block_json[0]).toEqual({ type: "heading", text: "শিরোনাম" });
    expect(body.block_json[1]?.animation).toBe("fade");
  });

  it("surfaces backend errors as tool errors", async () => {
    const { backend } = fakeBackend(() =>
      Response.json(
        { error: { code: "ai_daily_limit", message: "Daily AI post limit reached" } },
        { status: 429 },
      ),
    );
    const res = await makeHandlers(backend).createPost({
      title: "x", category_slug: "other", tags: [], featured_media_id: "m",
      blocks: [{ type: "paragraph", text: "y" }],
    });
    expect(res.isError).toBe(true);
    expect(res.content[0]?.text).toContain("Daily AI post limit");
  });

  it("rejects unknown block types in schema", () => {
    const parsed = createPostInput.safeParse({
      title: "x", category_slug: "other", featured_media_id: "m",
      blocks: [{ type: "html", text: "<script>" }],
    });
    expect(parsed.success).toBe(false);
  });
});

describe("upload_image", () => {
  it("decodes base64 and rejects oversize/empty", () => {
    expect(decodeImageBase64(Buffer.from("abc").toString("base64")).length).toBe(3);
    expect(() => decodeImageBase64("")).toThrow();
    const big = Buffer.alloc(10 * 1024 * 1024 + 1).toString("base64");
    expect(() => decodeImageBase64(big)).toThrow(/10 MB/);
  });
});
