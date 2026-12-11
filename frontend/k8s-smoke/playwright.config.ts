import { defineConfig, devices } from "@playwright/test";

export default defineConfig({
  testDir: ".",
  testMatch: "order.spec.ts",
  outputDir: "../.dev/playwright-k8s",
  timeout: 60_000,
  use: { ...devices["Desktop Chrome"] },
});
