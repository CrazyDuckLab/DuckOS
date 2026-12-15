import { defineConfig } from "@playwright/test";

// CA-018: the live deployed-backend smoke runs separately from the
// self-contained fixture suite. It is an explicitly invoked gate:
//
//   DUCKOS_LIVE_URL=http://<host>:8080 \
//   DUCKOS_LIVE_USER=... DUCKOS_LIVE_PASSWORD=... \
//   npm run test:e2e:live
//
// The URL and the credentials come from the operator's environment —
// they are never stored in the source tree. Without DUCKOS_LIVE_URL
// the spec skips with an explicit reason: a missing live prerequisite
// is an honestly unmet gate, not a product defect. The fixture config
// (playwright.config.ts) no longer matches this spec.
export default defineConfig({
  testDir: "./e2e",
  testMatch: /live-(ui-smoke|safe-apply|dns-records|qos-plan|frr-tx)\.spec\.ts$|installed-(ui-chain|row-actions)\.spec\.ts$/,
  timeout: 60_000,
  fullyParallel: false,
  workers: 1,
  reporter: [["list"]],
  use: {
    headless: true,
    viewport: { width: 1280, height: 800 },
    actionTimeout: 15_000,
    navigationTimeout: 20_000,
    baseURL: process.env.DUCKOS_LIVE_URL ?? "http://127.0.0.1:8080",
    // Failure evidence: full trace + snapshot for post-mortem without
    // rerunning the installed chain.
    trace: "retain-on-failure",
    outputDir: "test-results/live",
  },
  projects: [{ name: "chromium", use: { browserName: "chromium" } }],
});
