import { describe, expect, it } from "vitest";
import { renderToString } from "react-dom/server";
import { VerifiedBadge } from "./verified-badge";
import { PostRow } from "./ui";
import type { Post } from "@/lib/api";

describe("VerifiedBadge", () => {
  it("renders a green accessible badge only when verified", () => {
    const html = renderToString(<VerifiedBadge verified />);
    expect(html).toContain('aria-label="Verified account"');
    expect(html).toContain('title="Verified account"');
    expect(html).toContain("#1d9e57");
    expect(renderToString(<VerifiedBadge verified={false} />)).toBe("");
    expect(renderToString(<VerifiedBadge />)).toBe("");
    expect(renderToString(<VerifiedBadge verified={null} />)).toBe("");
  });

  it("shows next to the author name in post lists", () => {
    const post: Post = {
      id: "p1",
      title: "শিরোনাম",
      slug: "title",
      excerpt: "",
      category: { name: "টিপস", slug: "tips" },
      tags: [],
      author: { username: "rahim", display_name: "রহিম", is_verified: true },
      featured_media_id: null,
      is_featured: false,
      is_ai_generated: false,
      view_count: 0,
      published_at: "2026-12-24T10:00:00Z",
      created_at: "2026-12-24T10:00:00Z",
      updated_at: "2026-12-24T10:00:00Z",
    };
    expect(renderToString(<PostRow post={post} />)).toContain(
      'aria-label="Verified account"',
    );
    const unverified = {
      ...post,
      author: { ...post.author, is_verified: false },
    };
    expect(renderToString(<PostRow post={unverified} />)).not.toContain(
      "Verified account",
    );
  });
});
