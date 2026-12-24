"use client";

// Engagement UI (roadmap step 9): like/bookmark/report on posts, threaded
// comments, follow button, notifications list, bookmarks list. All calls go
// through the Go API with the session cookie; Bangla errors from api.ts.

import { useCallback, useEffect, useState } from "react";
import Link from "next/link";
import { useRouter } from "next/navigation";
import {
  ApiError,
  apiRequest,
  fetchMe,
  formatCount,
  formatDate,
  notificationText,
  resolvePostImages,
  type CommentItem,
  type Me,
  type NotificationItem,
  type Post,
} from "@/lib/api";
import { Avatar, PostList } from "./ui";
import { VerifiedBadge } from "./verified-badge";

function useMe(): Me | null | undefined {
  const [me, setMe] = useState<Me | null | undefined>(undefined);
  useEffect(() => {
    let alive = true;
    fetchMe().then((m) => alive && setMe(m));
    return () => {
      alive = false;
    };
  }, []);
  return me;
}

const REPORT_REASONS: { value: string; label: string }[] = [
  { value: "spam", label: "Spam / বিজ্ঞাপন" },
  { value: "false_claim", label: "ভুল তথ্য" },
  { value: "fraud", label: "প্রতারণা" },
  { value: "harassment", label: "হয়রানি / আপত্তিকর" },
  { value: "copyright", label: "Copyright লঙ্ঘন" },
  { value: "other", label: "অন্যান্য" },
];

export function ReportButton({
  targetType,
  targetId,
  label = "Report করুন",
}: {
  targetType: "post" | "comment" | "user";
  targetId: string;
  label?: string;
}) {
  const router = useRouter();
  const [open, setOpen] = useState(false);
  const [reason, setReason] = useState("spam");
  const [details, setDetails] = useState("");
  const [state, setState] = useState<"idle" | "busy" | "done">("idle");
  const [error, setError] = useState("");

  if (state === "done") return <span className="eng-note">Report পাঠানো হয়েছে। ধন্যবাদ।</span>;
  if (!open) {
    return (
      <button type="button" className="report-link" onClick={() => setOpen(true)}>
        {label}
      </button>
    );
  }
  return (
    <form
      className="report-form"
      onSubmit={async (e) => {
        e.preventDefault();
        setState("busy");
        setError("");
        try {
          await apiRequest("POST", "/api/v1/reports", {
            target_type: targetType,
            target_id: targetId,
            reason,
            details,
          });
          setState("done");
        } catch (err) {
          if (err instanceof ApiError && err.code === "unauthorized") {
            router.push("/login");
            return;
          }
          setError(err instanceof Error ? err.message : "Report পাঠানো যায়নি।");
          setState("idle");
        }
      }}
    >
      <label>
        কারণ
        <select value={reason} onChange={(e) => setReason(e.target.value)}>
          {REPORT_REASONS.map((r) => (
            <option key={r.value} value={r.value}>
              {r.label}
            </option>
          ))}
        </select>
      </label>
      <label>
        বিস্তারিত (ঐচ্ছিক)
        <textarea
          value={details}
          maxLength={1000}
          onChange={(e) => setDetails(e.target.value)}
          rows={2}
        />
      </label>
      {error ? <p className="form-error">{error}</p> : null}
      <div className="eng-row">
        <button type="submit" className="like-btn" disabled={state === "busy"}>
          Report পাঠান
        </button>
        <button type="button" className="report-link" onClick={() => setOpen(false)}>
          বাতিল
        </button>
      </div>
    </form>
  );
}

interface EngagementState {
  liked: boolean;
  bookmarked: boolean;
  like_count: number;
  comment_count: number;
}

