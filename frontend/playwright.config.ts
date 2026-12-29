import { defineConfig } from "@playwright/test";

/**
 * Whole calls and the first setup, see e2e/world.ts. `wails3 task e2e` builds what they need
 * and runs them.
 */
export default defineConfig({
  testDir: "e2e",
  testMatch: ["calls.ts", "setup.ts"],
  fullyParallel: true,
  workers: 2,
  timeout: 90_000,
  expect: { timeout: 20_000 },
  retries: process.env.CI ? 1 : 0,
  forbidOnly: !!process.env.CI,
  preserveOutput: "failures-only",
  reporter: process.env.CI ? [["list"], ["github"]] : "list",
  use: {
    viewport: { width: 1000, height: 640 },
    trace: "retain-on-failure",
    launchOptions: {
      // A microphone that beeps and a camera with a moving picture, both made up by
      // Chromium. Nothing reaches the speakers.
      args: [
        "--use-fake-ui-for-media-stream",
        "--use-fake-device-for-media-stream",
        "--mute-audio",
        "--js-flags=--expose-gc", // for tests to tidy up when it hurts the most
      ],
    },
  },
});
