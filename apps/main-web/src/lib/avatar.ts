// Avatar URL resolution. The API does not return avatar_url yet: public
// profiles carry avatar_media_id, and GET /api/v1/media/:id returns
// { media: { url } }. Post/comment authors and /auth/me carry neither, so
// fall back to the public profile by username. Every step is defensive:
// any failure resolves to null and the UI shows the initial letter.
import { apiRequest } from "./api";

export interface AvatarSource {
  avatar_url?: string | null;
  avatar_media_id?: string | null;
  username?: string | null;
}

/** Extract a URL from a media response ({media:{url}} or bare {url}). */
export function mediaUrlFrom(data: unknown): string | null {
  if (!data || typeof data !== "object") return null;
  const d = data as { media?: { url?: unknown; thumbnail_url?: unknown }; url?: unknown };
  const url = d.media?.url ?? d.url ?? d.media?.thumbnail_url;
  return typeof url === "string" && url ? url : null;
}

/** Extract avatar fields from a profile response ({profile:{...}} or bare). */
export function avatarSourceFromProfile(data: unknown): AvatarSource | null {
  if (!data || typeof data !== "object") return null;
  const d = data as { profile?: AvatarSource } & AvatarSource;
  const p = d.profile ?? d;
  if (!p || typeof p !== "object") return null;
  return {
    avatar_url: p.avatar_url ?? null,
    avatar_media_id: p.avatar_media_id ?? null,
  };
}

// Session cache: one in-flight/resolved promise per media id / username,
// so a comment thread full of repeat authors costs one request each.
// Failures are evicted so a later render can retry.
const cache = new Map<string, Promise<string | null>>();

function cached(key: string, load: () => Promise<string | null>): Promise<string | null> {
  let hit = cache.get(key);
  if (!hit) {
    hit = load().catch(() => null);
    cache.set(key, hit);
    void hit.then((url) => {
      if (!url && cache.get(key) === hit) cache.delete(key);
    });
  }
  return hit;
}

export function resolveAvatarUrl(source: AvatarSource): Promise<string | null> {
  if (source.avatar_url) return Promise.resolve(source.avatar_url);
  if (source.avatar_media_id) {
    const id = source.avatar_media_id;
    return cached(`media:${id}`, async () =>
      mediaUrlFrom(await apiRequest("GET", `/api/v1/media/${encodeURIComponent(id)}`)),
    );
  }
  if (source.username) {
    const username = source.username;
    return cached(`user:${username}`, async () => {
      const data = await apiRequest("GET", `/api/v1/users/${encodeURIComponent(username)}`);
      const profile = avatarSourceFromProfile(data);
      return profile ? resolveAvatarUrl(profile) : null;
    });
  }
  return Promise.resolve(null);
}

/**
 * Only http(s), blob (local file preview), data:image, and same-origin
 * relative URLs may reach an <img src>. Anything else (javascript:,
 * data:text/html, ...) resolves to null and the initial letter shows.
 */
export function safeImageUrl(url: string | null | undefined): string | null {
  if (!url) return null;
  if (url.startsWith("/") && !url.startsWith("//")) return url;
  try {
    const parsed = new URL(url);
    if (parsed.protocol === "https:" || parsed.protocol === "http:") return parsed.href;
    if (parsed.protocol === "blob:") return url;
    if (parsed.protocol === "data:" && /^data:image\//i.test(url)) return url;
    return null;
  } catch {
    return null;
  }
}
