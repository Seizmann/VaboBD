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
