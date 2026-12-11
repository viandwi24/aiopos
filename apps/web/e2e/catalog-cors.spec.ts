// The catalog screen against an API on another origin with the real CORS rules, as on staging (#106). The other specs
// use `page.route`, where the browser does not check CORS; here it does.
import { expect, test } from "@playwright/test";
import { type CorsApi, serveCors } from "./cors-server";
import { FakeCatalogApi, signIn } from "./fake-catalog-api";

test.describe.configure({ mode: "serial" });

let api: FakeCatalogApi;
let server: CorsApi;

test.beforeEach(async ({ page }) => {
  api = new FakeCatalogApi();
  server = await serveCors(api);
  await signIn(page);
});

test.afterEach(async () => {
  await server.close();
});

test("the steps of #106: a new product, then a second variant, are saved through a cross-origin API", async ({
  page,
}) => {
  await page.goto("/admin/produk");
  await page.getByRole("button", { name: "Produk baru" }).first().click();
  await page.getByLabel("Nama produk").fill("Kopi susu");
  await page.getByLabel("Harga jual").fill("18.000");
  await page.getByRole("button", { name: "Simpan" }).click();
  await expect(page.getByTestId("product-row")).toContainText("Kopi susu");

  await page.getByRole("button", { name: "Ubah Kopi susu" }).click();
  await page.getByRole("button", { name: "Tambah varian" }).click();
  const rows = page.getByTestId("variant-row");
  await rows.nth(1).getByLabel("Nama varian").fill("Besar");
  await rows.nth(1).getByLabel("Harga jual").fill("22000");
  await page.getByRole("button", { name: "Simpan" }).click();

  await expect(page.getByTestId("product-row")).toContainText("2 varian");
  expect(api.products[0]?.variants.map((v) => v.name)).toEqual(["Biasa", "Besar"]);
  // Every header the app sends is on the real server's list.
  expect(server.refused).toEqual([]);
});

test("a variant added while the product is still loading is kept and saved", async ({ page }) => {
  api.addProduct("Es teh", 5000);
  api.readDelayMs = 1500;
  await page.goto("/admin/produk");
  await page.getByRole("button", { name: "Ubah Es teh" }).click();
  // Staging is slower than a local API: the person taps before the product has been read.
  await page.getByRole("button", { name: "Tambah varian" }).click();
  const rows = page.getByTestId("variant-row");
  await rows.nth(1).getByLabel("Nama varian").fill("Jumbo");
  await rows.nth(1).getByLabel("Harga jual").fill("8000");
  await page.getByRole("button", { name: "Simpan" }).click();

  await expect(page.getByTestId("product-row")).toContainText("2 varian");
  expect(api.products[0]?.variants.map((v) => v.name)).toEqual(["Biasa", "Jumbo"]);
});

test("a save that never reaches the server says so and keeps what was typed", async ({ page }) => {
  api.addProduct("Es teh", 5000);
  await page.goto("/admin/produk");
  await page.getByRole("button", { name: "Ubah Es teh" }).click();
  await page.getByRole("button", { name: "Tambah varian" }).click();
  const rows = page.getByTestId("variant-row");
  await rows.nth(1).getByLabel("Nama varian").fill("Jumbo");
  await rows.nth(1).getByLabel("Harga jual").fill("8000");
  server.down = true; // a retry by the browser must not get through either
  await page.getByRole("button", { name: "Simpan" }).click();

  await expect(page.getByRole("alert")).toContainText("Tidak tersambung ke server");
  await expect(rows).toHaveCount(2);
  await expect(rows.nth(1).getByLabel("Harga jual")).toHaveValue("8000");
  expect(api.products[0]?.variants).toHaveLength(1);
});
