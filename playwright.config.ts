import { defineConfig } from "@playwright/test";

export default defineConfig({
  testDir: "tests/e2e",
  timeout: 60_000,
  use: { baseURL: "http://127.0.0.1:3100" },
  webServer: {
    command:
      "pnpm --filter @vabobd/main-web build && pnpm --filter @vabobd/main-web exec next start -p 3100",
    url: "http://127.0.0.1:3100",
    timeout: 300_000,
    reuseExistingServer: !process.env.CI,
    env: { NEXT_PUBLIC_API_BASE_URL: "http://127.0.0.1:9" },
  },
});
