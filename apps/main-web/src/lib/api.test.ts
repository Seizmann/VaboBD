import { describe, expect, it } from "vitest";
import { errorMessage, formatCount, formatDate } from "./api";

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
