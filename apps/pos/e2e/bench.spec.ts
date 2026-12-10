// The hidden PIN speed page (/bench/pin, issue #21): dummy data only, in a Web Worker, no link from the app, no
// network. It exists only in a build with VITE_POS_BENCH=1; a release build has no page and no worker chunk, so the
// tablet never precaches it (bundle budget, issue #134). Two builds are made once: with the flag and a release build.
import { spawnSync } from "node:child_process";
import { existsSync, mkdirSync, readdirSync, readFileSync, rmSync, statSync } from "node:fs";
import { createServer, type Server } from "node:http";
import { extname, join } from "node:path";
import { expect, test } from "@playwright/test";

const APP = join(import.meta.dirname, "..");
const WORK = join(APP, ".e2e-bench");
const PORTS = { release: 4187, bench: 4188 };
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

type Variant = keyof typeof PORTS;
const servers: Server[] = [];
const sizes: Record<string, number> = {};

function bytesUnder(dir: string): number {
  return readdirSync(dir, { withFileTypes: true }).reduce(
    (sum, e) => sum + (e.isDirectory() ? bytesUnder(join(dir, e.name)) : statSync(join(dir, e.name)).size),
    0,
  );
}

function build(variant: Variant): string {
  const dir = join(WORK, variant);
  const flag = variant === "bench" ? { VITE_POS_BENCH: "1" } : {};
  const run = spawnSync("bun", ["run", "build"], {
    cwd: APP,
    encoding: "utf8",
    env: { ...process.env, ...flag, BUILD_DIR: dir, KIT_OUT_DIR: join(WORK, `kit-${variant}`) },
  });
  if (run.status !== 0) throw new Error(`build ${variant} failed:\n${run.stdout}\n${run.stderr}`);
  sizes[variant] = bytesUnder(join(dir, "_app"));
  return dir;
}

function serve(root: string, port: number): Promise<void> {
  const server = createServer((request, response) => {
    const path = decodeURIComponent(new URL(request.url ?? "/", `http://localhost:${port}`).pathname);
    const file = join(root, path);
    const found = file.startsWith(root) && existsSync(file) && statSync(file).isFile();
    const target = found ? file : extname(path) === "" ? join(root, "index.html") : null;
    if (target === null) {
      response.writeHead(404).end("not found");
      return;
    }
    response.writeHead(200, { "content-type": TYPES[extname(target)] ?? "application/octet-stream" });
    response.end(readFileSync(target));
  });
  servers.push(server);
  return new Promise((resolve) => server.listen(port, resolve));
}

test.describe.configure({ mode: "serial" });
test.use({ viewport: { width: 1024, height: 768 } });

test.beforeAll(async () => {
  test.setTimeout(240_000);
  rmSync(WORK, { recursive: true, force: true });
  mkdirSync(WORK, { recursive: true });
  for (const variant of Object.keys(PORTS) as Variant[]) await serve(build(variant), PORTS[variant]);
});

test.afterAll(async () => {
  await Promise.all(servers.map((s) => new Promise<void>((resolve) => s.close(() => resolve()))));
  rmSync(WORK, { recursive: true, force: true });
});

test("with VITE_POS_BENCH=1: 20 runs in a worker, median and p95, no API call", async ({ page }) => {
  const apiCalls: string[] = [];
  page.on("request", (req) => {
    if (req.url().includes("/v1/") || req.url().startsWith("http://localhost:8080")) apiCalls.push(req.url());
  });

  await page.goto(`http://localhost:${PORTS.bench}/bench/pin`);
  await expect(page.getByRole("heading", { level: 1, name: "Uji kecepatan PIN" })).toBeVisible();
  await expect(page.getByTestId("bench-device")).toContainText("memori 8192 KiB, putaran 2, jalur 1");

  await page.getByTestId("bench-start").click();
  await expect(page.getByTestId("bench-result")).toBeVisible({ timeout: 60_000 });

  const median = Number.parseInt(
    ((await page.getByTestId("bench-median").textContent()) ?? "").replace(/\D/g, ""),
    10,
  );
  const p95 = Number.parseInt(
    ((await page.getByTestId("bench-p95").textContent()) ?? "").replace(/\D/g, ""),
    10,
  );
  expect(median).toBeGreaterThan(0);
  expect(p95).toBeGreaterThanOrEqual(median);
  await expect(page.getByTestId("bench-result")).toContainText("Hasil hitung konsisten.");
  await expect(page.getByTestId("bench-verdict")).not.toBeEmpty();
  expect(apiCalls).toEqual([]);
});

test("the home page does not link to the bench page", async ({ page }) => {
  await page.goto(`http://localhost:${PORTS.bench}/`);
  await expect(page.getByRole("heading", { level: 1 })).toBeVisible();
  expect(await page.locator('a[href*="bench"]').count()).toBe(0);
});

test("a release build has no bench page, no worker chunk, and is smaller", async ({ page }) => {
  await page.goto(`http://localhost:${PORTS.release}/bench/pin`);
  await expect(page.getByTestId("bench-pin")).toHaveCount(0);
  await expect(page.getByText("Uji kecepatan PIN")).toHaveCount(0);

  const chunks = readdirSync(join(WORK, "release", "_app"), { recursive: true, encoding: "utf8" });
  const text = chunks
    .filter((f) => f.endsWith(".js"))
    .map((f) => readFileSync(join(WORK, "release", "_app", f), "utf8"))
    .join("\n");
  expect(text).not.toContain("Uji kecepatan PIN");
  expect(sizes.release).toBeLessThan(sizes.bench);
});
