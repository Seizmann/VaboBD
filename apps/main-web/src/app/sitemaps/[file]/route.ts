import {
  SITEMAP_HEADERS,
  buildPagesUrlset,
  buildUrlset,
  fetchSitemapPage,
  parseSitemapFile,
  sitemapPageCount,
} from "@/lib/sitemap";

// /sitemaps/<kind>-<page>.xml — one dynamic sitemap per content kind
// (posts, authors, tags, categories), plus /sitemaps/pages.xml for
// the static routes. Listed by the /sitemap.xml index.
export async function GET(
  _request: Request,
  { params }: { params: Promise<{ file: string }> },
) {
  const { file } = await params;
  const parsed = parseSitemapFile(file);
  if (!parsed) return new Response("Not found", { status: 404 });
  if (parsed.kind === "pages") {
    return new Response(buildPagesUrlset(), { headers: SITEMAP_HEADERS });
  }
  const { entries, total } = await fetchSitemapPage(parsed.kind, parsed.page);
  if (total > 0 && parsed.page > sitemapPageCount(total)) {
    return new Response("Not found", { status: 404 });
  }
  return new Response(buildUrlset(parsed.kind, entries), { headers: SITEMAP_HEADERS });
}
