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

/** How often the header bell / notifications list re-check the server
 *  while the tab is visible. Comment/like/follow notifications created
 *  by other people must appear without a manual refresh or navigation;
 *  30s keeps that near-live without request storms on slow mobile data. */
export const UNREAD_POLL_MS = 30_000;

/** Poll only while the tab is actually being looked at (pure;
 *  unit-tested). Hidden tabs catch up via the visibility/focus refetch. */
export function shouldPollUnread(visibilityState: string): boolean {
  return visibilityState === "visible";
}