export function PostEngagement({
  slug,
  postId,
  initialLikeCount = 0,
  initialCommentCount = 0,
}: {
  slug: string;
  postId: string;
  initialLikeCount?: number;
  initialCommentCount?: number;
}) {
  const router = useRouter();
  const [state, setState] = useState<EngagementState>({
    liked: false,
    bookmarked: false,
    like_count: initialLikeCount,
    comment_count: initialCommentCount,
  });
  const [error, setError] = useState("");

  useEffect(() => {
    let alive = true;
    apiRequest<EngagementState>("GET", `/api/v1/posts/${encodeURIComponent(slug)}/engagement`)
      .then((d) => alive && setState(d))
      .catch(() => {});
    return () => {
      alive = false;
    };
  }, [slug]);

  async function toggle(kind: "like" | "bookmark") {
    const active = kind === "like" ? state.liked : state.bookmarked;
    const prev = state;
    // Optimistic update, rolled back on failure.
    setState((s) => ({
      ...s,
      liked: kind === "like" ? !s.liked : s.liked,
      bookmarked: kind === "bookmark" ? !s.bookmarked : s.bookmarked,
      like_count: kind === "like" ? s.like_count + (active ? -1 : 1) : s.like_count,
    }));
    setError("");
    try {
      const data = await apiRequest<{ liked?: boolean; bookmarked?: boolean; like_count?: number }>(
        active ? "DELETE" : "POST",
        `/api/v1/posts/${encodeURIComponent(slug)}/${kind}`,
      );
      setState((s) => ({
        ...s,
        liked: data.liked ?? s.liked,
        bookmarked: data.bookmarked ?? s.bookmarked,
        like_count: data.like_count ?? s.like_count,
      }));
    } catch (err) {
      setState(prev);
      if (err instanceof ApiError && err.code === "unauthorized") {
        router.push("/login");
        return;
      }
      setError(err instanceof Error ? err.message : "কিছু একটা ভুল হয়েছে।");
    }
  }

  return (
    <div>
      <div className="post-actions">
        <button
          type="button"
          className={`like-btn${state.liked ? " active" : ""}`}
          aria-pressed={state.liked}
          onClick={() => toggle("like")}
        >
          {state.liked ? "♥" : "♡"} পছন্দ · {formatCount(state.like_count)}
        </button>
        <a href="#comments" className="like-btn">
          মন্তব্য · {formatCount(state.comment_count)}
        </a>
        <button
          type="button"
          className={`like-btn${state.bookmarked ? " active" : ""}`}
          aria-pressed={state.bookmarked}
          onClick={() => toggle("bookmark")}
        >
          {state.bookmarked ? "সংরক্ষিত ✓" : "সংরক্ষণ করুন"}
        </button>
        <ReportButton targetType="post" targetId={postId} />
      </div>
      {error ? <p className="form-error">{error}</p> : null}
    </div>
  );
}

export function FollowButton({ username }: { username: string }) {
  const router = useRouter();
  const me = useMe();
  const [following, setFollowing] = useState<boolean | null>(null);
  const [count, setCount] = useState<number | null>(null);
  const [error, setError] = useState("");

  useEffect(() => {
    let alive = true;
    apiRequest<{ profile: { is_following: boolean; follower_count: number; is_self: boolean } }>(
      "GET",
      `/api/v1/users/${encodeURIComponent(username)}`,
    )
      .then((d) => {
        if (!alive) return;
        setFollowing(d.profile.is_following);
        setCount(d.profile.follower_count);
      })
      .catch(() => {});
    return () => {
      alive = false;
    };
  }, [username]);

  if (me && me.username === username) return null;
  return (
    <span className="follow-wrap">
      <button
        type="button"
        className={`like-btn${following ? " active" : ""}`}
        aria-pressed={!!following}
        onClick={async () => {
          if (!me) {
            router.push("/login");
            return;
          }
          const prev = following;
          setFollowing(!prev);
          setError("");
          try {
            const data = await apiRequest<{ following: boolean; follower_count: number }>(
              prev ? "DELETE" : "POST",
              `/api/v1/users/${encodeURIComponent(username)}/follow`,
            );
            setFollowing(data.following);
            setCount(data.follower_count);
          } catch (err) {
            setFollowing(prev);
            setError(err instanceof Error ? err.message : "কিছু একটা ভুল হয়েছে।");
          }
        }}
      >
        {following ? "Following ✓" : "Follow করুন"}
        {count !== null ? ` · ${formatCount(count)}` : ""}
      </button>
      {error ? <span className="eng-note">{error}</span> : null}
    </span>
  );
}

