// Proves a deploy does not break a tab that is still open (issue #66). Two builds of the app ("t1" and "t2")
// are made once; a tiny server plays the host and is switched from t1 to t2 like a real deploy.
// t2's files get new names (as content hashes do when code changes), so the old files are really gone.
import { spawnSync } from "node:child_process";
import {
  existsSync,
  mkdirSync,
  readdirSync,
  readFileSync,
  renameSync,
  rmSync,
  statSync,
  writeFileSync,
} from "node:fs";
import { createServer, type Server } from "node:http";
import { extname, join } from "node:path";
import { expect, type Page, test } from "@playwright/test";

const APP = join(import.meta.dirname, "..");
const WORK = join(APP, ".e2e-deploy");
const PORT = 4184;
const ORIGIN = `http://localhost:${PORT}`;
const TYPES: Record<string, string> = {
  ".html": "text/html",
  ".js": "text/javascript",
  ".css": "text/css",
  ".json": "application/json",
  ".webmanifest": "application/manifest+json",
  ".woff2": "font/woff2",
  ".png": "image/png",
  ".svg": "image/svg+xml",
};
const TEXT = new Set([".html", ".js", ".css", ".json", ".webmanifest"]);

function files(dir: string): string[] {
  return readdirSync(dir).flatMap((name) => {
    const path = join(dir, name);
    return statSync(path).isDirectory() ? files(path) : [path];
  });
}

function build(version: string): string {
  const dir = join(WORK, version);
  const run = spawnSync("bun", ["run", "build"], {
    cwd: APP,
    encoding: "utf8",
    env: { ...process.env, APP_VERSION: version, BUILD_DIR: dir, KIT_OUT_DIR: join(WORK, `kit-${version}`) },
  });
  if (run.status !== 0) throw new Error(`build ${version} failed:\n${run.stdout}\n${run.stderr}`);
  return dir;
}

/** Gives every file under _app/immutable a new name and rewrites the references to it. */
function rename(dir: string, suffix: string): void {
  const immutable = files(join(dir, "_app", "immutable"));
  const names = new Map<string, string>();
  for (const file of immutable) {
    const base = file.slice(file.lastIndexOf("/") + 1);
    const dot = base.lastIndexOf("."); // ...hash.ext
    names.set(base, `${base.slice(0, dot)}${suffix}${base.slice(dot)}`);
  }
  for (const file of files(dir).filter((f) => TEXT.has(extname(f)))) {
    let text = readFileSync(file, "utf8");
    for (const [from, to] of names) text = text.replaceAll(from, to);
    writeFileSync(file, text);
  }
  for (const file of immutable) {
    const base = file.slice(file.lastIndexOf("/") + 1);
    renameSync(file, join(file.slice(0, file.length - base.length), names.get(base) as string));
  }
}

// One server and one pair of builds for the whole file, so the tests run one after the other.
test.describe.configure({ mode: "serial" });

let server: Server;
let root = "";
const dirs = { t1: "", t2: "" };

test.beforeAll(async () => {
  test.setTimeout(240_000);
  rmSync(WORK, { recursive: true, force: true });
  mkdirSync(WORK, { recursive: true });
  dirs.t1 = build("t1");
  dirs.t2 = build("t2");
  rename(dirs.t2, "-v2");
  root = dirs.t1;
  server = createServer((request, response) => {
    const path = decodeURIComponent(new URL(request.url ?? "/", ORIGIN).pathname);
    const file = join(root, path);
    const found = file.startsWith(root) && existsSync(file) && statSync(file).isFile();
    // Like the real host: a missing file with an extension is a 404, a page address gets the SPA entry.
    const target = found ? file : extname(path) === "" ? join(root, "index.html") : null;
    if (target === null) {
      response.writeHead(404).end("not found");
      return;
    }
    response.writeHead(200, {
      "content-type": TYPES[extname(target)] ?? "application/octet-stream",
      "cache-control": "no-store",
    });
    response.end(readFileSync(target));
  });
  await new Promise<void>((resolve) => server.listen(PORT, resolve));
});

