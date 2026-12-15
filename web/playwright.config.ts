import { defineConfig } from "@playwright/test";

// RC5: the browser suite is self-contained. `npx playwright test`
// serves the production build via `vite preview --port 4173`
// (webServer below); page.request fixtures drive the real bundle.
// Fixture-driven specs state in their header comments that browser
// success stays distinct from native backend qualification.
//
// CA-018: the live deployed-backend smoke is NOT part of this config.
// It has its own config (playwright.live.config.ts) that points at an
// operator-provided URL — mixing the two made the mandatory fixture
// suite report connection-refused failures against a hardcoded
// 127.0.0.1:8080 that the fixture run never starts.
export default defineConfig({
  testDir: "./e2e",
  testMatch:
    /(easy-devices|unified-preview|safe-apply-disconnect|frr-status-order)\.spec\.ts$/,
  timeout: 30_000,
  fullyParallel: false,
  workers: 1,
  reporter: [["list"]],
  use: {
    headless: true,
    viewport: { width: 1280, height: 800 },
    actionTimeout: 10_000,
    navigationTimeout: 15_000,
    baseURL: "http://127.0.0.1:4173",
  },
  webServer: {
    command: "npm run build && npm run preview -- --port 4173 --strictPort",
    url: "http://127.0.0.1:4173",
    reuseExistingServer: false,
    timeout: 120_000,
  },
  projects: [
    {
      name: "chromium",
      use: { browserName: "chromium" },
    },
  ],
});