// --- Comments ---

function CommentForm({
  slug,
  parentId,
  placeholder,
  submitLabel,
  onDone,
  onCancel,
}: {
  slug: string;
  parentId?: string;
  placeholder: string;
  submitLabel: string;
  onDone: (c: CommentItem) => void;
  onCancel?: () => void;
}) {
  const [body, setBody] = useState("");
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");
  return (
    <form
      className="comment-form"
      onSubmit={async (e) => {
        e.preventDefault();
        setBusy(true);
        setError("");
        try {
          const data = await apiRequest<{ comment: CommentItem }>(
            "POST",
            `/api/v1/posts/${encodeURIComponent(slug)}/comments`,
            parentId ? { body, parent_id: parentId } : { body },
          );
          setBody("");
          onDone(data.comment);
        } catch (err) {
          setError(err instanceof Error ? err.message : "মন্তব্য পাঠানো যায়নি।");
        } finally {
          setBusy(false);
        }
      }}
    >
      <textarea
        value={body}
        maxLength={2000}
        placeholder={placeholder}
        aria-label={placeholder}
        onChange={(e) => setBody(e.target.value)}
        required
      />
      {error ? <p className="form-error">{error}</p> : null}
      <div className="eng-row">
        <button type="submit" className="like-btn" disabled={busy || !body.trim()}>
          {submitLabel}
        </button>
        {onCancel ? (
          <button type="button" className="report-link" onClick={onCancel}>
            বাতিল
          </button>
        ) : null}
      </div>
    </form>
  );
}

function CommentView({
  comment,
  slug,
  me,
  isReply,
  onReply,
  onChanged,
}: {
  comment: CommentItem;
  slug: string;
  me: Me | null | undefined;
  isReply: boolean;
  onReply: (c: CommentItem) => void;
  onChanged: () => void;
}) {
  const [replying, setReplying] = useState(false);
  const [editing, setEditing] = useState(false);
  const [draft, setDraft] = useState(comment.body);
  const [error, setError] = useState("");
  const own = !!me && me.username === comment.author.username;
  const deleted = comment.status === "deleted";

  return (
    <div className={`comment${isReply ? " comment-reply" : ""}`}>
      <Avatar name={comment.author.display_name} size={40} src={comment.author.avatar_url} mediaId={comment.author.avatar_media_id} username={comment.author.username} />
      <div className="comment-main">
        <div className="comment-head">
          <Link href={`/@${comment.author.username}`} className="comment-name">
            {comment.author.display_name}
          </Link>
          <VerifiedBadge verified={comment.author.is_verified} size={15} />
          <span className="comment-time">
            {formatDate(comment.created_at)}
            {comment.edited && !deleted ? " · সম্পাদিত" : ""}
          </span>
        </div>
        {deleted ? (
          <p className="comment-body eng-note">মন্তব্যটি মুছে ফেলা হয়েছে।</p>
        ) : editing ? (
          <form
            onSubmit={async (e) => {
              e.preventDefault();
              setError("");
              try {
                await apiRequest("PATCH", `/api/v1/comments/${comment.id}`, { body: draft });
                setEditing(false);
                onChanged();
              } catch (err) {
                setError(err instanceof Error ? err.message : "সম্পাদনা করা যায়নি।");
              }
            }}
          >
            <textarea
              className="comment-edit"
              value={draft}
              maxLength={2000}
              onChange={(e) => setDraft(e.target.value)}
              aria-label="মন্তব্য সম্পাদনা"
              required
            />
            {error ? <p className="form-error">{error}</p> : null}
            <div className="eng-row">
              <button type="submit" className="like-btn">
                সেভ করুন
              </button>
              <button type="button" className="report-link" onClick={() => setEditing(false)}>
                বাতিল
              </button>
            </div>
          </form>
        ) : (
          <p className="comment-body">{comment.body}</p>
        )}
        {!deleted ? (
          <div className="eng-row">
            {!isReply && me ? (
              <button type="button" className="reply-link" onClick={() => setReplying(!replying)}>
                Reply
              </button>
            ) : null}
            {own ? (
              <>
                <button type="button" className="reply-link" onClick={() => setEditing(true)}>
                  সম্পাদনা
                </button>
                <button
                  type="button"
                  className="reply-link"
                  onClick={async () => {
                    if (!window.confirm("মন্তব্যটি মুছে ফেলবেন?")) return;
                    try {
                      await apiRequest("DELETE", `/api/v1/comments/${comment.id}`);
                      onChanged();
                    } catch (err) {
                      setError(err instanceof Error ? err.message : "মোছা যায়নি।");
                    }
                  }}
                >
                  মুছুন
                </button>
              </>
            ) : me ? (
              <ReportButton targetType="comment" targetId={comment.id} label="Report" />
            ) : null}
          </div>
        ) : null}
        {error && !editing ? <p className="form-error">{error}</p> : null}
        {replying ? (
          <CommentForm
            slug={slug}
            parentId={comment.id}
            placeholder="Reply লিখুন..."
            submitLabel="Reply পাঠান"
            onDone={(c) => {
              setReplying(false);
              onReply(c);
            }}
            onCancel={() => setReplying(false)}
          />
        ) : null}
        {comment.replies?.map((r) => (
          <CommentView
            key={r.id}
            comment={r}
            slug={slug}
            me={me}
            isReply
            onReply={onReply}
            onChanged={onChanged}
          />
        ))}
      </div>
    </div>
  );
}

