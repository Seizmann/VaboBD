// API client for the Go backend (docs/backend.md). Freshness policy:
// dynamic lists and counts (posts, search, categories, tags, profiles)
// are fetched no-store so a publish/follow/moderation change shows on
// the very next render instead of up to 60s later; the article body
// stays cached for 60s under a per-slug tag that the editor expires on
// publish/edit (app/actions.ts); media metadata is effectively immutable
// and caches for an hour. Reads degrade to empty data when the API is
// unreachable; auth calls run in the browser with credentials so the
// shared .vabobd.top session cookie flows.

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
export interface AuthorRef {
  username: string;
  display_name: string;
  avatar_media_id?: string | null;
  avatar_url?: string | null;
  // Staff-granted green verified badge (§4.1); not email verification.
  is_verified?: boolean;
}
export interface Post {
  id: string;
  title: string;
  slug: string;
  excerpt: string;
  status?: string;
  category: { name: string; slug: string };
  tags: string[];
  author: AuthorRef;
  featured_media_id: string | null;
  is_featured: boolean;
  is_ai_generated: boolean;
  view_count: number;
  like_count?: number;
  comment_count?: number;
  published_at: string | null;
  created_at: string;
  updated_at: string;
  block_json?: Block[];
  rejection_reason?: string | null;
  image_url?: string;
  image_alt?: string;
}
export type { Block } from "@vabobd/blocks";
import type { Block } from "@vabobd/blocks";
export interface Me {
  id: string;
  email: string;
  username: string;
  display_name: string;
  bio?: string;
  role: string;
  email_verified: boolean;
  trust_level: string;
  trainer_status: string;
  is_verified?: boolean;
  avatar_media_id?: string | null;
  avatar_url?: string | null;
}

async function getJSON<T>(
  path: string,
  cache: "fresh" | "media" = "fresh",
): Promise<T | null> {
  try {
    const res = await fetch(`${API_BASE}${path}`, {
      ...(cache === "media"
        ? { next: { revalidate: 3600 } }
        : { cache: "no-store" as const }),
      signal: AbortSignal.timeout(5000),
    });
    if (!res.ok) return null;
    return (await res.json()) as T;
  } catch {
    return null;
  }
}

type MediaRef = { url?: string; alt_text?: string };

async function withResolvedImages(
  posts: Post[],
  loadMedia: (mediaId: string) => Promise<MediaRef | null>,
): Promise<Post[]> {
  // One request per distinct featured image, however many posts share it.
  const cache = new Map<string, Promise<MediaRef | null>>();
  return Promise.all(
    posts.map(async (p) => {
      if (!p.featured_media_id || p.image_url) return p;
      let pending = cache.get(p.featured_media_id);
      if (!pending) {
        pending = loadMedia(p.featured_media_id).catch(() => null);
        cache.set(p.featured_media_id, pending);
      }
      const media = await pending;
      return media?.url
        ? { ...p, image_url: media.url, image_alt: media.alt_text ?? "" }
        : p;
    }),
  );
}

async function withImages(posts: Post[]): Promise<Post[]> {
  return withResolvedImages(posts, async (mediaId) => {
    const data = await getJSON<{ media?: MediaRef }>(
      `/api/v1/media/${encodeURIComponent(mediaId)}`,
      "media",
    );
    return data?.media ?? null;
  });
}

/**
 * Client-side twin of withImages for posts fetched in the browser
 * (LoadMore, bookmarks): the posts API returns featured_media_id only,
 * so resolve it to image_url via GET /api/v1/media/:id -> {media:{url}}.
 * Plain browser fetch (no Next-only options); any failure keeps the post
 * unchanged so ThumbArt falls back to its letter placeholder.
 */
