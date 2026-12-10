// The staging flag VITE_POS_PRINTER_SIM=1 (issue #89): the simulated printer and the receipt preview, with no demo
// catalog. Two builds of the app are made once, one with the flag and one without (a release build), and a tiny
// server plays the host. The main e2e build has VITE_POS_DEMO=1 and so cannot show this difference.
import { spawnSync } from "node:child_process";
import { existsSync, mkdirSync, readFileSync, rmSync, statSync } from "node:fs";
import { createServer, type Server } from "node:http";
import { extname, join } from "node:path";
import { expect, type Page, test } from "@playwright/test";

const APP = join(import.meta.dirname, "..");
const WORK = join(APP, ".e2e-sim");
const PORTS = { plain: 4185, sim: 4186 };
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

function build(variant: Variant): string {
  const dir = join(WORK, variant);
  const flag = variant === "sim" ? { VITE_POS_PRINTER_SIM: "1" } : {};
  const run = spawnSync("bun", ["run", "build"], {
    cwd: APP,
    encoding: "utf8",
    env: { ...process.env, ...flag, BUILD_DIR: dir, KIT_OUT_DIR: join(WORK, `kit-${variant}`) },
  });
  if (run.status !== 0) throw new Error(`build ${variant} failed:\n${run.stdout}\n${run.stderr}`);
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

const uuid = (n: number) => `0193a6f2-9000-7000-8000-${String(n).padStart(12, "0")}`;

/** Pair the tablet against a fake API, then put a signed-in cashier in the local store (the PIN screen is a separate PR). */
async function pairedWithCashier(page: Page, origin: string) {
  const cors = { "access-control-allow-origin": "*", "access-control-allow-headers": "*" };
  await page.route("http://localhost:8080/v1/devices/pair", (route) =>
    route.request().method() === "OPTIONS"
      ? route.fulfill({ status: 204, headers: cors })
      : route.fulfill({
          status: 201,
          contentType: "application/json",
          headers: cors,
          body: JSON.stringify({
            device_id: uuid(1),
            device_code: "K2",
            device_token: "pdv_fake_token_for_the_test",
            business_id: uuid(2),
            outlet_id: uuid(3),
            cash_drawer_id: uuid(4),
            outlet_code: "KMG",
          }),
        }),
  );
  await page.goto(`${origin}/pasang`);
  for (const d of "482913") await page.locator(`[data-key="${d}"]`).click();
  await page.getByTestId("device-name").fill("Tablet depan");
  await page.getByRole("button", { name: "Pasang", exact: true }).click();
  await expect(page.getByRole("heading", { name: "Siapa yang bertugas?" })).toBeVisible();
  await page.evaluate(
    () =>
      new Promise<void>((resolve, reject) => {
        const open = indexedDB.open("pos-local");
        open.onerror = () => reject(open.error);
        open.onsuccess = () => {
          const tx = open.result.transaction("meta", "readwrite");
          const meta = tx.objectStore("meta");
          meta.put({ membership_id: "m-1", display_name: "Sari" }, "session");
          // Without pulled settings the cashier is blocked (#142); this test is about the printer, so tax 0.
          meta.put({ tax_rate_bp: 0 }, "settings");
          tx.oncomplete = () => {
            open.result.close();
            resolve();
          };
        };
      }),
  );
  await page.goto(`${origin}/kasir`);
}

test("with the flag the cashier has the simulated printer and still no demo catalog", async ({ page }) => {
  await pairedWithCashier(page, `http://localhost:${PORTS.sim}`);
  await expect(page.getByTestId("pay")).toBeVisible();
  await expect(page.getByTestId("demo-printer")).toBeVisible();
  await expect(page.getByTestId("demo-printer-toggle")).toHaveText("Nyala");
  await page.getByTestId("demo-printer-show").click();
  await expect(page.getByTestId("demo-printer-preview")).toContainText("Belum ada yang tercetak.");
  // The demo store ("Nasi Goreng", ...) belongs to VITE_POS_DEMO only: staging shows what came from the server.
  await expect(page.getByRole("button", { name: /^Nasi Goreng/ })).toHaveCount(0);
});

test("a release build without the flag has no simulated printer", async ({ page }) => {
  await pairedWithCashier(page, `http://localhost:${PORTS.plain}`);
  await expect(page.getByTestId("pay")).toBeVisible();
  await expect(page.getByTestId("demo-printer")).toHaveCount(0);
});
