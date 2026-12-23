// API client for the Go backend (docs/backend.md). Public reads are
// server-fetched with revalidation and degrade to empty data when the API
// is unreachable (backend may not be deployed yet); auth calls run in the
// browser with credentials so the shared .vabobd.top session cookie flows.

export const API_BASE =
  process.env.NEXT_PUBLIC_API_BASE_URL?.replace(/\/$/, "") ??
  "https://api.vabobd.top";
export const SITE_URL =
  process.env.NEXT_PUBLIC_SITE_URL?.replace(/\/$/, "") ?? "https://vabobd.top";

export interface Category {
  name: string;
  slug: string;
  description?: string;
  post_count: number;
}
export interface Tag {
  name: string;
  slug: string;
  post_count: number;
}
export interface Post {
  id: string;
  title: string;
  slug: string;
  excerpt: string;
  status?: string;
  category: { name: string; slug: string };
  tags: string[];
  author: { username: string; display_name: string };
  featured_media_id: string | null;
  is_featured: boolean;
  is_ai_generated: boolean;
  view_count: number;
  published_at: string | null;
  created_at: string;
  updated_at: string;
  block_json?: Block[];
  image_url?: string;
  image_alt?: string;
}
export interface Block {
  type: string;
  [key: string]: unknown;
}
export interface Me {
  id: string;
  email: string;
  username: string;
  display_name: string;
  role: string;
  email_verified: boolean;
  trust_level: string;
  trainer_status: string;
}

async function getJSON<T>(path: string): Promise<T | null> {
  try {
    const res = await fetch(`${API_BASE}${path}`, {
      next: { revalidate: 60 },
      signal: AbortSignal.timeout(5000),
    });
    if (!res.ok) return null;
    return (await res.json()) as T;
  } catch {
    return null;
  }
}

async function withImages(posts: Post[]): Promise<Post[]> {
  return Promise.all(
    posts.map(async (p) => {
      if (!p.featured_media_id) return p;
      const media = await getJSON<{ url?: string; alt_text?: string }>(
        `/api/v1/media/${p.featured_media_id}`,
      );
      return media?.url
        ? { ...p, image_url: media.url, image_alt: media.alt_text ?? "" }
        : p;
    }),
  );
}

export interface PostPage {
  posts: Post[];
  next_cursor: string | null;
}

export async function fetchPosts(params: {
  sort?: "recent" | "hot" | "featured";
  category?: string;
  tag?: string;
  author?: string;
  cursor?: string;
  limit?: number;
}): Promise<PostPage> {
  const q = new URLSearchParams();
  if (params.sort) q.set("sort", params.sort);
  if (params.category) q.set("category", params.category);
  if (params.tag) q.set("tag", params.tag);
  if (params.author) q.set("author", params.author);
  if (params.cursor) q.set("cursor", params.cursor);
  q.set("limit", String(params.limit ?? 20));
  const data = await getJSON<PostPage>(`/api/v1/posts?${q}`);
  if (!data) return { posts: [], next_cursor: null };
  return { posts: await withImages(data.posts ?? []), next_cursor: data.next_cursor ?? null };
}

export async function fetchCategories(): Promise<Category[]> {
  const data = await getJSON<{ categories: Category[] }>("/api/v1/categories");
  return data?.categories ?? [];
}

export async function fetchTags(limit = 30): Promise<Tag[]> {
  const data = await getJSON<{ tags: Tag[] }>(`/api/v1/tags?limit=${limit}`);
  return data?.tags ?? [];
}

/** Returns the post, a redirect slug for old URLs, or null. */
export async function fetchPost(
  slug: string,
): Promise<{ post: Post } | { redirect: string } | null> {
  try {
    const res = await fetch(`${API_BASE}/api/v1/posts/${encodeURIComponent(slug)}`, {
      next: { revalidate: 60 },
      redirect: "manual",
      signal: AbortSignal.timeout(5000),
    });
    if (res.status >= 300 && res.status < 400) {
      const loc = res.headers.get("location") ?? "";
      const match = loc.match(/\/api\/v1\/posts\/(.+)$/);
      if (match) return { redirect: decodeURIComponent(match[1]) };
      return null;
    }
    if (!res.ok) return null;
    const data = (await res.json()) as { post: Post };
    const [post] = await withImages([data.post]);
    return { post };
  } catch {
    return null;
  }
}

// --- Browser-side auth ---

export class ApiError extends Error {
  code: string;
  constructor(code: string, message: string) {
    super(message);
    this.code = code;
  }
}

const ERROR_MESSAGES: Record<string, string> = {
  invalid_credentials: "Email বা password ভুল। আবার চেষ্টা করুন।",
  email_taken: "এই email দিয়ে আগেই account আছে। Login করুন।",
  username_taken: "এই username অন্য কেউ নিয়েছে। অন্য একটা বেছে নিন।",
  account_not_active: "Account-টি সক্রিয় নয়।",
  totp_required: "Authenticator app-এর 6 সংখ্যার code দিন।",
  totp_invalid: "2FA code ভুল। আবার চেষ্টা করুন।",
  rate_limited: "অনেকবার চেষ্টা হয়েছে। কিছুক্ষণ পরে আবার চেষ্টা করুন।",
  token_invalid: "Link-টি ভুল বা মেয়াদ শেষ। নতুন link নিন।",
  validation_error: "তথ্যগুলো ঠিকমতো দিন।",
  google_not_configured: "Google login এখনো চালু হয়নি।",
  google_link_required:
    "এই email-এর account আছে কিন্তু verified নয়। আগে password দিয়ে login করে তারপর Google link করুন।",
  unauthorized: "আগে login করুন।",
};

export function errorMessage(code: string, fallback?: string): string {
  return ERROR_MESSAGES[code] ?? fallback ?? "কিছু একটা ভুল হয়েছে। আবার চেষ্টা করুন।";
}

export async function apiPost<T = { status: string }>(
  path: string,
  body: Record<string, unknown>,
): Promise<T> {
  let res: Response;
  try {
    res = await fetch(`${API_BASE}${path}`, {
      method: "POST",
      credentials: "include",
      headers: { "Content-Type": "application/json" },
      body: JSON.stringify(body),
    });
  } catch {
    throw new ApiError("network", "Server-এ পৌঁছানো যাচ্ছে না। Internet connection দেখুন।");
  }
  const data = (await res.json().catch(() => ({}))) as {
    error?: { code: string; message: string };
  } & T;
  if (!res.ok) {
    const code = data.error?.code ?? "unknown";
    throw new ApiError(code, errorMessage(code, data.error?.message));
  }
  return data;
}

export async function fetchMe(): Promise<Me | null> {
  try {
    const res = await fetch(`${API_BASE}/api/v1/auth/me`, {
      credentials: "include",
    });
    if (!res.ok) return null;
    return (await res.json()) as Me;
  } catch {
    return null;
  }
}

export function formatDate(iso: string | null): string {
  if (!iso) return "";
  const d = new Date(iso);
  if (Number.isNaN(d.getTime())) return "";
  return new Intl.DateTimeFormat("bn-BD", {
    day: "numeric",
    month: "long",
    year: "numeric",
  }).format(d);
}

export function formatCount(n: number): string {
  return new Intl.NumberFormat("bn-BD").format(n);
}
