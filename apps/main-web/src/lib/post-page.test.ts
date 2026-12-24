import { describe, expect, it } from "vitest";
import {
  countWords,
  extractToc,
  isExternalUrl,
  readingTimeMinutes,
  shareTargets,
} from "./post-page";

describe("isExternalUrl", () => {
  it("flags other sites, not same-site or subdomains", () => {
    expect(isExternalUrl("https://open.spotify.com", "vabobd.top")).toBe(true);
    expect(isExternalUrl("https://example.com/page", "vabobd.top")).toBe(true);
    expect(isExternalUrl("https://vabobd.top/post/x", "vabobd.top")).toBe(false);
    expect(isExternalUrl("https://api.vabobd.top/x", "vabobd.top")).toBe(false);
    expect(isExternalUrl("/post/x", "vabobd.top")).toBe(false);
    expect(isExternalUrl("#section-2", "vabobd.top")).toBe(false);
    expect(isExternalUrl("mailto:a@b.com", "vabobd.top")).toBe(false);
    expect(isExternalUrl("tel:+8801000000000", "vabobd.top")).toBe(false);
  });
});

describe("extractToc", () => {
  it("collects headings with stable anchor ids", () => {
    const toc = extractToc([
      { type: "paragraph", text: "ভূমিকা" },
      { type: "heading", level: 2, text: "প্রথম অংশ" },
      { type: "heading", level: 3, text: "উপ-অংশ" },
      { type: "heading", level: 2, text: "  " },
    ]);
    expect(toc).toEqual([
      { id: "section-2", text: "প্রথম অংশ", level: 2 },
      { id: "section-3", text: "উপ-অংশ", level: 3 },
    ]);
  });
});

describe("reading time", () => {
  it("counts words across block types", () => {
    const blocks = [
      { type: "paragraph", text: "এক দুই তিন চার পাঁচ" },
      { type: "list", items: ["ছয় সাত", { text: "আট" }] },
      { type: "callout", title: "টিপস", text: "নয় দশ" },
    ];
    expect(countWords(blocks)).toBe(11);
    expect(readingTimeMinutes(blocks)).toBe(1);
    expect(readingTimeMinutes(undefined)).toBe(1);
  });
});

describe("shareTargets", () => {
  it("builds encoded share URLs", () => {
    const targets = shareTargets("https://vabobd.top/post/x", "আমার পোস্ট");
    expect(targets.map((t) => t.id)).toEqual(["facebook", "whatsapp", "telegram", "x"]);
    expect(targets[0].href).toContain(encodeURIComponent("https://vabobd.top/post/x"));
  });
});
