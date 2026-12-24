import { expect, test } from "@playwright/test";

test("home renders with design shell even when API is down", async ({ page }) => {
  await page.goto("/");
  await expect(page.getByRole("banner").getByRole("link", { name: "VaboBD.top" })).toBeVisible();
  await expect(page.getByPlaceholder("খুঁজুন...")).toBeVisible();
  await expect(page.getByRole("heading", { name: "Featured Posts" })).toBeVisible();
  await expect(page.getByRole("heading", { name: "সব Category" })).toBeVisible();
});

test("login page renders form", async ({ page }) => {
  await page.goto("/login");
  await expect(page.getByLabel("Email")).toBeVisible();
  await expect(page.getByRole("button", { name: /Login/ })).toBeVisible();
});

test("write page redirects to login when unauthenticated", async ({ page }) => {
  await page.goto("/write");
  await page.waitForURL(/\/login/);
  await expect(page.getByLabel("Email")).toBeVisible();
});

test("my-posts redirects to login when unauthenticated", async ({ page }) => {
  await page.goto("/my-posts");
  await page.waitForURL(/\/login/);
});

test("notifications redirects to login when unauthenticated", async ({ page }) => {
  await page.goto("/notifications");
  await page.waitForURL(/\/login/);
});

test("bookmarks redirects to login when unauthenticated", async ({ page }) => {
  await page.goto("/bookmarks");
  await page.waitForURL(/\/login/);
});
