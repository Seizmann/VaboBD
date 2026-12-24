import { readFileSync } from "node:fs";
import { describe, expect, it } from "vitest";

// Owner feedback 2026-12-24 (mobile screenshots): the display name
// wrapped awkwardly with the verified badge stranded beside the second
// line, and the "Founding Trainer" pill broke across lines and was
// clipped at the card edge. These assertions pin the layout rules that
// prevent that; visual verification happens at ~360px and desktop.
const css = readFileSync(new URL("../app/globals.css", import.meta.url), "utf8");

function rule(selector: string): string {
  const escaped = selector.replace(/[.*+?^${}()|[\]\\]/g, "\\$&");
  return css.match(new RegExp(`${escaped}\\s*\\{([^}]*)\\}`))?.[1] ?? "";
}

describe("profile header layout", () => {
  it("badge pills never wrap internally or overflow the card", () => {
    for (const selector of [".role-badge", ".author-badge"]) {
      expect(rule(selector)).toContain("white-space: nowrap");
      expect(rule(selector)).toContain("max-width: 100%");
    }
  });

  it("name and verified badge align in a centred flex row", () => {
    const row = rule(".profile-name-row");
    expect(row).toContain("display: flex");
    expect(row).toContain("align-items: center");
    expect(row).toContain("justify-content: center");
    expect(row).toContain("flex-wrap: wrap");
    expect(rule(".profile-name-row .verified-badge")).toContain("flex: none");
    expect(rule(".profile-name")).toContain("min-width: 0");
  });

  it("trainer badge sits in its own centred, wrapping row", () => {
    const badges = rule(".profile-badges");
    expect(badges).toContain("display: flex");
    expect(badges).toContain("justify-content: center");
    expect(badges).toContain("flex-wrap: wrap");
  });

  it("stats are three evenly distributed columns", () => {
    const stats = rule(".profile-stats");
    expect(stats).toContain("display: grid");
    expect(stats).toContain("grid-template-columns: repeat(3, 1fr)");
  });

  it("cover band and overlapping avatar give the header hierarchy", () => {
    expect(rule(".profile-cover")).toContain("height: 104px");
    expect(rule(".profile-avatar")).toContain("margin-top: -52px");
    expect(rule(".profile-head")).toContain("overflow: hidden");
  });
});
