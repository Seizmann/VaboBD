"use server";

// Cache expiry for the one deliberately-cached read: the article body
// (60s, tagged post-<slug> in lib/api.ts). The editor calls this after
// publishing or editing a published post so the change is visible
// immediately instead of after the revalidation window. Lists and
// counts are no-store and need no expiry.
//
// This action is callable by anyone who can load the site; the worst
// case is expiring one article's cache entry early (a single backend
// refetch), which the 60s window already allows. The slug is validated
// so the tag namespace cannot be probed with arbitrary strings.

import { updateTag } from "next/cache";

const SLUG_RE = /^[a-z0-9][a-z0-9-]{0,199}$/i;

export async function expirePostCache(slug: string): Promise<void> {
  if (typeof slug !== "string" || !SLUG_RE.test(slug)) return;
  updateTag(`post-${slug}`);
}
