import { defineConfig } from "@playwright/test";
import base from "./playwright.config";

/** The real windows of Windows, see e2e/windows.ts. `wails3 task e2e-windows` runs it. */
export default defineConfig(base, {
  testMatch: "windows.ts",
  workers: 1, // there is one screen, and one pointer
  timeout: 240_000,
  expect: { timeout: 40_000 },
  retries: 0,
});
