import { describe, expect, it } from "vitest";
import { errorMessage, safeNext, formatCount, formatDate, notificationText, type NotificationItem } from "./api";

describe("errorMessage", () => {
  it("maps known codes to Bangla", () => {
    expect(errorMessage("invalid_credentials")).toContain("password");
    expect(errorMessage("email_taken")).toContain("account");
  });
  it("falls back for unknown codes", () => {
    expect(errorMessage("nope", "fallback")).toBe("fallback");
    expect(errorMessage("nope")).toContain("ভুল");
  });
});

describe("formatting", () => {
  it("formats dates in Bangla locale", () => {
    expect(formatDate("2026-12-23T10:00:00Z")).toMatch(/২০২৬/);
    expect(formatDate(null)).toBe("");
    expect(formatDate("junk")).toBe("");
  });
  it("formats counts with Bangla digits", () => {
    expect(formatCount(1234)).toMatch(/১/);
  });
});

describe("engagement", () => {
  it("maps engagement error codes to Bangla", () => {
    expect(errorMessage("too_many_links")).toContain("link");
    expect(errorMessage("duplicate_report")).toContain("report");
  });
  it("renders notification text per type", () => {
    const base: NotificationItem = {
      id: "1", type: "comment", payload: {}, read_at: null,
      created_at: "2026-12-23T10:00:00Z",
      actor: { username: "rahim", display_name: "রহিম" },
      post_slug: "x", post_title: "আমার পোস্ট", comment_id: null,
    };
    expect(notificationText(base)).toContain("রহিম");
    expect(notificationText(base)).toContain("মন্তব্য");
    expect(notificationText({ ...base, type: "follow", post_title: null })).toContain("follow");
    expect(
      notificationText({ ...base, type: "post_rejected", actor: null, payload: { reason: "spam" } }),
    ).toContain("spam");
  });
});

describe("safeNext", () => {
  it("accepts same-site paths and the OAuth authorize endpoint", () => {
    expect(safeNext("/wallet")).toBe("/wallet");
    const auth = "https://api.vabobd.top/oauth/authorize?client_id=x";
    expect(safeNext(auth)).toBe(auth);
  });
  it("rejects open redirects", () => {
    expect(safeNext("https://evil.example.com/")).toBeNull();
    expect(safeNext("//evil.example.com/")).toBeNull();
    expect(safeNext("https://api.vabobd.top/api/v1/auth/me")).toBeNull();
    expect(safeNext(null)).toBeNull();
  });
});