export async function resolvePostImages(posts: Post[]): Promise<Post[]> {
  return withResolvedImages(posts, async (mediaId) => {
    const res = await fetchWithTimeout(
      `${API_BASE}/api/v1/media/${encodeURIComponent(mediaId)}`,
      {},
      5000,
    );
    if (!res.ok) return null;
    const data = (await res.json().catch(() => null)) as {
      media?: MediaRef;
    } | null;
    return data?.media ?? null;
  });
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

export interface SearchPage extends PostPage {
  total: number;
  query: string;
}

export async function fetchSearch(q: string, cursor?: string): Promise<SearchPage> {
  const params = new URLSearchParams({ q, limit: "20" });
  if (cursor) params.set("cursor", cursor);
  const data = await getJSON<SearchPage>(`/api/v1/search?${params}`);
  if (!data) return { posts: [], next_cursor: null, total: 0, query: q };
  return {
    posts: await withImages(data.posts ?? []),
    next_cursor: data.next_cursor ?? null,
    total: data.total ?? 0,
    query: data.query ?? q,
  };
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
      // Article body may stay cached (SEO/TTFB); the editor expires this
      // tag on publish/edit so the author still sees changes instantly.
      next: { revalidate: 60, tags: [`post-${slug}`] },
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
    // Author avatar: post payload has no avatar fields yet, so resolve via
    // the public profile (revalidated like the post itself).
    if (!post.author.avatar_url && !post.author.avatar_media_id) {
      const profile = await fetchProfile(post.author.username).catch(() => null);
      if (profile) {
        post.author.avatar_media_id = profile.avatar_media_id;
        post.author.avatar_url = profile.avatar_url ?? null;
        post.author.is_verified = profile.is_verified;
      }
    }
    return { post };
  } catch {
    return null;
  }
}

// --- Browser-side auth ---

