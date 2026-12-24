// Pure optimistic-update helpers (unit-tested in optimistic.test.ts).
// Components apply these immediately on click, then reconcile with the
// server response or roll back to the previous value on failure, so
// counts and lists never wait on a refetch to reflect the user's action.

import type { CommentItem } from "./api";

/**
 * Follow button label. The follower count deliberately does not appear
 * here — it lives in the profile stats row (owner feedback 2026-12-24).
 */
export function followButtonLabel(following: boolean | null): string {
  if (following === null) return "অপেক্ষা করুন…";
  return following ? "Following ✓" : "Follow করুন";
}

/** Toggle an active flag and its count together, never below zero. */
export function toggleCount(
  active: boolean,
  count: number,
): { active: boolean; count: number } {
  return { active: !active, count: Math.max(0, count + (active ? -1 : 1)) };
}

/**
 * Insert a comment where the API would return it: comments are ordered
 * oldest-first, replies append under their parent. A comment whose id is
 * already present (e.g. an optimistic temp replaced by a refetch) is not
 * duplicated.
 */
export function insertComment(
  list: CommentItem[],
  comment: CommentItem,
): CommentItem[] {
  if (comment.parent_id) {
    return list.map((c) =>
      c.id === comment.parent_id
        ? {
            ...c,
            replies: (c.replies ?? []).some((r) => r.id === comment.id)
              ? c.replies
              : [...(c.replies ?? []), comment],
          }
        : c,
    );
  }
  if (list.some((c) => c.id === comment.id)) return list;
  return [...list, comment];
}

/** Swap an optimistic temp comment for the server's version, in place. */
export function replaceComment(
  list: CommentItem[],
  tempId: string,
  server: CommentItem,
): CommentItem[] {
  return list.map((c) => {
    if (c.id === tempId) return { ...server, replies: c.replies ?? server.replies };
    if (c.replies?.some((r) => r.id === tempId)) {
      return {
        ...c,
        replies: c.replies.map((r) => (r.id === tempId ? server : r)),
      };
    }
    return c;
  });
}

/** Remove a comment (rollback of an optimistic insert). */
export function removeComment(
  list: CommentItem[],
  id: string,
): CommentItem[] {
  return list
    .filter((c) => c.id !== id)
    .map((c) =>
      c.replies?.some((r) => r.id === id)
        ? { ...c, replies: c.replies.filter((r) => r.id !== id) }
        : c,
    );
}

/** Apply an edited body wherever the comment sits in the thread. */
export function editCommentBody(
  list: CommentItem[],
  id: string,
  body: string,
): CommentItem[] {
  return list.map((c) => {
    if (c.id === id) return { ...c, body, edited: true };
    if (c.replies?.some((r) => r.id === id)) {
      return {
        ...c,
        replies: c.replies.map((r) =>
          r.id === id ? { ...r, body, edited: true } : r,
        ),
      };
    }
    return c;
  });
}

/**
 * Mirror the backend's delete shape: a top-level comment with replies
 * stays as a tombstone anchoring them, one without disappears, and a
 * deleted reply stays as a tombstone (that is what the list API returns).
 */
export function markCommentDeleted(
  list: CommentItem[],
  id: string,
): CommentItem[] {
  const out: CommentItem[] = [];
  for (const c of list) {
    if (c.id === id) {
      if ((c.replies ?? []).length > 0) {
        out.push({ ...c, status: "deleted", body: "" });
      }
      continue;
    }
    if (c.replies?.some((r) => r.id === id)) {
      out.push({
        ...c,
        replies: c.replies.map((r) =>
          r.id === id ? { ...r, status: "deleted" as const, body: "" } : r,
        ),
      });
    } else {
      out.push(c);
    }
  }
  return out;
}

/** Append a fetched page, dropping ids already on screen (an optimistic
 *  insert can make the next cursor page overlap what is shown). */
export function mergeById<T extends { id: string }>(
  existing: T[],
  page: T[],
): T[] {
  const seen = new Set(existing.map((x) => x.id));
  return [...existing, ...page.filter((x) => !seen.has(x.id))];
}

/** Unread count after marking some (or all) notifications read. */
export function unreadAfterRead(
  unread: number,
  markedUnread: number,
  all: boolean,
): number {
  if (all) return 0;
  return Math.max(0, unread - markedUnread);
}
