import { readFileSync } from "node:fs";
import { describe, expect, it } from "vitest";

// Regression: the follow button on the dark author card inherited the
// card's white text colour onto its white pill background (invisible label).
const css = readFileSync(new URL("../app/globals.css", import.meta.url), "utf8");

describe("author card button contrast", () => {
  it("follow button on the author card has dark text on its white pill", () => {
    const rule = css.match(/\.author-card \.like-btn\{([^}]*)\}/)?.[1] ?? "";
    expect(rule).toContain("color:var(--green)");
  });

  it("active (following) state stays readable on the dark card", () => {
    const rule = css.match(/\.author-card \.like-btn\.active\{([^}]*)\}/)?.[1] ?? "";
    expect(rule).toContain("background:var(--gold)");
    expect(rule).toContain("color:#1b1814");
  });
});
