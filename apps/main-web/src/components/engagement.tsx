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
  notificationHref,
  notificationText,
  resolvePostImages,
  type CommentItem,
  type Me,
  type NotificationItem,
  type Post,
} from "@/lib/api";
import { Avatar, PostList, PostRow } from "./ui";
import { VerifiedBadge } from "./verified-badge";
import { toast } from "@/lib/toast";
import {
  CommentsSkeleton,
  NotificationsSkeleton,
  PostListSkeleton,
} from "./skeletons";
import {
  editCommentBody,
  insertComment,
  markCommentDeleted,
  mergeById,
  removeComment,
  replaceComment,
  followButtonLabel,
  toggleCount,
} from "@/lib/optimistic";
import {
  COMMENT_COUNT_EVENT,
  UNREAD_POLL_MS,
  dispatchCommentCount,
  dispatchUnread,
  shouldPollUnread,
  type CommentCountDetail,
} from "@/lib/sync";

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
          toast("Report পাঠানো হয়েছে। ধন্যবাদ।");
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
        <select value={reason} disabled={state === "busy"} onChange={(e) => setReason(e.target.value)}>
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
          disabled={state === "busy"}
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
  const [pending, setPending] = useState<"like" | "bookmark" | null>(null);

  // The comments section owns the live count after posting/deleting;
  // keep the action bar in sync without a refetch.
  useEffect(() => {
    const onCount = (e: Event) => {
      const detail = (e as CustomEvent<CommentCountDetail>).detail;
      if (detail?.slug === slug) {
        setState((prev) => ({ ...prev, comment_count: detail.count }));
      }
    };
    window.addEventListener(COMMENT_COUNT_EVENT, onCount);
    return () => window.removeEventListener(COMMENT_COUNT_EVENT, onCount);
  }, [slug]);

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
    if (pending) return; // one in flight: a second tap must not race rollback
    const active = kind === "like" ? state.liked : state.bookmarked;
    const prev = state;
    // Optimistic update, rolled back on failure.
    setPending(kind);
    setState((s) => ({
      ...s,
      liked: kind === "like" ? !s.liked : s.liked,
      bookmarked: kind === "bookmark" ? !s.bookmarked : s.bookmarked,
      like_count:
        kind === "like" ? toggleCount(s.liked, s.like_count).count : s.like_count,
    }));
    setError("");
    try {
      const data = await apiRequest<{ liked?: boolean; bookmarked?: boolean; like_count?: number }>(
        active ? "DELETE" : "POST",
        `/api/v1/posts/${encodeURIComponent(slug)}/${kind}`,
      );
      if (kind === "bookmark") {
        toast(data.bookmarked ? "পোস্ট সংরক্ষিত হয়েছে।" : "সংরক্ষণ থেকে সরানো হয়েছে।");
      }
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
    } finally {
      setPending(null);
    }
  }

  return (
    <div>
      <div className="post-actions">
        <button
          type="button"
          className={`like-btn${state.liked ? " active" : ""}`}
          aria-pressed={state.liked}
          aria-busy={pending === "like"}
          disabled={pending !== null}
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
          aria-busy={pending === "bookmark"}
          disabled={pending !== null}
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

export function FollowButton({
  username,
  initialCount = null,
  onCountChange,
}: {
  username: string;
  /** Server-rendered follower count, so the button never flashes empty. */
  initialCount?: number | null;
  /** Lets a parent (profile stats) mirror the optimistic count. */
  onCountChange?: (count: number) => void;
}) {
  const router = useRouter();
  const me = useMe();
  const [following, setFollowing] = useState<boolean | null>(null);
  const [count, setCount] = useState<number | null>(initialCount);
  const [pending, setPending] = useState(false);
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
        onCountChange?.(d.profile.follower_count);
      })
      .catch(() => {
        // Keep the server-rendered count; assume not following so the
        // button stays usable and the API decides on click.
        if (alive) setFollowing(false);
      });
    return () => {
      alive = false;
    };
    // onCountChange is a stable setState wrapper from the parent.
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [username]);

  if (me && me.username === username) return null;

  async function toggle() {
    if (pending || following === null) return;
    if (!me) {
      router.push("/login");
      return;
    }
    const prevFollowing = following;
    const prevCount = count;
    // Optimistic: label and profile stats move together (the count
    // itself is shown only in the stats row, not on the button).
    const next = toggleCount(prevFollowing, prevCount ?? 0);
    setPending(true);
    setFollowing(next.active);
    if (prevCount !== null) {
      setCount(next.count);
      onCountChange?.(next.count);
    }
    setError("");
    try {
      const data = await apiRequest<{ following: boolean; follower_count: number }>(
        prevFollowing ? "DELETE" : "POST",
        `/api/v1/users/${encodeURIComponent(username)}/follow`,
      );
      setFollowing(data.following);
      setCount(data.follower_count);
      toast(data.following ? "Follow করা হয়েছে।" : "Unfollow করা হয়েছে।");
      onCountChange?.(data.follower_count);
    } catch (err) {
      setFollowing(prevFollowing);
      setCount(prevCount);
      if (prevCount !== null) onCountChange?.(prevCount);
      if (err instanceof ApiError && err.code === "unauthorized") {
        router.push("/login");
        return;
      }
      setError(err instanceof Error ? err.message : "কিছু একটা ভুল হয়েছে।");
    } finally {
      setPending(false);
    }
  }

  return (
    <span className="follow-wrap">
      <button
        type="button"
        className={`like-btn${following ? " active" : ""}`}
        aria-pressed={!!following}
        aria-busy={pending || following === null}
        disabled={pending || following === null}
        onClick={() => void toggle()}
      >
        {followButtonLabel(following)}
      </button>
      {error ? <span className="eng-note" role="alert">{error}</span> : null}
    </span>
  );
}

