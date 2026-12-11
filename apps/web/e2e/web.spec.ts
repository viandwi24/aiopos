import { readdirSync, readFileSync, statSync } from "node:fs";
import { join } from "node:path";
import { expect, test } from "@playwright/test";
import { product } from "@pos/config/product";
import { FakeCatalogApi } from "./fake-catalog-api";

const ORANGE = "rgb(206, 69, 8)"; // DESIGN.md accent #CE4508
const BUILD = join(import.meta.dirname, "..", "build");

function walk(dir: string): string[] {
  return readdirSync(dir).flatMap((name) => {
    const path = join(dir, name);
    return statSync(path).isDirectory() ? walk(path) : [path];
  });
}

test("the three route groups answer", async ({ page }) => {
  await new FakeCatalogApi().install(page);
  await page.goto("/");
  await expect(page.getByRole("heading", { level: 1 })).toHaveText(product.name);
  await page.goto("/admin");
  await expect(page.getByRole("heading", { level: 1 })).toHaveText("Ringkasan");
  await expect(page.getByRole("navigation", { name: "Menu utama" })).toBeVisible();
  await page.goto("/owner");
  await expect(page.getByRole("heading", { level: 1 })).toHaveText("Hari ini");
});

// The owner's phone view reads the API with the signed-in cookie (like the back office), so only public pages
// are rendered on the server.
test("public pages are rendered on the server (no JavaScript needed to read them)", async ({ request }) => {
  const html = await (await request.get("/")).text();
  expect(html).toContain(product.name);
  expect(html).toContain('lang="id"');
});

test("example page: button, input and dialog use the design tokens", async ({ page }) => {
  await page.goto("/contoh");
  const gallery = page.getByTestId("gallery");
  const primary = gallery.getByRole("button", { name: "Bayar" });
  await expect(primary).toHaveCSS("background-color", ORANGE);
  await expect(primary).toHaveCSS("font-family", /Instrument Sans Variable/);
  await expect(gallery.getByLabel("Nama pelanggan")).toHaveCSS("border-top-color", "rgb(217, 214, 204)");
  await expect(page.locator("body")).toHaveCSS("background-color", "rgb(245, 244, 240)");
  await gallery.getByRole("button", { name: "Buka dialog" }).click();
  const dialog = page.getByRole("dialog");
  await expect(dialog.getByRole("heading", { name: "Tutup kasir?" })).toBeVisible();
  await dialog.getByRole("button", { name: "Mengerti" }).click();
  await expect(dialog).toBeHidden();
});

test("admin navigation uses the dark sidebar tokens", async ({ page }) => {
  await new FakeCatalogApi().install(page);
  await page.goto("/admin");
  await expect(page.locator("aside")).toHaveCSS("background-color", "rgb(28, 23, 20)"); // nav-bg #1C1714
});

test("nothing is requested from outside the app origin", async ({ page, baseURL }) => {
  const outside: string[] = [];
  page.on("request", (request) => {
    const url = request.url();
    if (!url.startsWith(baseURL as string) && !url.startsWith("data:") && !url.startsWith("blob:"))
      outside.push(url);
  });
  await page.goto("/contoh");
  await page.getByRole("button", { name: "Buka dialog" }).click();
  await page.waitForLoadState("networkidle");
  expect(outside).toEqual([]);
});

test("build: no external font URLs and fonts are self-hosted", () => {
  const client = join(BUILD, "client");
  // .br and .gz are precompressed copies of the same files; count each file once.
  const files = walk(client).filter((f) => !/\.(br|gz)$/.test(f));
  for (const file of files.filter((f) => /\.(css|js|html)$/.test(f))) {
    expect(readFileSync(file, "utf8"), file).not.toMatch(
      /fonts\.googleapis|fonts\.gstatic|cdn\.jsdelivr|unpkg\.com/,
    );
  }
  expect(files.some((f) => f.endsWith(".woff2"))).toBe(true);
});

// The admin has many routes, so the size of the whole build says nothing about what a person waits for (it grows with
// every screen). The budget is the decoded JS+CSS a first visit downloads until the screen is usable, per key route
// (decision 2026-12-11, apps/web/AGENTS.md). Measured 2026-12-11: / 661 KB, /masuk 711 KB, /admin 1008 KB,
// /admin/produk 1067 KB; each limit has about 15% headroom. Fonts are logged, not budgeted.
test.describe("initial load budget", () => {
  const KB = 1024;
  for (const [name, route, limit, signedIn] of [
    ["landing (/)", "/", 800 * KB, false],
    ["sign-in (/masuk)", "/masuk", 850 * KB, false],
    ["admin home (/admin)", "/admin", 1200 * KB, true],
    ["admin product list (/admin/produk)", "/admin/produk", 1250 * KB, true],
  ] as const) {
    test(`${name} downloads at most ${Math.round(limit / KB)} KB of JS and CSS`, async ({ page }) => {
      const api = new FakeCatalogApi();
      api.signedIn = signedIn;
      await api.install(page);
      const sizes: Promise<{ kind: "code" | "font"; bytes: number }>[] = [];
      page.on("response", (res) => {
        const path = new URL(res.url()).pathname;
        const kind = /\.(js|css)$/.test(path) ? "code" : /\.woff2?$/.test(path) ? "font" : null;
        if (kind)
          sizes.push(
            res.body().then(
              (b) => ({ kind, bytes: b.length }),
              () => ({ kind, bytes: 0 }),
            ),
          );
      });
      await page.goto(route);
      await page.waitForLoadState("networkidle");
      const got = await Promise.all([...sizes]);
      const sum = (kind: string) => got.filter((g) => g.kind === kind).reduce((a, g) => a + g.bytes, 0);
      test.info().annotations.push({
        type: "initial load",
        description: `${name}: ${sum("code")} bytes JS+CSS decoded (fonts ${sum("font")} bytes, not budgeted)`,
      });
      expect(sum("code")).toBeGreaterThan(0);
      expect(sum("code")).toBeLessThanOrEqual(limit);
    });
  }
});
