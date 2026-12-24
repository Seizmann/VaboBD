import { describe, expect, it } from "vitest";
import type { CommentItem } from "./api";
import {
  editCommentBody,
  followButtonLabel,
  insertComment,
  markCommentDeleted,
  mergeById,
  removeComment,
  replaceComment,
  toggleCount,
  unreadAfterRead,
} from "./optimistic";

function comment(id: string, parentId: string | null = null): CommentItem {
  return {
    id,
    post_id: "p1",
    parent_id: parentId,
    body: `body-${id}`,
    status: "visible",
    author: { username: "u", display_name: "U" },
    edited: false,
    created_at: "2026-12-24T00:00:00Z",
    updated_at: "2026-12-24T00:00:00Z",
    replies: [],
  };
}

describe("toggleCount", () => {
  it("increments when activating and decrements when deactivating", () => {
    expect(toggleCount(false, 3)).toEqual({ active: true, count: 4 });
    expect(toggleCount(true, 3)).toEqual({ active: false, count: 2 });
  });
  it("never goes below zero", () => {
    expect(toggleCount(true, 0)).toEqual({ active: false, count: 0 });
  });
});

describe("comment thread helpers", () => {
  it("appends top-level comments oldest-first and dedupes by id", () => {
    const list = insertComment([comment("a")], comment("b"));
    expect(list.map((c) => c.id)).toEqual(["a", "b"]);
    expect(insertComment(list, comment("b"))).toHaveLength(2);
  });

  it("appends replies under their parent only", () => {
    const list = insertComment(
      [comment("a"), comment("b")],
      comment("r1", "b"),
    );
    expect(list[0].replies).toEqual([]);
    expect(list[1].replies?.map((r) => r.id)).toEqual(["r1"]);
  });

  it("replaces a temp comment in place, keeping its replies", () => {
    const withReply = insertComment([comment("temp")], comment("r", "temp"));
    const list = replaceComment(withReply, "temp", comment("real"));
    expect(list[0].id).toBe("real");
    expect(list[0].replies?.map((r) => r.id)).toEqual(["r"]);
  });

  it("removes top-level and reply comments for rollback", () => {
    const list = insertComment([comment("a")], comment("r", "a"));
    expect(removeComment(list, "r")[0].replies).toEqual([]);
    expect(removeComment(list, "a")).toEqual([]);
  });

  it("edits a reply body and marks it edited", () => {
    const list = insertComment([comment("a")], comment("r", "a"));
    const edited = editCommentBody(list, "r", "new");
    expect(edited[0].replies?.[0]).toMatchObject({ body: "new", edited: true });
    expect(edited[0].body).toBe("body-a");
  });

  it("tombstones a deleted parent with replies, drops one without", () => {
    const withReply = insertComment([comment("a")], comment("r", "a"));
    const tomb = markCommentDeleted(withReply, "a");
    expect(tomb).toHaveLength(1);
    expect(tomb[0]).toMatchObject({ status: "deleted", body: "" });
    expect(markCommentDeleted([comment("a")], "a")).toEqual([]);
  });

  it("tombstones a deleted reply", () => {
    const list = insertComment([comment("a")], comment("r", "a"));
    const out = markCommentDeleted(list, "r");
    expect(out[0].replies?.[0]).toMatchObject({ status: "deleted", body: "" });
  });
});

describe("mergeById", () => {
  it("appends only unseen ids, preserving order", () => {
    expect(
      mergeById([{ id: "1" }, { id: "2" }], [{ id: "2" }, { id: "3" }]),
    ).toEqual([{ id: "1" }, { id: "2" }, { id: "3" }]);
  });
});

describe("unreadAfterRead", () => {
  it("zeroes on mark-all and subtracts marked unread otherwise", () => {
    expect(unreadAfterRead(5, 0, true)).toBe(0);
    expect(unreadAfterRead(5, 2, false)).toBe(3);
    expect(unreadAfterRead(1, 4, false)).toBe(0);
  });
});

describe("followButtonLabel", () => {
  it("shows only Follow / Following, never the follower count", () => {
    expect(followButtonLabel(false)).toBe("Follow করুন");
    expect(followButtonLabel(true)).toBe("Following ✓");
    expect(followButtonLabel(null)).toBe("অপেক্ষা করুন…");
    for (const label of [followButtonLabel(false), followButtonLabel(true)]) {
      expect(label).not.toMatch(/[0-9০-৯]/);
      expect(label).not.toContain("·");
    }
  });
});