export class ApiError extends Error {
  code: string;
  status?: number;
  constructor(code: string, message: string, status?: number) {
    super(message);
    this.code = code;
    this.status = status;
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
  email_not_verified: "আগে email verify করুন, তারপর পোস্ট করা যাবে।",
  duplicate_title: "একই শিরোনামে আপনার আরেকটা পোস্ট আগেই আছে। শিরোনাম বদলে দিন।",
  daily_post_limit: "আজকের পোস্টের সীমা শেষ। কাল আবার চেষ্টা করুন।",
  incomplete_post: "শিরোনাম, category আর লেখা — সব পূরণ করুন।",
  invalid_category: "Category বেছে নিন।",
  invalid_tags: "Tag ঠিকমতো দিন (English অক্ষর/সংখ্যা, সর্বোচ্চ ১০টা)।",
  invalid_title: "শিরোনাম দিন।",
  invalid_blocks: "লেখার কোনো অংশে সমস্যা আছে।",
  invalid_state: "এই অবস্থায় পোস্টটি জমা দেওয়া যাবে না।",
  media_not_configured: "ছবি আপলোড এখনো চালু হয়নি।",
  file_too_large: "ছবি ১০ MB-এর বেশি হতে পারবে না।",
  unsupported_format: "শুধু JPEG, PNG, WebP বা GIF ছবি দেওয়া যাবে।",
  invalid_image: "ছবিটা পড়া যাচ্ছে না। অন্য ছবি দিন।",
  quota_exceeded: "আজকের ছবি আপলোডের সীমা শেষ।",
  not_found: "পাওয়া যায়নি।",
  invalid_comment: "মন্তব্য ১–২০০০ অক্ষরের মধ্যে লিখুন।",
  too_many_links: "নতুন account থেকে মন্তব্যে সর্বোচ্চ ২টা link দেওয়া যায়।",
  reply_to_reply: "Reply-এর নিচে আর reply দেওয়া যায় না।",
  invalid_parent: "যে মন্তব্যের reply দিচ্ছেন সেটা পাওয়া যায়নি।",
  duplicate_report: "এটা আগেই report করেছেন। ধন্যবাদ, আমরা দেখছি।",
  invalid_report: "Report-এর তথ্য ঠিকমতো দিন।",
  cannot_follow_self: "নিজেকে follow করা যায় না।",
  forbidden: "এই কাজের অনুমতি নেই।",
  invalid_input: "তথ্যগুলো ঠিকমতো দিন।",
  invalid_method_type: "Payout মাধ্যম বেছে নিন (bKash/Nagad/Rocket/Bank)।",
  invalid_account_number: "Account/mobile নম্বরটি ঠিক নয়।",
  invalid_method: "Payout মাধ্যমটি পাওয়া যায়নি।",
  below_minimum: "পরিমাণ সর্বনিম্ন payout-এর চেয়ে কম।",
  insufficient_balance: "Withdrawable balance-এর চেয়ে বেশি তোলা যাবে না।",
  payout_open_exists: "আপনার একটি payout অনুরোধ ইতিমধ্যে চলমান আছে।",
  method_in_use: "চলমান payout অনুরোধে এই মাধ্যমটি ব্যবহৃত হচ্ছে।",
  too_many_methods: "অনেকগুলো payout মাধ্যম আছে; আগে একটি মুছুন।",
  reason_required: "কারণ লেখা বাধ্যতামূলক।",
  transaction_id_required: "Transaction ID (TrxID) দেওয়া বাধ্যতামূলক।",
  trainer_application_pending: "আপনার Trainer আবেদন ইতিমধ্যে review-তে আছে।",
  application_pending: "আপনার Trainer আবেদন ইতিমধ্যে review-তে আছে।",
  already_trainer: "আপনি ইতিমধ্যে Trainer।",
  invalid_message: "আবেদনের বার্তাটি লিখুন।",
  invalid_display_name: "নাম ১–৮০ অক্ষরের মধ্যে লিখুন।",
  invalid_bio: "Bio সর্বোচ্চ ২৮০ অক্ষরের হতে পারবে।",
  invalid_avatar: "Profile ছবি হিসেবে নিজের আপলোড করা ছবি দিন।",
};


/** Default browser-request timeout. A hung request must never wedge the
 *  UI (editor savingRef bug): every browser fetch aborts after this. */
export const API_TIMEOUT_MS = 15_000;

export interface RequestOptions {
  timeoutMs?: number;
}

async function fetchWithTimeout(
  url: string,
  init: RequestInit,
  timeoutMs = API_TIMEOUT_MS,
): Promise<Response> {
  const controller = new AbortController();
  const timer = setTimeout(() => controller.abort(), timeoutMs);
  try {
    return await fetch(url, { ...init, signal: controller.signal });
  } catch (err) {
    if (controller.signal.aborted) {
      throw new ApiError(
        "timeout",
        "Server সাড়া দিচ্ছে না। কিছুক্ষণ পরে আবার চেষ্টা করুন।",
      );
    }
    throw err;
  } finally {
    clearTimeout(timer);
  }
}

function networkError(err: unknown): ApiError {
  if (err instanceof ApiError) return err;
  return new ApiError("network", "Server-এ পৌঁছানো যাচ্ছে না। Internet connection দেখুন।");
}

export function errorMessage(code: string, fallback?: string): string {
  return ERROR_MESSAGES[code] ?? fallback ?? "কিছু একটা ভুল হয়েছে। আবার চেষ্টা করুন।";
}

export async function apiPost<T = { status: string }>(
  path: string,
  body: Record<string, unknown>,
  options?: RequestOptions,
): Promise<T> {
  let res: Response;
  try {
    res = await fetchWithTimeout(`${API_BASE}${path}`, {
      method: "POST",
      credentials: "include",
      headers: { "Content-Type": "application/json" },
      body: JSON.stringify(body),
    }, options?.timeoutMs);
  } catch (err) {
    throw networkError(err);
  }
  const data = (await res.json().catch(() => ({}))) as {
    error?: { code: string; message: string };
  } & T;
  if (!res.ok) {
    const code = data.error?.code ?? "unknown";
    throw new ApiError(code, errorMessage(code, data.error?.message), res.status);
  }
  return data;
}

/** Browser-side JSON request with session cookie (any method). */
export async function apiRequest<T>(
  method: string,
  path: string,
  body?: Record<string, unknown>,
  options?: RequestOptions,
): Promise<T> {
  let res: Response;
  try {
    res = await fetchWithTimeout(`${API_BASE}${path}`, {
      method,
      credentials: "include",
      headers: body ? { "Content-Type": "application/json" } : undefined,
      body: body ? JSON.stringify(body) : undefined,
    }, options?.timeoutMs);
  } catch (err) {
    throw networkError(err);
  }
  const data = (await res.json().catch(() => ({}))) as {
    error?: { code: string; message: string };
  } & T;
  if (!res.ok) {
    const code = data.error?.code ?? "unknown";
    throw new ApiError(code, errorMessage(code, data.error?.message), res.status);
  }
  return data;
}

export interface MediaUpload {
  id: string;
  url: string;
  thumbnail_url?: string;
  width: number;
  height: number;
  alt_text: string;
  duplicate?: boolean;
}

/** Upload through the backend image pipeline (never direct to R2). */
export async function uploadMedia(
  file: File,
  purpose: "inline" | "featured" | "avatar",
  altText = "",
): Promise<MediaUpload> {
  const form = new FormData();
  form.set("file", file);
  form.set("purpose", purpose);
  if (altText) form.set("alt_text", altText);
  let res: Response;
  try {
    // Image uploads (up to 10 MB) get longer than a JSON request.
    res = await fetchWithTimeout(`${API_BASE}/api/v1/media`, {
      method: "POST",
      credentials: "include",
      body: form,
    }, 60_000);
  } catch (err) {
    throw networkError(err);
  }
  const data = (await res.json().catch(() => ({}))) as {
    error?: { code: string; message: string };
    media?: MediaUpload;
  } & Partial<MediaUpload>;
  if (!res.ok) {
    const code = data.error?.code ?? "unknown";
    throw new ApiError(code, errorMessage(code, data.error?.message), res.status);
  }
  return (data.media ?? data) as MediaUpload;
}

export async function fetchMe(): Promise<Me | null> {
  try {
    const res = await fetchWithTimeout(`${API_BASE}/api/v1/auth/me`, {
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

// --- Engagement (step 9) ---

export interface CommentItem {
  id: string;
  post_id: string;
  parent_id: string | null;
  body: string;
  status: "visible" | "hidden" | "deleted";
  author: AuthorRef;
  edited: boolean;
  created_at: string;
  updated_at: string;
  replies?: CommentItem[];
}

export interface PublicProfile {
  username: string;
  display_name: string;
  bio: string;
  avatar_media_id: string | null;
  avatar_url?: string | null;
  trainer_status: string;
  is_founding_trainer: boolean;
  is_verified: boolean;
  trust_level: string;
  joined_at: string;
  post_count: number;
  follower_count: number;
  following_count: number;
  is_following: boolean;
  is_self: boolean;
}

export interface NotificationItem {
  id: string;
  type: string;
  payload: {
    title?: string;
    slug?: string;
    reason?: string;
    founding?: boolean;
    username?: string;
    amount?: string;
    amount_vabna?: number;
    transaction_id?: string;
  };
  read_at: string | null;
  created_at: string;
  actor: AuthorRef | null;
  post_slug: string | null;
  post_title: string | null;
  comment_id: string | null;
}

/** Server-side public profile; null when API down / user missing.
 *  Resolves avatar_media_id to avatar_url via {media:{url}} when present. */
export async function fetchProfile(username: string): Promise<PublicProfile | null> {
  const data = await getJSON<{ profile: PublicProfile }>(
    `/api/v1/users/${encodeURIComponent(username)}`,
  );
  const profile = data?.profile ?? null;
  if (profile?.avatar_media_id && !profile.avatar_url) {
    const media = await getJSON<{ media?: { url?: string } }>(
      `/api/v1/media/${encodeURIComponent(profile.avatar_media_id)}`,
      "media",
    );
    if (media?.media?.url) profile.avatar_url = media.media.url;
  }
  return profile;
}

/** Bangla label for a notification type (pure; unit-tested). Covers
 *  every type the backend creates: engagement, moderation, trainer,
 *  payout, and verified badge. */
export function notificationText(n: NotificationItem): string {
  const actor = n.actor?.display_name ?? "কেউ";
  const title = n.post_title ?? n.payload?.title ?? "আপনার পোস্ট";
  switch (n.type) {
    case "comment":
      return `${actor} আপনার পোস্টে মন্তব্য করেছেন: “${title}”`;
    case "reply":
      return `${actor} আপনার মন্তব্যের reply দিয়েছেন: “${title}”`;
    case "like":
      return `${actor} আপনার পোস্ট পছন্দ করেছেন: “${title}”`;
    case "follow":
      return `${actor} আপনাকে follow করছেন।`;
    case "account_verified":
      return "অভিনন্দন! আপনার account verified হয়েছে — নামের পাশে এখন সবুজ badge দেখাবে।";
    case "verification_removed":
      return "আপনার account-এর verified badge সরিয়ে নেওয়া হয়েছে।";
    case "post_approved":
      return `আপনার পোস্ট প্রকাশ হয়েছে: “${title}”`;
    case "post_rejected":
      return `আপনার পোস্ট প্রকাশ হয়নি: “${title}”${n.payload?.reason ? ` — কারণ: ${n.payload.reason}` : ""}`;
    case "trainer_approved":
      return n.payload?.founding
        ? "অভিনন্দন! আপনি Founding Trainer হয়েছেন।"
        : "অভিনন্দন! আপনি Trainer হয়েছেন।";
    case "trainer_rejected":
      return `আপনার Trainer আবেদন অনুমোদিত হয়নি।${n.payload?.reason ? ` কারণ: ${n.payload.reason}` : ""}`;
    case "trainer_revoked":
      return "আপনার Trainer badge সরিয়ে নেওয়া হয়েছে।";
    case "trainer_application_submitted":
      return `${actor} Trainer হওয়ার আবেদন করেছেন।`;
    case "payout_approved":
      return "আপনার payout অনুরোধ অনুমোদিত হয়েছে।";
    case "payout_completed":
      return `আপনার payout সম্পন্ন হয়েছে${n.payload?.amount ? `: ${n.payload.amount}` : ""}${n.payload?.transaction_id ? ` (TrxID: ${n.payload.transaction_id})` : ""}।`;
    case "payout_rejected":
      return `আপনার payout অনুরোধ বাতিল হয়েছে।${n.payload?.reason ? ` কারণ: ${n.payload.reason}` : ""}`;
    default:
      return "নতুন notification";
  }
}

/** Where a notification click should land (pure; unit-tested). Null
 *  means no sensible destination (e.g. verified-badge notices) — the
 *  list still marks those read on click. */
export function notificationHref(n: NotificationItem): string | null {
  switch (n.type) {
    case "comment":
    case "reply":
    case "like":
    case "post_approved":
      if (!n.post_slug) return null;
      return n.comment_id
        ? `/post/${n.post_slug}#comment-${n.comment_id}`
        : `/post/${n.post_slug}`;
    case "post_rejected":
      // The post is not public; the author manages it from My Posts.
      return "/my-posts";
    case "follow":
    case "trainer_application_submitted":
      return n.actor ? `/@${n.actor.username}` : null;
    case "trainer_approved":
    case "trainer_rejected":
    case "trainer_revoked":
      return "/trainer/apply";
    case "payout_approved":
    case "payout_completed":
    case "payout_rejected":
      return "/wallet";
    default:
      return null;
  }
}

/**
 * Safe post-login redirect target. Accepts same-site paths and the OAuth
 * authorize endpoint on the API host (GitHub-style MCP consent flow).
 * Anything else returns null so login falls back to home — no open
 * redirect.
 */
export function safeNext(raw: string | null): string | null {
  if (!raw) return null;
  if (raw.startsWith("/") && !raw.startsWith("//")) return raw;
  try {
    const u = new URL(raw);
    const api = new URL(API_BASE);
    if (u.origin === api.origin && u.pathname === "/oauth/authorize") {
      return u.toString();
    }
  } catch {
    return null;
  }
  return null;
}
