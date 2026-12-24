// Cross-component sync for counts that live in separate client islands:
// the header bell vs the notifications list, and the post action bar vs
// the comments section. A mutation dispatches one of these window events
// and the other island updates instantly instead of waiting for a reload.

export const UNREAD_EVENT = "vabobd:unread-count";
export const COMMENT_COUNT_EVENT = "vabobd:comment-count";

export interface UnreadDetail {
  /** Absolute unread count, when known. */
  count?: number;
  /** Signed change, when only the delta is known. */
  delta?: number;
}

export interface CommentCountDetail {
  slug: string;
  count: number;
}

export function dispatchUnread(detail: UnreadDetail): void {
  if (typeof window === "undefined") return;
  window.dispatchEvent(new CustomEvent<UnreadDetail>(UNREAD_EVENT, { detail }));
}

export function dispatchCommentCount(slug: string, count: number): void {
  if (typeof window === "undefined") return;
  window.dispatchEvent(
    new CustomEvent<CommentCountDetail>(COMMENT_COUNT_EVENT, {
      detail: { slug, count },
    }),
  );
}
