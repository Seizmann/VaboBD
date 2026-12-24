import type { MetadataRoute } from "next";
import { SITE_URL, fetchCategories, fetchPosts } from "@/lib/api";

export default async function sitemap(): Promise<MetadataRoute.Sitemap> {
  const [categories, recent] = await Promise.all([
    fetchCategories(),
    fetchPosts({ sort: "recent", limit: 50 }),
  ]);
  return [
    { url: SITE_URL, changeFrequency: "hourly", priority: 1 },
    { url: `${SITE_URL}/categories`, changeFrequency: "daily", priority: 0.8 },
    ...["about", "contact", "privacy", "terms", "content-policy", "earning-rules", "ai-policy"].map(
      (slug) => ({
        url: `${SITE_URL}/${slug}`,
        changeFrequency: "monthly" as const,
        priority: 0.5,
      }),
    ),
    ...categories.map((c) => ({
      url: `${SITE_URL}/category/${c.slug}`,
      changeFrequency: "daily" as const,
      priority: 0.7,
    })),
    ...recent.posts.map((p) => ({
      url: `${SITE_URL}/post/${p.slug}`,
      lastModified: p.updated_at,
      changeFrequency: "weekly" as const,
      priority: 0.9,
    })),
  ];
}