export function Comments({ slug }: { slug: string }) {
  const me = useMe();
  const [comments, setComments] = useState<CommentItem[]>([]);
  const [count, setCount] = useState(0);
  const [cursor, setCursor] = useState("");
  const [loaded, setLoaded] = useState(false);
  const [error, setError] = useState("");

  const load = useCallback(
    async (cur = "") => {
      try {
        const data = await apiRequest<{
          comments: CommentItem[];
          next_cursor: string;
          comment_count: number;
        }>(
          "GET",
          `/api/v1/posts/${encodeURIComponent(slug)}/comments${cur ? `?cursor=${encodeURIComponent(cur)}` : ""}`,
        );
        setComments((prev) => (cur ? [...prev, ...data.comments] : data.comments));
        setCursor(data.next_cursor);
        setCount(data.comment_count);
      } catch {
        setError("মন্তব্য লোড করা যায়নি।");
      } finally {
        setLoaded(true);
      }
    },
    [slug],
  );

  useEffect(() => {
    void (async () => {
      await load();
    })();
  }, [load]);

  return (
    <section id="comments" className="comments-section" aria-label="মন্তব্য">
      <h2 className="comments-title">মন্তব্য · {formatCount(count)}</h2>
      {me === null ? (
        <p className="eng-note">
          মন্তব্য করতে <Link href="/login">login করুন</Link>।
        </p>
      ) : me && !me.email_verified ? (
        <p className="eng-note">মন্তব্য করতে আগে email verify করুন।</p>
      ) : me ? (
        <CommentForm
          slug={slug}
          placeholder="আপনার মন্তব্য লিখুন..."
          submitLabel="মন্তব্য পাঠান"
          onDone={() => load()}
        />
      ) : null}
      {error ? <p className="form-error">{error}</p> : null}
      {loaded && comments.length === 0 && !error ? (
        <p className="eng-note">এখনো কোনো মন্তব্য নেই। প্রথম মন্তব্যটি আপনার হোক।</p>
      ) : null}
      <div className="comment-list">
        {comments.map((c) => (
          <CommentView
            key={c.id}
            comment={c}
            slug={slug}
            me={me}
            isReply={false}
            onReply={() => load()}
            onChanged={() => load()}
          />
        ))}
      </div>
      {cursor ? (
        <button type="button" className="like-btn" onClick={() => load(cursor)}>
          আরও মন্তব্য
        </button>
      ) : null}
    </section>
  );
}

// --- Notifications + bookmarks pages ---

