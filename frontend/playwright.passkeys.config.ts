import { defineConfig, devices } from "@playwright/test";

/**
 * Passkey browser test (#206). Needs an API started with passkeys on for this origin:
 *   WEBAUTHN_RP_ID=localhost WEBAUTHN_RP_ORIGINS=http://localhost:5206 ALLOWED_ORIGINS=http://localhost:5206
 * and PUBLIC_API_URL pointing at it. Uses Chrome's virtual authenticator; no real device or key.
 */
const baseURL = process.env.BASE_URL || "http://localhost:5206";
const port = new URL(baseURL).port || "80";

export default defineConfig({
  testDir: "./e2e/passkeys",
  fullyParallel: false,
  workers: 1,
  retries: 0,
  reporter: [["list"]],
  use: {
    baseURL,
    trace: "retain-on-failure",
    screenshot: "only-on-failure",
    actionTimeout: 15000,
  },
  projects: [
    {
      name: "passkeys-chromium",
      use: {
        ...devices["Desktop Chrome"],
        launchOptions: { executablePath: process.env.PW_CHROMIUM_PATH, args: ["--no-sandbox"] },
      },
    },
  ],
  webServer: process.env.BASE_URL
    ? undefined
    : {
        command: `bun run paraglide && bunx vite build && bunx vite preview --host localhost --port ${port} --strictPort`,
        url: baseURL,
        reuseExistingServer: !process.env.CI,
        timeout: 300000,
      },
});
