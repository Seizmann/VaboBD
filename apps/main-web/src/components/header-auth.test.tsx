import { describe, expect, it } from "vitest";
import { renderToString } from "react-dom/server";
import { MobileMenu } from "./header-auth";
import type { Me } from "@/lib/api";

// No DOM test env in this repo (see blocks.test.tsx), so render the
// presentational MobileMenu to string: toggle wiring (Escape/outside
// click/focus) lives in HeaderAuth effects and needs a browser check.
const noop = () => {};
const me: Me = {
  id: "u1",
  email: "rahim@example.com",
  username: "rahim",
  display_name: "রহিম উদ্দিন",
  role: "user",
  email_verified: true,
  trust_level: "new",
  trainer_status: "none",
};

describe("MobileMenu", () => {
  it("closed + logged in: bell, collapsed hamburger, all links in hidden panel", () => {
    const html = renderToString(
      <MobileMenu me={me} unread={3} open={false} onToggle={noop} onClose={noop} onLogout={noop} />,
    );
    expect(html).toContain('aria-expanded="false"');
    expect(html).toContain('aria-label="মেনু খুলুন"');
    expect(html).toContain('aria-controls="mobile-menu"');
    expect(html).toContain('id="mobile-menu"');
    expect(html).toContain('hidden=""');
    expect(html).toContain('href="/notifications"');
    for (const label of ["হোম", "ক্যাটাগরি", "খুঁজুন", "লিখুন", "সংরক্ষিত", "আমার পোস্ট", "ভাবনা", "রহিম উদ্দিন", "Logout"]) {
      expect(html).toContain(label);
    }
    expect(html).toContain('href="/@rahim"');
    expect(html).not.toContain("Login");
  });

  it("open + logged out: expanded hamburger, Login/Signup, no auth links", () => {
    const html = renderToString(
      <MobileMenu me={null} unread={0} open onToggle={noop} onClose={noop} onLogout={noop} />,
    );
    expect(html).toContain('aria-expanded="true"');
    expect(html).toContain('aria-label="মেনু বন্ধ করুন"');
    expect(html).not.toContain('hidden=""');
    expect(html).toContain('href="/login"');
    expect(html).toContain('href="/register"');
    expect(html).toContain("লিখুন");
    expect(html).not.toContain("Logout");
    expect(html).not.toContain("সংরক্ষিত");
    expect(html).not.toContain('href="/notifications"');
  });
});
