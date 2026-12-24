import { expect, test } from "@playwright/test";

// Step 17 hardening specs. The Playwright webServer points the API at a
// dead port (127.0.0.1:9), so these assert render/redirect/error states
// with the backend down — same convention as home.spec.ts.

test("security headers are present on the home page", async ({ page }) => {
  const response = await page.goto("/");
  const headers = response?.headers() ?? {};
  expect(headers["x-frame-options"]).toBe("SAMEORIGIN");
  expect(headers["x-content-type-options"]).toBe("nosniff");
  expect(headers["referrer-policy"]).toBe("strict-origin-when-cross-origin");
  expect(headers["content-security-policy"]).toContain("frame-ancestors 'self'");
  expect(headers["content-security-policy"]).toContain("object-src 'none'");
  expect(headers["permissions-policy"]).toContain("camera=()");
});

test("oauth consent renders error state when API is down", async ({ page }) => {
  await page.goto("/oauth/consent?request_id=e2e-test-request");
  await expect(page.getByRole("heading", { name: "অনুমতি" })).toBeVisible();
  await expect(page.locator(".form-error[role='alert']")).toBeVisible();
});

test("oauth consent without request_id renders guidance", async ({ page }) => {
  await page.goto("/oauth/consent");
  await expect(page.getByRole("heading", { name: "অনুমতি" })).toBeVisible();
  await expect(page.getByText(/অনুরোধটি পাওয়া যায়নি/)).toBeVisible();
});

for (const [path, heading] of [
  ["/privacy", "Privacy Policy"],
  ["/terms", "Terms of Service"],
  ["/earning-rules", "Earning Rules"],
] as const) {
  test(`legal page ${path} renders heading`, async ({ page }) => {
    await page.goto(path);
    await expect(page.getByRole("heading", { name: heading })).toBeVisible();
  });
}

test("trainer apply redirects to login when unauthenticated", async ({ page }) => {
  await page.goto("/trainer/apply");
  await page.waitForURL(/\/login/);
  expect(page.url()).toContain("next=");
  expect(decodeURIComponent(page.url())).toContain("/trainer/apply");
  await expect(page.getByLabel("Email")).toBeVisible();
});