/**
 * Profile stats + follow button as one client island, so following from
 * the profile raises the Follower stat instantly (it used to stay at the
 * server-rendered number until a full reload).
 */
export function ProfileStats({
  username,
  postCount,
  followerCount,
  followingCount,
}: {
  username: string;
  postCount: number;
  followerCount: number;
  followingCount: number;
}) {
  const [followers, setFollowers] = useState(followerCount);
  const me = useMe();
  const isOwn = !!me && me.username.toLowerCase() === username.toLowerCase();
  return (
    <>
      <div className="profile-stats">
        <div>
          <b>{formatCount(postCount)}</b>
          <span>পোস্ট</span>
        </div>
        <div>
          <b>{formatCount(followers)}</b>
          <span>Follower</span>
        </div>
        <div>
          <b>{formatCount(followingCount)}</b>
          <span>Following</span>
        </div>
      </div>
      <div className="profile-follow">
        {/* Own profile gets Edit Profile instead of Follow (owner
            decision 2026-12-24); wait for the session check so your own
            profile never flashes Follow. */}
        {me === undefined ? null : isOwn ? (
          <Link href="/settings/profile" className="like-btn">
            Edit Profile
          </Link>
        ) : (
          <FollowButton
            username={username}
            initialCount={followerCount}
            onCountChange={setFollowers}
          />
        )}
      </div>
    </>
  );
}

// --- Comments ---

