import { describe, expect, it } from "vitest";
import { UNREAD_POLL_MS, shouldPollUnread } from "./sync";

describe("unread polling", () => {
  it("polls on a sane interval, only while the tab is visible", () => {
    expect(UNREAD_POLL_MS).toBe(30_000);
    expect(shouldPollUnread("visible")).toBe(true);
    expect(shouldPollUnread("hidden")).toBe(false);
    expect(shouldPollUnread("prerender")).toBe(false);
  });
});
