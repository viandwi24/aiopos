// A database that the browser deleted must be recognised as a loss, using the real localStorage and
// IndexedDB of Chromium. (The unit tests use fakes; this proves the marker really lives outside the database.)
import type { Server } from "node:http";
import { expect, test } from "@playwright/test";
import { startServer } from "./server";

const PORT = 4183;
let server: Server;
test.beforeAll(async () => {
  server = await startServer(PORT);
});
test.afterAll(() => {
  server.close();
});

test("an installed device whose database was deleted is reported as lost", async ({ page }) => {
  await page.goto(`http://127.0.0.1:${PORT}/`);
  const result = await page.evaluate(() =>
    (
      window as unknown as {
        harness: {
          installThenLoseDatabase(n: string): Promise<{ before: string; after: string; persist: string }>;
        };
      }
    ).harness.installThenLoseDatabase(`lost-${Date.now()}`),
  );
  expect(result.before).toBe("ok");
  expect(result.after).toBe("lost");
  // headless Chromium may or may not grant persistent storage; the call must answer, not throw
  expect(["persistent", "best_effort", "unsupported"]).toContain(result.persist);
});
