import {
  SITEMAP_HEADERS,
  SITEMAP_KINDS,
  buildSitemapIndex,
  fetchSitemapPage,
  sitemapFileName,
  sitemapPageCount,
} from "@/lib/sitemap";

// /sitemap.xml — index of the per-kind dynamic sitemaps under
// /sitemaps/ (pages, posts, authors, tags, categories). Each kind is
// paginated from the backend inventory total, so the index grows
// with the site instead of truncating at the newest entries.
export async function GET() {
  const kinds = await Promise.all(
    SITEMAP_KINDS.map(async (kind) => ({ kind, first: await fetchSitemapPage(kind, 1) })),
  );
  const files: { file: string; lastModified?: string }[] = [{ file: "pages.xml" }];
  for (const { kind, first } of kinds) {
    const pages = sitemapPageCount(first.total);
    for (let page = 1; page <= pages; page++) {
      files.push({
        file: sitemapFileName(kind, page),
        // Entries are newest-first, so page 1's first entry is the
        // kind's latest change.
        lastModified: page === 1 ? first.entries[0]?.updated_at : undefined,
      });
    }
  }
  return new Response(buildSitemapIndex(files), { headers: SITEMAP_HEADERS });
}
