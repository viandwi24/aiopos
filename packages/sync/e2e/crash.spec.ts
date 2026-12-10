// Forced close: the browser PROCESS is killed with SIGKILL in the middle of saving sales, over and over,
// on the same profile. After every restart the data must be whole: each order has all its lines, its
// payment and its mutation, or none of them (no half-written sale); device_seq has no gap; and every
// sale the store reported as saved is still there. docs/architecture/offline-sync.md section 8.2.
import { type ChildProcess, spawn } from "node:child_process";
import { existsSync, mkdtempSync, readdirSync, rmSync } from "node:fs";
import type { Server } from "node:http";
import { homedir, tmpdir } from "node:os";
import { join } from "node:path";
import { type Browser, chromium, expect, type Page, test } from "@playwright/test";
import { startServer } from "./server";

const WEB_PORT = 4182;
const CDP_PORT = 9334;
const DB = "crash-test";
const KILLS = 5;
// A cashier does not save sales back to back: the default writer pauses 40 ms between sales. Setting
// CRASH_PACE_MS=0 makes the writer saturate the disk, which is the stress variant (see the PR notes:
// Chromium can then throw away the whole database after SIGKILL; that is a browser behaviour, not a half-written sale).
const PACE_MS = Number(process.env.CRASH_PACE_MS ?? 40);

type Verdict = { orders: number; lines: number; payments: number; mutations: number; problems: string[] };

/** The headless shell Playwright installed (full Chromium if that is what is there). */
function browserBinary(): string {
  const root = process.env.PLAYWRIGHT_BROWSERS_PATH ?? join(homedir(), ".cache", "ms-playwright");
  for (const dir of existsSync(root) ? readdirSync(root) : []) {
    const shell = join(root, dir, "chrome-headless-shell-linux64", "chrome-headless-shell");
    if (dir.startsWith("chromium_headless_shell") && existsSync(shell)) return shell;
  }
  return chromium.executablePath();
}

async function waitForCdp(): Promise<void> {
  for (let i = 0; i < 100; i++) {
    try {
      if ((await fetch(`http://127.0.0.1:${CDP_PORT}/json/version`)).ok) return;
    } catch {
      // not up yet
    }
    await new Promise((r) => setTimeout(r, 100));
  }
  throw new Error("browser did not start");
}

let server: Server;
let profile: string;
test.beforeAll(async () => {
  server = await startServer(WEB_PORT);
  profile = mkdtempSync(join(tmpdir(), "sync-crash-"));
});
test.afterAll(() => {
  server.close();
  rmSync(profile, { recursive: true, force: true });
});

async function launch(): Promise<{ child: ChildProcess; browser: Browser; page: Page }> {
  const child = spawn(
    browserBinary(),
    [
      "--headless",
      "--no-sandbox",
      "--disable-gpu",
      `--remote-debugging-port=${CDP_PORT}`,
      `--user-data-dir=${profile}`,
      "about:blank",
    ],
    { stdio: "ignore", detached: true },
  );
  await waitForCdp();
  const browser = await chromium.connectOverCDP(`http://127.0.0.1:${CDP_PORT}`);
  const context = browser.contexts()[0] ?? (await browser.newContext());
  const page = await context.newPage();
  await page.goto(`http://127.0.0.1:${WEB_PORT}/`);
  return { child, browser, page };
}

/** Kill the browser AND its helper processes (like the tablet killing the whole app), and wait until all are gone. */
async function kill9(child: ChildProcess): Promise<void> {
  const group = -(child.pid ?? 0);
  try {
    process.kill(group, "SIGKILL");
  } catch {
    // already gone
  }
  for (let i = 0; i < 200; i++) {
    try {
      process.kill(group, 0);
    } catch {
      return;
    }
    await new Promise((r) => setTimeout(r, 25));
  }
  throw new Error("browser processes did not exit");
}

test(`the browser is killed ${KILLS} times while saving sales and no sale is half-written or lost`, async () => {
  let savedAtLeast = 0;
  let nextOrder = 0;

  for (let round = 1; round <= KILLS + 1; round++) {
    const { child, browser, page } = await launch();
    try {
      const run = <T>(expression: string): Promise<T> => page.evaluate(expression) as Promise<T>;

      // 1. whatever the last kill left behind must be whole, and nothing acknowledged may be missing
      const verdict = await run<Verdict>(`window.harness.verify(${JSON.stringify(DB)})`);
      process.stdout.write(
        `round ${round}: after restart ${JSON.stringify({ ...verdict, problems: verdict.problems.length })}\n`,
      );
      expect(verdict.problems).toEqual([]);
      expect(verdict.orders).toBeGreaterThanOrEqual(savedAtLeast);
      expect(verdict.orders).toBe(verdict.lines / 5);
      expect(verdict.orders).toBe(verdict.payments);

      if (round > KILLS) {
        await kill9(child);
        await browser.close().catch(() => {});
        break;
      }

      // 2. keep saving sales, then pull the plug at a random moment
      nextOrder = verdict.orders;
      await run<void>(
        `window.harness.startWriting(${JSON.stringify(DB)}, ${nextOrder}, "strict", ${PACE_MS})`,
      );
      const target = PACE_MS > 0 ? 3 + Math.floor(Math.random() * 12) : 30 + Math.floor(Math.random() * 150);
      let acked = 0;
      while (acked < target) {
        acked = await page.evaluate(() => (window as unknown as { acked: number }).acked);
        await new Promise((r) => setTimeout(r, 5));
      }
      savedAtLeast = verdict.orders + acked;
      await kill9(child);
      await browser.close().catch(() => {});
    } finally {
      // a failed expectation must not leave a browser running on the port
      await kill9(child);
    }
  }
});
