import { describe, expect, it } from "vitest";
import {
  buildPagesUrlset,
  buildSitemapIndex,
  buildUrlset,
  parseSitemapFile,
  sitemapPageCount,
} from "./sitemap";

describe("parseSitemapFile", () => {
  it("parses per-kind paginated files and pages", () => {
    expect(parseSitemapFile("posts-1.xml")).toEqual({ kind: "posts", page: 1 });
    expect(parseSitemapFile("authors-12.xml")).toEqual({ kind: "authors", page: 12 });
    expect(parseSitemapFile("tags-2.xml")).toEqual({ kind: "tags", page: 2 });
    expect(parseSitemapFile("categories-1.xml")).toEqual({ kind: "categories", page: 1 });
    expect(parseSitemapFile("pages.xml")).toEqual({ kind: "pages", page: 1 });
  });
  it("rejects unknown or malformed files", () => {
    expect(parseSitemapFile("posts.xml")).toBeNull();
    expect(parseSitemapFile("posts-0.xml")).toBeNull();
    expect(parseSitemapFile("users-1.xml")).toBeNull();
    expect(parseSitemapFile("../posts-1.xml")).toBeNull();
  });
});

describe("sitemapPageCount", () => {
  it("always lists at least one page per kind", () => {
    expect(sitemapPageCount(0)).toBe(1);
    expect(sitemapPageCount(1000)).toBe(1);
    expect(sitemapPageCount(1001)).toBe(2);
    expect(sitemapPageCount(2500)).toBe(3);
  });
});

describe("buildUrlset", () => {
  it("maps authors to profile URLs with lastmod", () => {
    const xml = buildUrlset("authors", [
      { slug: "rahim", updated_at: "2026-12-24T10:00:00Z" },
    ]);
    expect(xml).toContain("<loc>https://vabobd.top/profile/rahim</loc>");
    expect(xml).toContain("<lastmod>2026-12-24T10:00:00Z</lastmod>");
    expect(xml).toContain('xmlns="http://www.sitemaps.org/schemas/sitemap/0.9"');
  });
  it("maps tags, categories and posts to their routes", () => {
    expect(buildUrlset("tags", [{ slug: "bkash", updated_at: "2026-12-24T10:00:00Z" }]))
      .toContain("/tag/bkash</loc>");
    expect(buildUrlset("categories", [{ slug: "tech", updated_at: "2026-12-24T10:00:00Z" }]))
      .toContain("/category/tech</loc>");
    expect(buildUrlset("posts", [{ slug: "hello", updated_at: "2026-12-24T10:00:00Z" }]))
      .toContain("/post/hello</loc>");
  });
});

describe("index and pages", () => {
  it("index points at the per-kind files", () => {
    const xml = buildSitemapIndex([{ file: "pages.xml" }, { file: "authors-1.xml" }]);
    expect(xml).toContain("<sitemapindex");
    expect(xml).toContain("<loc>https://vabobd.top/sitemaps/pages.xml</loc>");
    expect(xml).toContain("<loc>https://vabobd.top/sitemaps/authors-1.xml</loc>");
  });
  it("pages sitemap holds home and legal pages", () => {
    const xml = buildPagesUrlset();
    expect(xml).toContain("<loc>https://vabobd.top</loc>");
    expect(xml).toContain("<loc>https://vabobd.top/privacy</loc>");
    expect(xml).toContain("<loc>https://vabobd.top/earning-rules</loc>");
  });
});
