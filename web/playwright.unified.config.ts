import { defineConfig } from "@playwright/test";

export default defineConfig({
  testDir: "./e2e",
  testMatch: /unified-preview\.spec\.ts$/,
  workers: 2,
  timeout: 60_000,
  reporter: [["list"]],
  outputDir: "test-results/unified",
  use: {
    baseURL: process.env.DUCKOS_TEST_BASE_URL ?? "http://127.0.0.1:5187",
    headless: true,
    actionTimeout: 5000,
    screenshot: "only-on-failure",
  },
});