test.afterAll(async () => {
  await new Promise<void>((resolve) => (server ? server.close(() => resolve()) : resolve()));
  rmSync(WORK, { recursive: true, force: true });
});

/** The page's build, read from the global SvelteKit puts in the page (its name comes from the version). */
const pageBuild = (page: Page): Promise<string | undefined> =>
  page.evaluate(() => Object.keys(window).find((key) => key.startsWith("__sveltekit_")));
const cacheNames = (page: Page): Promise<string[]> => page.evaluate(async () => (await caches.keys()).sort());
const controlled = (page: Page): Promise<boolean> =>
  page.evaluate(() => navigator.serviceWorker.controller !== null);
const checkForUpdate = (page: Page): Promise<void> =>
  page.evaluate(async () => {
    await (await navigator.serviceWorker.getRegistration())?.update();
  });

test("a deploy does not break open tabs, and the new version waits for the cashier", async ({
  context,
  page,
}) => {
  root = dirs.t1;
  await page.goto(`${ORIGIN}/contoh`);
  await expect.poll(() => controlled(page)).toBe(true);
  expect(await cacheNames(page)).toEqual(["shell-t1"]);
  const buildT1 = await pageBuild(page);

  // A second tab, opened before the deploy and left untouched.
  const other = await context.newPage();
  await other.goto(`${ORIGIN}/contoh`);
  await expect.poll(() => controlled(other)).toBe(true);
  // A mark in the page's memory: a reload (silent or not) would wipe it, like a half-filled cart.
  await other.evaluate(() => {
    (window as unknown as { __cart: string }).__cart = "tab 2";
  });

  // Deploy: the host now has only the new files; the new worker installs but must wait.
  root = dirs.t2;
  await checkForUpdate(page);
  await expect(page.getByTestId("update-banner")).toBeVisible();
  await expect(page.getByTestId("update-banner")).toHaveText(/Versi baru siap, muat ulang/);
  expect(await cacheNames(page)).toEqual(["shell-t1", "shell-t2"]);

  // The old tab opens screens it has not loaded yet (`/`, which sends a new tablet on to /pasang). Their chunks no
  // longer exist on the host: the cache has them.
  await page.getByRole("link", { name: "Kembali" }).click();
  await expect(page.getByRole("heading", { level: 1 })).toHaveText("Pasang perangkat");

  // The cashier agrees: this tab reloads on the new version, the old caches stay for the other tab.
  await page.getByRole("button", { name: "Muat ulang" }).click();
  await expect(page.getByTestId("update-banner")).toBeHidden();
  await expect.poll(async () => (await pageBuild(page)) !== buildT1).toBe(true);
  await expect(page.getByRole("heading", { level: 1 })).toBeVisible();
  expect(await cacheNames(page)).toEqual(["shell-t1", "shell-t2"]);

  // The untouched tab was not reloaded and still works, although the host no longer has the old files.
  await other.getByRole("link", { name: "Kembali" }).click();
  await expect(other.getByRole("heading", { level: 1 })).toHaveText("Pasang perangkat");
  // ...and it really was not reloaded: same build, memory intact. (The heading alone also shows after a reload.)
  expect(await pageBuild(other)).toBe(buildT1);
  expect(await other.evaluate(() => (window as unknown as { __cart?: string }).__cart)).toBe("tab 2");

  // Once that tab also moves to the new version, the old cache is deleted.
  await other.reload();
  await expect.poll(() => cacheNames(other)).toEqual(["shell-t2"]);
  await expect(other.getByRole("heading", { level: 1 })).toBeVisible();
});

test("tapping Nanti hides the banner and keeps the current version running", async ({ page }) => {
  root = dirs.t1;
  await page.goto(`${ORIGIN}/contoh`);
  await expect.poll(() => controlled(page)).toBe(true);
  root = dirs.t2;
  await checkForUpdate(page);
  await page.getByRole("button", { name: "Nanti" }).click();
  await expect(page.getByTestId("update-banner")).toBeHidden();
  await page.getByRole("link", { name: "Kembali" }).click();
  await expect(page.getByRole("heading", { level: 1 })).toHaveText("Pasang perangkat");
});
