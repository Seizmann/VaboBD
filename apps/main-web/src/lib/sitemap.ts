// Per-kind dynamic sitemaps (REQUIREMENT.md §14.2).
//
// /sitemap.xml is an index pointing at one sitemap per content kind,
// each paginated so no kind ever exceeds the sitemap protocol limits
// or silently drops older URLs:
//   /sitemaps/pages.xml        static pages (home, legal, ...)
//   /sitemaps/posts-1.xml      published posts, newest first
//   /sitemaps/authors-1.xml    authors with a published post
//   /sitemaps/tags-1.xml       tags used by published posts
//   /sitemaps/categories-1.xml active categories
// Data comes from the backend inventory API (GET /api/v1/sitemap/:kind),
// which returns the complete paginated list, unlike the UI list
// endpoints that cap at 50.

import { API_BASE, SITE_URL } from "@/lib/api";

export const SITEMAP_KINDS = ["posts", "authors", "tags", "categories"] as const;
export type SitemapKind = (typeof SITEMAP_KINDS)[number];

/** URLs per sitemap file; well under the 50,000 protocol limit. */
export const SITEMAP_PAGE_SIZE = 1000;

export interface SitemapEntry {
  slug: string;
  updated_at: string;
}

export interface SitemapPage {
  entries: SitemapEntry[];
  total: number;
}

const KIND_PATH: Record<SitemapKind, string> = {
  posts: "/post",
  authors: "/profile",
  tags: "/tag",
  categories: "/category",
};

const KIND_META: Record<
  SitemapKind,
  { changeFrequency: string; priority: string }
> = {
  posts: { changeFrequency: "weekly", priority: "0.9" },
  authors: { changeFrequency: "weekly", priority: "0.6" },
  tags: { changeFrequency: "daily", priority: "0.5" },
  categories: { changeFrequency: "daily", priority: "0.7" },
};

/** Fixed public routes for /sitemaps/pages.xml. */
export const STATIC_PAGES: { path: string; changeFrequency: string; priority: string }[] = [
  { path: "", changeFrequency: "hourly", priority: "1.0" },
  { path: "/categories", changeFrequency: "daily", priority: "0.8" },
  ...["about", "contact", "privacy", "terms", "content-policy", "earning-rules", "ai-policy"].map(
    (slug) => ({ path: `/${slug}`, changeFrequency: "monthly", priority: "0.5" }),
  ),
];

export function sitemapFileName(kind: SitemapKind, page: number): string {
  return `${kind}-${page}.xml`;
}

export function sitemapPageCount(total: number): number {
  return Math.max(1, Math.ceil(total / SITEMAP_PAGE_SIZE));
}

/** Parse "posts-2.xml" / "pages.xml"; null for anything else. */
export function parseSitemapFile(
  file: string,
): { kind: SitemapKind | "pages"; page: number } | null {
  if (file === "pages.xml") return { kind: "pages", page: 1 };
  const m = file.match(/^(posts|authors|tags|categories)-([1-9]\d*)\.xml$/);
  if (!m) return null;
  return { kind: m[1] as SitemapKind, page: Number(m[2]) };
}

function esc(s: string): string {
  return s
    .replace(/&/g, "&amp;")
    .replace(/</g, "&lt;")
    .replace(/>/g, "&gt;")
    .replace(/"/g, "&quot;");
}

function urlTag(loc: string, lastModified: string | undefined, changeFrequency: string, priority: string): string {
  const lastmod = lastModified ? `\n    <lastmod>${esc(lastModified)}</lastmod>` : "";
  return `  <url>\n    <loc>${esc(loc)}</loc>${lastmod}\n    <changefreq>${changeFrequency}</changefreq>\n    <priority>${priority}</priority>\n  </url>`;
}

export function buildUrlset(kind: SitemapKind, entries: SitemapEntry[]): string {
  const meta = KIND_META[kind];
  const urls = entries.map((e) =>
    urlTag(
      `${SITE_URL}${KIND_PATH[kind]}/${encodeURIComponent(e.slug)}`,
      e.updated_at,
      meta.changeFrequency,
      meta.priority,
    ),
  );
  return xmlDocument("urlset", urls);
}

export function buildPagesUrlset(): string {
  const urls = STATIC_PAGES.map((p) =>
    urlTag(`${SITE_URL}${p.path}`, undefined, p.changeFrequency, p.priority),
  );
  return xmlDocument("urlset", urls);
}

export function buildSitemapIndex(files: { file: string; lastModified?: string }[]): string {
  const tags = files.map((f) => {
    const lastmod = f.lastModified ? `\n    <lastmod>${esc(f.lastModified)}</lastmod>` : "";
    return `  <sitemap>\n    <loc>${esc(`${SITE_URL}/sitemaps/${f.file}`)}</loc>${lastmod}\n  </sitemap>`;
  });
  return xmlDocument("sitemapindex", tags);
}

function xmlDocument(root: "urlset" | "sitemapindex", children: string[]): string {
  return `<?xml version="1.0" encoding="UTF-8"?>\n<${root} xmlns="http://www.sitemaps.org/schemas/sitemap/0.9">\n${children.join("\n")}\n</${root}>\n`;
}

export const SITEMAP_HEADERS = {
  "Content-Type": "application/xml; charset=utf-8",
  "Cache-Control": "public, max-age=3600, s-maxage=3600",
};

/**
 * One page of a kind's inventory from the backend. Degrades to an
 * empty page when the API is unreachable, like the other public
 * reads, so the sitemap still serves instead of erroring.
 */
export async function fetchSitemapPage(kind: SitemapKind, page: number): Promise<SitemapPage> {
  const offset = (page - 1) * SITEMAP_PAGE_SIZE;
  try {
    const res = await fetch(
      `${API_BASE}/api/v1/sitemap/${kind}?limit=${SITEMAP_PAGE_SIZE}&offset=${offset}`,
      { next: { revalidate: 3600 }, signal: AbortSignal.timeout(5000) },
    );
    if (!res.ok) return { entries: [], total: 0 };
    const data = (await res.json()) as Partial<SitemapPage>;
    return { entries: data.entries ?? [], total: data.total ?? 0 };
  } catch {
    return { entries: [], total: 0 };
  }
}
