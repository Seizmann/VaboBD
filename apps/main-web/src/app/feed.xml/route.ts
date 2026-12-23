import { SITE_URL, fetchPosts } from "@/lib/api";

function esc(s: string): string {
  return s.replace(/&/g, "&amp;").replace(/</g, "&lt;").replace(/>/g, "&gt;").replace(/"/g, "&quot;");
}

export async function GET() {
  const { posts } = await fetchPosts({ sort: "recent", limit: 30 });
  const items = posts
    .map(
      (p) => `    <item>
      <title>${esc(p.title)}</title>
      <link>${SITE_URL}/post/${p.slug}</link>
      <guid>${SITE_URL}/post/${p.slug}</guid>
      <description>${esc(p.excerpt)}</description>
      <author>${esc(p.author.display_name)}</author>
      <category>${esc(p.category.name)}</category>
      ${p.published_at ? `<pubDate>${new Date(p.published_at).toUTCString()}</pubDate>` : ""}
    </item>`,
    )
    .join("\n");
  const xml = `<?xml version="1.0" encoding="UTF-8"?>
<rss version="2.0">
  <channel>
    <title>VaboBD.top</title>
    <link>${SITE_URL}</link>
    <description>জানার জন্য, শেখার জন্য</description>
    <language>bn-BD</language>
${items}
  </channel>
</rss>`;
  return new Response(xml, {
    headers: { "Content-Type": "application/rss+xml; charset=utf-8" },
  });
}
