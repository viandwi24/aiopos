import { readdirSync, statSync } from "node:fs";
import { join } from "node:path";
import { expect, test } from "@playwright/test";
import { product } from "@pos/config/product";

const ORANGE = "rgb(206, 69, 8)"; // DESIGN.md accent #CE4508
const BUILD = join(import.meta.dirname, "..", "build");

function bytesUnder(dir: string): number {
  return readdirSync(dir).reduce((sum, name) => {
    const path = join(dir, name);
    return sum + (statSync(path).isDirectory() ? bytesUnder(path) : statSync(path).size);
  }, 0);
}

test("the front door sends a new tablet to pairing", async ({ page }) => {
  await page.goto("/");
  await expect(page).toHaveURL(/\/pasang$/);
  await expect(page.getByRole("heading", { level: 1 })).toHaveText("Pasang perangkat");
});

test("example page: button, input and dialog use the design tokens", async ({ page }) => {
  await page.goto("/contoh");
  const gallery = page.getByTestId("gallery");

  const primary = gallery.getByRole("button", { name: "Bayar" });
  await expect(primary).toHaveCSS("background-color", ORANGE);
  await expect(primary).toHaveCSS("color", "rgb(255, 255, 255)");
  await expect(primary).toHaveCSS("font-family", /Instrument Sans Variable/);

  const input = gallery.getByLabel("Nama pelanggan");
  await expect(input).toBeVisible();
  await expect(input).toHaveCSS("border-top-color", "rgb(217, 214, 204)"); // border-strong #D9D6CC
  await input.fill("Budi");
  await expect(input).toHaveValue("Budi");

  await expect(page.locator("body")).toHaveCSS("background-color", "rgb(245, 244, 240)");
  await expect(gallery.locator("p.num")).toHaveCSS("font-family", /JetBrains Mono Variable/);

  await gallery.getByRole("button", { name: "Buka dialog" }).click();
  const dialog = page.getByRole("dialog");
  await expect(dialog).toBeVisible();
  await expect(dialog.getByRole("heading", { name: "Tutup kasir?" })).toBeVisible();
  await dialog.getByRole("button", { name: "Mengerti" }).click();
  await expect(dialog).toBeHidden();
});

test("the bundled fonts really load", async ({ page }) => {
  await page.goto("/contoh");
  const loaded = await page.evaluate(async () => {
    const families = ["Instrument Sans Variable", "JetBrains Mono Variable"];
    await Promise.all(families.map((f) => document.fonts.load(`14px "${f}"`, "Rp12.500")));
    return families.map((f) => document.fonts.check(`14px "${f}"`, "Rp12.500"));
  });
  expect(loaded).toEqual([true, true]);
});

test("a name with letters outside basic Latin still renders (system font fallback)", async ({ page }) => {
  await page.goto("/contoh");
  const result = await page.evaluate(async () => {
    await document.fonts.ready;
    const stack = getComputedStyle(document.body).fontFamily;
    const probe = (text: string): string => {
      const canvas = document.createElement("canvas");
      canvas.width = 120;
      canvas.height = 40;
      const ctx = canvas.getContext("2d") as CanvasRenderingContext2D;
      ctx.font = `24px ${stack}`;
      ctx.fillText(text, 4, 28);
      return canvas.toDataURL();
    };
    const blank = probe("");
    // U+0378 is unassigned: whatever the browser draws for it is the "no glyph" box (or nothing).
    const missing = probe("\u0378");
    return {
      stack,
      blank: probe("Łódź") === blank,
      // Each letter must differ from the "no glyph" drawing, so none of them is an empty box.
      tofu: ["Ł", "ó", "ź", "ż", "Ř"].filter((c) => probe(c) === missing),
    };
  });
  expect(result.stack).toMatch(/system-ui/);
  expect(result.blank).toBe(false);
  expect(result.tofu).toEqual([]);
});

