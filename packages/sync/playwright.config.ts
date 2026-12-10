import { defineConfig } from "@playwright/test";

// The store is tested in a real browser engine: fake-indexeddb in `bun test` proves the logic,
// these specs prove it on Chromium's IndexedDB (speed and a forced kill of the browser process).
export default defineConfig({
  testDir: "e2e",
  testMatch: /.*\.spec\.ts/,
  workers: 1,
  timeout: 120_000,
  reporter: [["list"]],
  projects: [{ name: "chromium", use: { browserName: "chromium" } }],
});
