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

test("build: no external font URLs and client assets stay within 0.7 MB", () => {
  const client = join(BUILD, "client");
  // .br and .gz are precompressed copies of the same files; count each file once.
  const files = walk(client).filter((f) => !/\.(br|gz)$/.test(f));
  for (const file of files.filter((f) => /\.(css|js|html)$/.test(f))) {
    expect(readFileSync(file, "utf8"), file).not.toMatch(
      /fonts\.googleapis|fonts\.gstatic|cdn\.jsdelivr|unpkg\.com/,
    );
  }
  const total = files.reduce((sum, f) => sum + statSync(f).size, 0);
  expect(files.some((f) => f.endsWith(".woff2"))).toBe(true);
  expect(total).toBeLessThanOrEqual(0.7 * 1024 * 1024);
});