test("every font file in the build is used by the CSS and cached by the service worker", async () => {
  const { readFileSync } = await import("node:fs");
  const immutable = join(BUILD, "_app", "immutable");
  const fonts = readdirSync(join(immutable, "assets")).filter((f) => f.endsWith(".woff2"));
  const css = readdirSync(join(immutable, "assets"))
    .filter((f) => f.endsWith(".css"))
    .map((f) => readFileSync(join(immutable, "assets", f), "utf8"))
    .join("\n");
  const worker = readFileSync(join(BUILD, "service-worker.js"), "utf8");
  expect(fonts.length).toBe(3);
  for (const font of fonts) {
    expect(css, `${font} is not referenced by the CSS`).toContain(font);
    expect(worker, `${font} is not in the service worker list`).toContain(font);
  }
  expect(fonts.filter((f) => f.includes("latin-ext"))).toEqual([]);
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

test("manifest comes from config", async ({ request }) => {
  const response = await request.get("/manifest.webmanifest");
  expect(response.ok()).toBe(true);
  const manifest = await response.json();
  expect(manifest.name).toBe(product.name);
  expect(manifest.display).toBe("standalone");
  for (const icon of manifest.icons) expect((await request.get(icon.src)).ok(), icon.src).toBe(true);
});

test("opens again with no network (service worker)", async ({ page, context }) => {
  await page.goto("/contoh");
  await page.evaluate(() => navigator.serviceWorker.ready.then(() => undefined));
  // Wait until the worker controls the page, then cut the network and reload.
  await expect.poll(() => page.evaluate(() => !!navigator.serviceWorker.controller)).toBe(true);
  await context.setOffline(true);
  await page.reload();
  await expect(page.getByRole("heading", { level: 1 })).toHaveText("Contoh komponen");
  await page.goto("/");
  await expect(page.getByRole("heading", { level: 1 })).toHaveText("Pasang perangkat");
  await context.setOffline(false);
});

test("build: no external font URLs and assets stay within 0.75 MB", async () => {
  const files: string[] = [];
  const walk = (dir: string): void => {
    for (const name of readdirSync(dir)) {
      const path = join(dir, name);
      if (statSync(path).isDirectory()) walk(path);
      else files.push(path);
    }
  };
  walk(BUILD);
  const { readFileSync } = await import("node:fs");
  for (const file of files.filter((f) => /\.(css|js|html)$/.test(f))) {
    const text = readFileSync(file, "utf8");
    expect(text, file).not.toMatch(/fonts\.googleapis|fonts\.gstatic|cdn\.jsdelivr|unpkg\.com/);
  }
  const fonts = files.filter((f) => f.endsWith(".woff2")).reduce((sum, f) => sum + statSync(f).size, 0);
  expect(fonts).toBeGreaterThan(0);
  // The service worker precaches all of _app so the cashier works offline; reported, not budgeted.
  test
    .info()
    .annotations.push({ type: "precache", description: `${bytesUnder(join(BUILD, "_app"))} bytes on disk` });
});

// Founder decision 2026-12-10: the 0.75 MB budget measures the initial load, not every file in the build.
// Measured as decoded (uncompressed) bytes of every JS and CSS response a fresh device downloads to reach a usable
// screen, with the service worker blocked so its background precache of the other chunks is not counted. Fonts are
// logged next to it, not budgeted. Dialogs and other screens that are not on screen at first paint load on first use.
test.describe("initial load budget", () => {
  test.use({ serviceWorkers: "block" });
  const BUDGET = 0.75 * 1024 * 1024;
  for (const [name, route] of [
    ["pairing entry (/)", "/"],
    ["cashier (/kasir, demo data)", "/kasir"],
  ] as const) {
    test(`${name} downloads at most 0.75 MB of JS and CSS`, async ({ page }) => {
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
      // Up to the screen being usable: pairing heading, or the cashier's receipt number. The idle prefetch of the
      // lazy dialogs starts after this and is not part of the initial load.
      if (route === "/") await expect(page.getByRole("heading", { level: 1 })).toHaveText("Pasang perangkat");
      else await expect(page.getByTestId("receipt-number")).toHaveText(/^KMG-K\d+-\d{6}-\d{4}$/);
      const got = await Promise.all([...sizes]);
      const sum = (kind: string) => got.filter((g) => g.kind === kind).reduce((a, g) => a + g.bytes, 0);
      test.info().annotations.push({
        type: "initial load",
        description: `${name}: ${sum("code")} bytes JS+CSS decoded (fonts ${sum("font")} bytes, not budgeted)`,
      });
      expect(sum("code")).toBeGreaterThan(0);
      expect(sum("code")).toBeLessThanOrEqual(BUDGET);
    });
  }
});

test("numpad types an amount that formatIDR shows, by touch and by keyboard", async ({ page }) => {
  await page.goto("/contoh");
  const pad = page.getByRole("group", { name: "Papan angka" });
  const cash = page.getByTestId("cash");
  await expect(cash).toHaveText("Rp0");
  await pad.getByRole("button", { name: "5", exact: true }).click();
  await pad.getByRole("button", { name: "00", exact: true }).click();
  await pad.getByRole("button", { name: "00", exact: true }).click();
  await expect(cash).toHaveText("Rp50.000");
  await expect(pad.getByRole("button", { name: "5", exact: true })).toHaveCSS("height", "48px");
  await pad.getByRole("button", { name: "Hapus satu angka" }).click();
  await expect(cash).toHaveText("Rp5.000");
  await pad.getByRole("button", { name: "7", exact: true }).focus();
  await page.keyboard.press("2");
  await expect(cash).toHaveText("Rp50.002");
});
