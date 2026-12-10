import { defineConfig } from "@playwright/test";

const BUILDS = /(sw-update|printer-sim|bench)/;
const use = { browserName: "chromium", viewport: { width: 1024, height: 768 } } as const;

// Runs against the production build (`vite preview`), which is what the tablet gets.
export default defineConfig({
  testDir: "e2e",
  fullyParallel: true,
  reporter: [["list"]],
  use: { baseURL: "http://localhost:4173", trace: "retain-on-failure" },
  // Three spec files run their own `vite build` (sw-update, printer-sim, bench) and Vite allows one build at a time per
  // project, so they run as projects one after the other, after the main tests.
  projects: [
    { name: "chromium", testIgnore: BUILDS, use },
    { name: "deploys", testMatch: /sw-update/, dependencies: ["chromium"], use },
    { name: "printer-sim", testMatch: /printer-sim/, dependencies: ["deploys"], use },
    { name: "bench", testMatch: /bench/, dependencies: ["printer-sim"], use },
  ],
  webServer: {
    // The demo store is built in for the cashier screen tests only; a release build has no VITE_POS_DEMO.
    command: "VITE_POS_DEMO=1 bun run build && bun run preview",
    url: "http://localhost:4173",
    reuseExistingServer: !process.env.CI,
    timeout: 120_000,
  },
});