function CommentForm({
  slug,
  parentId,
  placeholder,
  submitLabel,
  me,
  onInsert,
  onReplace,
  onRemove,
  onCancel,
}: {
  slug: string;
  parentId?: string;
  placeholder: string;
  submitLabel: string;
  me: Me;
  onInsert: (c: CommentItem) => void;
  onReplace: (tempId: string, c: CommentItem) => void;
  onRemove: (tempId: string) => void;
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
        if (busy || !body.trim()) return;
        setBusy(true);
        setError("");
        // Optimistic: the comment is on screen before the request lands;
        // it is swapped for the server version, or removed on failure
        // (the typed text stays in the box for a retry).
        const tempId = `temp-${Date.now()}-${Math.random().toString(36).slice(2)}`;
        const now = new Date().toISOString();
        onInsert({
          id: tempId,
          post_id: "",
          parent_id: parentId ?? null,
          body: body.trim(),
          status: "visible",
          author: {
            username: me.username,
            display_name: me.display_name,
            avatar_media_id: me.avatar_media_id,
            avatar_url: me.avatar_url,
          },
          edited: false,
          created_at: now,
          updated_at: now,
          replies: [],
        });
        try {
          const data = await apiRequest<{ comment: CommentItem }>(
            "POST",
            `/api/v1/posts/${encodeURIComponent(slug)}/comments`,
            parentId ? { body, parent_id: parentId } : { body },
          );
          setBody("");
          onReplace(tempId, data.comment);
          onCancel?.();
        } catch (err) {
          onRemove(tempId);
          setError(err instanceof Error ? err.message : "মন্তব্য পাঠানো যায়নি।");
        } finally {
          setBusy(false);
        }
      }}
    >
      <textarea
        value={body}
        disabled={busy}
        maxLength={2000}
        placeholder={placeholder}
        aria-label={placeholder}
        onChange={(e) => setBody(e.target.value)}
        required
      />
      {error ? <p className="form-error">{error}</p> : null}
      <div className="eng-row">
        <button type="submit" className="like-btn" disabled={busy || !body.trim()}>
          {busy ? "পাঠানো হচ্ছে…" : submitLabel}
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
  onInsert,
  onReplace,
  onRemove,
  onEdit,
  onDelete,
}: {
  comment: CommentItem;
  slug: string;
  me: Me | null | undefined;
  isReply: boolean;
  onInsert: (c: CommentItem) => void;
  onReplace: (tempId: string, c: CommentItem) => void;
  onRemove: (tempId: string) => void;
  onEdit: (id: string, body: string) => void;
  onDelete: (id: string) => void;
}) {
  const [replying, setReplying] = useState(false);
  const [editing, setEditing] = useState(false);
  const [draft, setDraft] = useState(comment.body);
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");
  const own = !!me && me.username === comment.author.username;
  const deleted = comment.status === "deleted";

  return (
    <div id={`comment-${comment.id}`} className={`comment${isReply ? " comment-reply" : ""}`}>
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
              if (busy) return;
              setError("");
              setBusy(true);
              const prevBody = comment.body;
              onEdit(comment.id, draft); // optimistic, rolled back below
              try {
                await apiRequest("PATCH", `/api/v1/comments/${comment.id}`, { body: draft });
                setEditing(false);
              } catch (err) {
                onEdit(comment.id, prevBody);
                setError(err instanceof Error ? err.message : "সম্পাদনা করা যায়নি।");
              } finally {
                setBusy(false);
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
              <button type="submit" className="like-btn" disabled={busy || !draft.trim()}>
                {busy ? "সেভ হচ্ছে…" : "সেভ করুন"}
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
                  disabled={busy}
                  onClick={async () => {
                    if (busy || !window.confirm("মন্তব্যটি মুছে ফেলবেন?")) return;
                    setBusy(true);
                    setError("");
                    try {
                      await apiRequest("DELETE", `/api/v1/comments/${comment.id}`);
                      onDelete(comment.id);
                    } catch (err) {
                      setError(err instanceof Error ? err.message : "মোছা যায়নি।");
                    } finally {
                      setBusy(false);
                    }
                  }}
                >
                  {busy ? "মুছছে…" : "মুছুন"}
                </button>
              </>
            ) : me ? (
              <ReportButton targetType="comment" targetId={comment.id} label="Report" />
            ) : null}
          </div>
        ) : null}
        {error && !editing ? <p className="form-error">{error}</p> : null}
        {replying && me ? (
          <CommentForm
            slug={slug}
            parentId={comment.id}
            placeholder="Reply লিখুন..."
            submitLabel="Reply পাঠান"
            me={me}
            onInsert={onInsert}
            onReplace={onReplace}
            onRemove={onRemove}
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
            onInsert={onInsert}
            onReplace={onReplace}
            onRemove={onRemove}
            onEdit={onEdit}
            onDelete={onDelete}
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
  const [loadingMore, setLoadingMore] = useState(false);

  const load = useCallback(
    async (cur = "") => {
      if (cur) setLoadingMore(true);
      try {
        const data = await apiRequest<{
          comments: CommentItem[];
          next_cursor: string;
          comment_count: number;
        }>(
          "GET",
          `/api/v1/posts/${encodeURIComponent(slug)}/comments${cur ? `?cursor=${encodeURIComponent(cur)}` : ""}`,
        );
        setComments((prev) =>
          cur ? mergeById(prev, data.comments) : data.comments,
        );
        setCursor(data.next_cursor);
        setCount(data.comment_count);
        dispatchCommentCount(slug, data.comment_count);
        setError("");
      } catch {
        setError("মন্তব্য লোড করা যায়নি।");
      } finally {
        setLoaded(true);
        setLoadingMore(false);
      }
    },
    [slug],
  );

  useEffect(() => {
    void (async () => {
      await load();
    })();
  }, [load]);

  // Local mutations keep list + count + action bar in sync instantly;
  // no full refetch (which also used to reset pagination).
  const bumpCount = (delta: number) =>
    setCount((prev) => {
      const next = Math.max(0, prev + delta);
      dispatchCommentCount(slug, next);
      return next;
    });
  const handleInsert = (c: CommentItem) => {
    setComments((prev) => insertComment(prev, c));
    bumpCount(1);
  };
  const handleReplace = (tempId: string, c: CommentItem) =>
    setComments((prev) => replaceComment(prev, tempId, c));
  const handleRemove = (tempId: string) => {
    setComments((prev) => removeComment(prev, tempId));
    bumpCount(-1);
  };
  const handleEdit = (id: string, body: string) =>
    setComments((prev) => editCommentBody(prev, id, body));
  const handleDelete = (id: string) => {
    setComments((prev) => markCommentDeleted(prev, id));
    bumpCount(-1);
  };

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
          me={me}
          onInsert={handleInsert}
          onReplace={handleReplace}
          onRemove={handleRemove}
        />
      ) : null}
      {error ? (
        <p className="form-error" role="alert">
          {error}{" "}
          <button type="button" className="report-link" onClick={() => void load()}>
            আবার চেষ্টা করুন
          </button>
        </p>
      ) : null}
      {!loaded ? <CommentsSkeleton /> : null}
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
            onInsert={handleInsert}
            onReplace={handleReplace}
            onRemove={handleRemove}
            onEdit={handleEdit}
            onDelete={handleDelete}
          />
        ))}
      </div>
      {cursor ? (
        <button
          type="button"
          className="like-btn"
          disabled={loadingMore}
          aria-busy={loadingMore}
          onClick={() => void load(cursor)}
        >
          {loadingMore ? "লোড হচ্ছে…" : "আরও মন্তব্য"}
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
  const [busy, setBusy] = useState(false);
  const [loadingMore, setLoadingMore] = useState(false);

  const load = useCallback(async (cur = "") => {
    if (cur) setLoadingMore(true);
    if (!cur && !(await fetchMe())) {
      router.push("/login?next=/notifications");
      return;
    }
    try {
      const data = await apiRequest<{ notifications: NotificationItem[]; next_cursor: string }>(
        "GET",
        `/api/v1/me/notifications${cur ? `?cursor=${encodeURIComponent(cur)}` : ""}`,
      );
      setItems((prev) =>
        cur ? mergeById(prev, data.notifications) : data.notifications,
      );
      setCursor(data.next_cursor);
      setError("");
    } catch (err) {
      if (err instanceof ApiError && err.code === "unauthorized") {
        router.push("/login?next=/notifications");
        return;
      }
      setError("Notification লোড করা যায়নি।");
    } finally {
      setLoaded(true);
      setLoadingMore(false);
    }
  }, [router]);

  useEffect(() => {
    void (async () => {
      await load();
    })();
  }, [load]);

  // Keep an open list live: new comment/like/follow notifications
  // appear on the same 30s visible-tab poll as the header bell (plus
  // an immediate refetch when the tab regains focus), instead of only
  // after a manual refresh. Reloading page one is safe here — read
  // state comes from the server, and mark-read is optimistic with
  // rollback, so a poll cannot resurrect a just-read row for long.
  useEffect(() => {
    const refresh = () => {
      if (shouldPollUnread(document.visibilityState)) void load();
    };
    const poll = window.setInterval(refresh, UNREAD_POLL_MS);
    window.addEventListener("focus", refresh);
    document.addEventListener("visibilitychange", refresh);
    return () => {
      window.clearInterval(poll);
      window.removeEventListener("focus", refresh);
      document.removeEventListener("visibilitychange", refresh);
    };
  }, [load]);

  async function markRead(ids?: string[]) {
    if (busy) return;
    const prevItems = items;
    const markedUnread = items.filter(
      (n) => !n.read_at && (!ids || ids.includes(n.id)),
    ).length;
    if (markedUnread === 0 && ids) return;
    // Optimistic: rows lose their unread mark and the header bell
    // drops immediately; both roll back if the request fails.
    const now = new Date().toISOString();
    setBusy(true);
    setItems((prev) =>
      prev.map((n) => (!ids || ids.includes(n.id) ? { ...n, read_at: n.read_at ?? now } : n)),
    );
    dispatchUnread(ids ? { delta: -markedUnread } : { count: 0 });
    try {
      await apiRequest("POST", "/api/v1/me/notifications/read", ids ? { ids } : { all: true });
    } catch {
      setItems(prevItems);
      dispatchUnread({ delta: markedUnread });
      setError("পড়া হয়েছে বলে চিহ্নিত করা যায়নি।");
    } finally {
      setBusy(false);
    }
  }

  return (
    <div>
      <div className="eng-row">
        <button
          type="button"
          className="like-btn"
          disabled={busy || !items.some((n) => !n.read_at)}
          aria-busy={busy}
          onClick={() => void markRead()}
        >
          {busy ? "অপেক্ষা করুন…" : "সব পড়া হয়েছে"}
        </button>
      </div>
      {error ? (
        <p className="form-error" role="alert">
          {error}{" "}
          <button type="button" className="report-link" onClick={() => void load()}>
            আবার চেষ্টা করুন
          </button>
        </p>
      ) : null}
      {!loaded ? <NotificationsSkeleton /> : null}
      {loaded && items.length === 0 && !error ? (
        <p className="eng-note">এখনো কোনো notification নেই।</p>
      ) : null}
      <div className="notification-list">
        {items.map((n) => {
          const href = notificationHref(n);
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
                <button
                  type="button"
                  className="notification-button"
                  onClick={() => !n.read_at && markRead([n.id])}
                >
                  {inner}
                </button>
              )}
            </div>
          );
        })}
      </div>
      {cursor ? (
        <button
          type="button"
          className="like-btn"
          disabled={loadingMore}
          aria-busy={loadingMore}
          onClick={() => void load(cursor)}
        >
          {loadingMore ? "লোড হচ্ছে…" : "আরও দেখুন"}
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
  const [removing, setRemoving] = useState<string | null>(null);

  const load = useCallback(() => {
    setLoaded(false);
    setError("");
    fetchMe()
      .then((me) => {
        if (!me) {
          router.push("/login?next=/bookmarks");
          return null;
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

  useEffect(() => {
    void (async () => {
      load();
    })();
  }, [load]);

  async function remove(post: Post) {
    if (removing) return;
    const prev = posts;
    // Optimistic removal with rollback; no refetch needed.
    setRemoving(post.id);
    setPosts((list) => list.filter((p) => p.id !== post.id));
    try {
      await apiRequest(
        "DELETE",
        `/api/v1/posts/${encodeURIComponent(post.slug)}/bookmark`,
      );
      toast("সংরক্ষণ থেকে সরানো হয়েছে।");
    } catch (err) {
      setPosts(prev);
      setError(
        err instanceof Error ? err.message : "সংরক্ষণ থেকে সরানো যায়নি।",
      );
    } finally {
      setRemoving(null);
    }
  }

  if (!loaded) return <PostListSkeleton rows={4} />;
  if (error && posts.length === 0) {
    return (
      <p className="form-error" role="alert">
        {error}{" "}
        <button type="button" className="report-link" onClick={load}>
          আবার চেষ্টা করুন
        </button>
      </p>
    );
  }
  if (posts.length === 0) {
    return (
      <PostList
        items={posts}
        emptyText="এখনো কোনো পোস্ট সংরক্ষণ করেননি। পোস্ট পড়ার সময় “সংরক্ষণ করুন” চাপুন।"
      />
    );
  }
  return (
    <div>
      {error ? <p className="form-error" role="alert">{error}</p> : null}
      <div className="post-list">
        {posts.map((post) => (
          <div key={post.id} className="bookmark-row">
            <PostRow post={post} />
            <button
              type="button"
              className="report-link bookmark-remove"
              disabled={removing !== null}
              aria-busy={removing === post.id}
              onClick={() => void remove(post)}
            >
              {removing === post.id ? "সরানো হচ্ছে…" : "সংরক্ষণ থেকে সরান"}
            </button>
          </div>
        ))}
      </div>
    </div>
  );
}
