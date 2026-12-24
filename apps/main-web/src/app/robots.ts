import type { MetadataRoute } from "next";
import { SITE_URL } from "@/lib/api";

export default function robots(): MetadataRoute.Robots {
  return {
    rules: {
      userAgent: "*",
      allow: "/",
      disallow: ["/login", "/register", "/verify-email", "/forgot-password", "/reset-password", "/auth/", "/search", "/write", "/my-posts", "/notifications", "/bookmarks", "/wallet", "/settings/"],
    },
    sitemap: `${SITE_URL}/sitemap.xml`,
  };
}
