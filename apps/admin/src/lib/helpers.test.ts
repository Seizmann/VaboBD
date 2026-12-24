import { describe, expect, it } from "vitest";
import {
  flattenStats,
  formatSettingValue,
  normalizeSettings,
  parseSettingValue,
  settingKind,
} from "./helpers";

describe("parseSettingValue", () => {
  it("keeps numbers numeric", () => {
    expect(parseSettingValue(5, "10")).toBe(10);
    expect(parseSettingValue(0.1, "0.25")).toBe(0.25);
    expect(() => parseSettingValue(5, "")).toThrow();
    expect(() => parseSettingValue(5, "abc")).toThrow();
  });

  it("keeps booleans boolean", () => {
    expect(parseSettingValue(true, "false")).toBe(false);
    expect(parseSettingValue(false, "true")).toBe(true);
    expect(() => parseSettingValue(true, "yes")).toThrow();
  });

  it("keeps strings as-is", () => {
    expect(parseSettingValue("hello", "  বিশ্ব  ")).toBe("  বিশ্ব  ");
  });

  it("parses JSON objects/arrays and rejects type changes", () => {
    expect(parseSettingValue({ a: 1 }, '{"a":2}')).toEqual({ a: 2 });
    expect(parseSettingValue([1], "[1,2]")).toEqual([1, 2]);
    expect(() => parseSettingValue({ a: 1 }, "[1]")).toThrow();
    expect(() => parseSettingValue([1], '{"a":1}')).toThrow();
    expect(() => parseSettingValue({ a: 1 }, "not json")).toThrow();
  });
});

describe("settingKind / formatSettingValue", () => {
  it("classifies values", () => {
    expect(settingKind(true)).toBe("boolean");
    expect(settingKind(3)).toBe("number");
    expect(settingKind("x")).toBe("string");
    expect(settingKind({})).toBe("json");
    expect(settingKind([])).toBe("json");
    expect(settingKind(null)).toBe("json");
  });

  it("formats for the editor and round-trips", () => {
    expect(formatSettingValue("abc")).toBe("abc");
    expect(formatSettingValue(42)).toBe("42");
    expect(formatSettingValue(true)).toBe("true");
    expect(parseSettingValue(42, formatSettingValue(42))).toBe(42);
    expect(parseSettingValue({ a: [1] }, formatSettingValue({ a: [1] }))).toEqual({
      a: [1],
    });
  });
});

describe("normalizeSettings", () => {
  it("accepts a list under {settings}", () => {
    expect(
      normalizeSettings({ settings: [{ key: "a", value: 1, description: "d" }] }),
    ).toEqual([{ key: "a", value: 1, description: "d" }]);
  });

  it("accepts a bare array and a {data} wrapper", () => {
    expect(normalizeSettings([{ key: "a", value: true }])).toEqual([
      { key: "a", value: true },
    ]);
    expect(normalizeSettings({ data: { settings: [{ key: "b", value: "x" }] } })).toEqual([
      { key: "b", value: "x" },
    ]);
  });

  it("accepts key→value maps, with or without metadata", () => {
    expect(normalizeSettings({ settings: { a: 1, b: false } })).toEqual([
      { key: "a", value: 1 },
      { key: "b", value: false },
    ]);
    expect(
      normalizeSettings({ a: { value: 1, description: "d" } }),
    ).toEqual([{ key: "a", value: 1, description: "d" }]);
  });

  it("returns [] for junk", () => {
    expect(normalizeSettings(null)).toEqual([]);
    expect(normalizeSettings("nope")).toEqual([]);
  });
});

describe("flattenStats", () => {
  it("flattens bare, {stats} and {data} shapes with Bangla labels", () => {
    const cards = flattenStats({ total_users: 12, pending_posts: 3 });
    expect(cards).toHaveLength(2);
    expect(cards[0]?.label).toBe("মোট ব্যবহারকারী");
    expect(flattenStats({ stats: { total_posts: 1 } })[0]?.label).toBe("মোট পোস্ট");
    expect(flattenStats({ data: { open_reports: 2 } })[0]?.label).toBe("খোলা report");
  });

  it("flattens one nesting level and humanizes unknown keys", () => {
    const cards = flattenStats({ today: { posts_today: 4, mystery_metric: 9 } });
    expect(cards.map((c) => c.key)).toEqual(["posts_today", "mystery_metric"]);
    expect(cards[1]?.label).toBe("Mystery Metric");
  });

  it("renders booleans and strings, skips arrays/null", () => {
    const cards = flattenStats({ mcp_on: true, version: "1.2", list: [1], none: null });
    expect(cards).toEqual([
      { key: "mcp_on", label: "Mcp On", value: "হ্যাঁ" },
      { key: "version", label: "Version", value: "1.2" },
    ]);
    expect(flattenStats(null)).toEqual([]);
  });
});

describe("flattenStats grouped counts", () => {
  it("labels by-status groups without duplicate keys", () => {
    const cards = flattenStats({
      users_total: 10,
      users_by_status: { active: 8, banned: 2 },
      posts_by_status: { published: 5, pending: 1 },
      users_by_role: { admin: 1, user: 9 },
    });
    const keys = cards.map((c) => c.key);
    expect(new Set(keys).size).toBe(keys.length);
    expect(cards.find((c) => c.key === "users_by_status.active")?.label).toContain(
      "ব্যবহারকারী",
    );
    expect(cards.find((c) => c.key === "posts_by_status.pending")?.label).toContain(
      "পোস্ট",
    );
    expect(cards.find((c) => c.key === "users_total")?.label).toBe("মোট ব্যবহারকারী");
  });
});

describe("wallet formatting", () => {
  it("formats Vabna, poisha and rate in Bangla digits", async () => {
    const { formatPoisha, formatRate, formatVabna } = await import("./helpers");
    expect(formatVabna(5000)).toBe("৫,০০০ ভাবনা");
    expect(formatPoisha(1000)).toBe("৳১০");
    expect(formatPoisha(1050)).toBe("৳১০.৫০");
    expect(formatPoisha(1005)).toBe("৳১০.০৫");
    expect(formatPoisha(-500)).toBe("-৳৫");
    expect(formatRate(1000)).toBe("১০০ ভাবনা = ৳১০");
  });
});

describe("payout labels", () => {
  it("has Bangla labels for every payout status and method", async () => {
    const { PAYOUT_METHOD_LABELS, PAYOUT_QUEUE_TABS, PAYOUT_STATUS_LABELS } =
      await import("./helpers");
    for (const status of PAYOUT_QUEUE_TABS) {
      expect(PAYOUT_STATUS_LABELS[status]).toBeTruthy();
    }
    for (const method of ["bkash", "nagad", "rocket", "bank"]) {
      expect(PAYOUT_METHOD_LABELS[method]).toBeTruthy();
    }
  });
});