export function NotificationsList() {
  const router = useRouter();
  const [items, setItems] = useState<NotificationItem[]>([]);
  const [cursor, setCursor] = useState("");
  const [loaded, setLoaded] = useState(false);
  const [error, setError] = useState("");

  const load = useCallback(async (cur = "") => {
    if (!cur && !(await fetchMe())) {
      router.push("/login?next=/notifications");
      return;
    }
    try {
      const data = await apiRequest<{ notifications: NotificationItem[]; next_cursor: string }>(
        "GET",
        `/api/v1/me/notifications${cur ? `?cursor=${encodeURIComponent(cur)}` : ""}`,
      );
      setItems((prev) => (cur ? [...prev, ...data.notifications] : data.notifications));
      setCursor(data.next_cursor);
    } catch (err) {
      if (err instanceof ApiError && err.code === "unauthorized") {
        router.push("/login?next=/notifications");
        return;
      }
      setError("Notification লোড করা যায়নি।");
    } finally {
      setLoaded(true);
    }
  }, [router]);

  useEffect(() => {
    void (async () => {
      await load();
    })();
  }, [load]);

  async function markRead(ids?: string[]) {
    try {
      await apiRequest("POST", "/api/v1/me/notifications/read", ids ? { ids } : { all: true });
      const now = new Date().toISOString();
      setItems((prev) =>
        prev.map((n) => (!ids || ids.includes(n.id) ? { ...n, read_at: n.read_at ?? now } : n)),
      );
    } catch {
      setError("পড়া হয়েছে বলে চিহ্নিত করা যায়নি।");
    }
  }

  return (
    <div>
      <div className="eng-row">
        <button type="button" className="like-btn" onClick={() => markRead()}>
          সব পড়া হয়েছে
        </button>
      </div>
      {error ? <p className="form-error">{error}</p> : null}
      {loaded && items.length === 0 && !error ? (
        <p className="eng-note">এখনো কোনো notification নেই।</p>
      ) : null}
      <div className="notification-list">
        {items.map((n) => {
          const href = n.post_slug ? `/post/${n.post_slug}` : n.actor ? `/@${n.actor.username}` : null;
          const inner = (
            <>
              <span>{notificationText(n)}</span>
              <span className="comment-time">{formatDate(n.created_at)}</span>
            </>
          );
          return (
            <div key={n.id} className={`notification${n.read_at ? "" : " unread"}`}>
              {href ? (
                <Link href={href} onClick={() => !n.read_at && markRead([n.id])}>
                  {inner}
                </Link>
              ) : (
                inner
              )}
            </div>
          );
        })}
      </div>
      {cursor ? (
        <button type="button" className="like-btn" onClick={() => load(cursor)}>
          আরও দেখুন
        </button>
      ) : null}
    </div>
  );
}

export function BookmarksList() {
  const router = useRouter();
  const [posts, setPosts] = useState<Post[]>([]);
  const [loaded, setLoaded] = useState(false);
  const [error, setError] = useState("");

  useEffect(() => {
    fetchMe().then((me) => {
      if (!me) {
        router.push("/login?next=/bookmarks");
        return;
      }
      return apiRequest<{ posts: Post[] }>("GET", "/api/v1/me/bookmarks");
    })
      // Same client-fetch featured-image resolution as LoadMore.
      .then(async (d) => {
        if (d) setPosts(await resolvePostImages(d.posts ?? []));
      })
      .catch((err) => {
        if (err instanceof ApiError && err.code === "unauthorized") {
          router.push("/login?next=/bookmarks");
          return;
        }
        setError("সংরক্ষিত পোস্ট লোড করা যায়নি।");
      })
      .finally(() => setLoaded(true));
  }, [router]);

  if (error) return <p className="form-error">{error}</p>;
  if (!loaded) return <p className="eng-note">লোড হচ্ছে...</p>;
  return (
    <PostList
      items={posts}
      emptyText="এখনো কোনো পোস্ট সংরক্ষণ করেননি। পোস্ট পড়ার সময় “সংরক্ষণ করুন” চাপুন।"
    />
  );
}
