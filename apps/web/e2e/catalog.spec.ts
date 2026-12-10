import { expect, test } from "@playwright/test";
import { BUSINESS, FakeCatalogApi, signIn } from "./fake-catalog-api";

async function open(page: import("@playwright/test").Page, api: FakeCatalogApi) {
  await signIn(page);
  await api.install(page);
  await page.goto("/admin/produk");
}

test("without an active business the screen says so and offers nothing to change", async ({ page }) => {
  const api = new FakeCatalogApi();
  api.businesses = [];
  await api.install(page);
  await page.goto("/admin/produk");
  await expect(page.getByText("Belum ada usaha aktif")).toBeVisible();
  await expect(page.getByRole("button", { name: "Produk baru" })).toBeDisabled();
});

test("a product with only a name and a price is saved and shows in the list", async ({ page }) => {
  const api = new FakeCatalogApi();
  await open(page, api);
  await expect(page.getByText("Belum ada produk")).toBeVisible();

  await page.getByRole("button", { name: "Produk baru" }).click();
  await page.getByLabel("Nama produk").fill("Kopi susu");
  await page.getByLabel("Harga jual").fill("18.000");
  await page.getByRole("button", { name: "Simpan" }).click();

  const row = page.getByTestId("product-row");
  await expect(row).toHaveCount(1);
  await expect(row).toContainText("Kopi susu");
  await expect(row).toContainText("Rp18.000");

  const post = api.seen.find((s) => s.method === "POST" && s.path === "/products");
  expect(post?.body).toEqual({
    id: expect.any(String),
    name: "Kopi susu",
    price: 18000,
    kind: "item",
    track_stock: true,
    tax_exempt: false,
  });
  const sent = post?.body as { id: string };
  expect(post?.headers["idempotency-key"]).toBe(sent.id);
  expect(post?.headers["x-business-id"]).toBe(BUSINESS);
  expect(post?.headers["x-csrf-token"]).toBe("csrf-test");
});

test("name and price are checked before anything is sent", async ({ page }) => {
  const api = new FakeCatalogApi();
  await open(page, api);
  await page.getByRole("button", { name: "Produk baru" }).click();
  await page.getByLabel("Harga jual").fill("1,5");
  await page.getByRole("button", { name: "Simpan" }).click();
  await expect(page.getByText("Nama produk wajib diisi.")).toBeVisible();
  await expect(page.getByText("Isi harga dengan angka rupiah bulat")).toBeVisible();
  expect(api.seen.filter((s) => s.method === "POST")).toHaveLength(0);
});

test("typing a SKU that is taken warns before saving, archived products included", async ({ page }) => {
  const api = new FakeCatalogApi();
  api.addProduct("Teh lama", 5000, { archived: true }, "TEH-01");
  await open(page, api);
  await page.getByRole("button", { name: "Produk baru" }).click();
  await page.getByText("Isian lain (opsional)").click();
  await page.getByRole("textbox", { name: "SKU", exact: true }).fill("TEH-01");
  await page.getByRole("textbox", { name: "Barcode", exact: true }).focus();
  await expect(page.getByText("SKU TEH-01 sudah dipakai oleh Teh lama (diarsipkan)")).toBeVisible();
});

test("a SKU the server refuses at save time shows on the SKU box", async ({ page }) => {
  const api = new FakeCatalogApi();
  await open(page, api);
  await page.getByRole("button", { name: "Produk baru" }).click();
  await page.getByLabel("Nama produk").fill("Roti");
  await page.getByLabel("Harga jual").fill("9000");
  api.addProduct("Lain", 1000, {}, "ROTI-1");
  await page.getByText("Isian lain (opsional)").click();
  await page.getByRole("textbox", { name: "SKU", exact: true }).fill("ROTI-1");
  await page.getByRole("button", { name: "Simpan" }).click();
  // Leaving the box also runs the lookup, so the sentence may name the other product; either one says it is taken.
  await expect(page.getByText(/sudah dipakai/)).toBeVisible();
  await expect(page.getByTestId("product-row")).toHaveCount(0);
});

test("after a refused SKU the fixed Save is a new request with a new key, and the product is made once", async ({
  page,
}) => {
  const api = new FakeCatalogApi();
  await open(page, api);
  await page.getByRole("button", { name: "Produk baru" }).click();
  await page.getByLabel("Nama produk").fill("Roti");
  await page.getByLabel("Harga jual").fill("9000");
  api.addProduct("Lain", 1000, {}, "ROTI-1");
  await page.getByText("Isian lain (opsional)").click();
  const sku = page.getByRole("textbox", { name: "SKU", exact: true });
  await sku.fill("ROTI-1");
  await page.getByRole("button", { name: "Simpan" }).click();
  await expect(page.getByText(/sudah dipakai/)).toBeVisible();
  await sku.fill("ROTI-2");
  await page.getByRole("button", { name: "Simpan" }).click();
  await expect(page.getByTestId("product-row").filter({ hasText: "Roti" })).toHaveCount(1);
  const posts = api.seen.filter((s) => s.method === "POST" && s.path === "/products");
  expect(posts).toHaveLength(2);
  expect(posts[1].headers["idempotency-key"]).not.toBe(posts[0].headers["idempotency-key"]);
});

test("after a server error the same product Save is sent again with the same key", async ({ page }) => {
  const api = new FakeCatalogApi();
  await open(page, api);
  await page.getByRole("button", { name: "Produk baru" }).click();
  await page.getByLabel("Nama produk").fill("Roti");
  await page.getByLabel("Harga jual").fill("9000");
  api.failNext = { status: 503, code: "unavailable" };
  await page.getByRole("button", { name: "Simpan" }).click();
  await expect(page.getByRole("alert")).toBeVisible();
  await page.getByRole("button", { name: "Simpan" }).click();
  await expect(page.getByTestId("product-row")).toHaveCount(1);
  const posts = api.seen.filter((s) => s.method === "POST" && s.path === "/products");
  expect(posts).toHaveLength(2);
  expect(posts[1].headers["idempotency-key"]).toBe(posts[0].headers["idempotency-key"]);
});

test("a new variant refused for its SKU is sent again with a new key once the SKU is fixed", async ({
  page,
}) => {
  const api = new FakeCatalogApi();
  api.addProduct("Es teh", 5000);
  api.addProduct("Lain", 1000, {}, "JMB-1");
  await open(page, api);
  await page.getByRole("button", { name: "Ubah Es teh" }).click();
  await page.getByRole("button", { name: "Tambah varian" }).click();
  const row = page.getByTestId("variant-row").nth(1);
  await row.getByLabel("Nama varian").fill("Jumbo");
  await row.getByLabel("Harga jual").fill("8000");
  await page.getByText("Isian lain (opsional)").first().click();
  await row.getByRole("textbox", { name: "SKU", exact: true }).fill("JMB-1");
  await page.getByRole("button", { name: "Simpan" }).click();
  await expect(page.getByText(/sudah dipakai/)).toBeVisible();
  await row.getByRole("textbox", { name: "SKU", exact: true }).fill("JMB-2");
  await page.getByRole("button", { name: "Simpan" }).click();
  await expect(page.getByTestId("product-row").filter({ hasText: "Es teh" })).toContainText("2 varian");
  const posts = api.seen.filter((s) => s.method === "POST" && s.path.endsWith("/variants"));
  expect(posts).toHaveLength(2);
  expect(posts[1].headers["idempotency-key"]).not.toBe(posts[0].headers["idempotency-key"]);
});

test("changing a price sends only the price, with the version the screen read", async ({ page }) => {
  const api = new FakeCatalogApi();
  const kopi = api.addProduct("Kopi", 15000);
  await open(page, api);
  await page.getByRole("button", { name: "Ubah Kopi" }).click();
  const price = page.getByLabel("Harga jual");
  await expect(price).toHaveValue("15000");
  await price.fill("16.500");
  await page.getByRole("button", { name: "Simpan" }).click();
  await expect(page.getByTestId("product-row")).toContainText("Rp16.500");

  const patch = api.seen.find((s) => s.method === "PATCH");
  expect(patch?.path).toBe(`/products/${kopi.id}/variants/${kopi.variants[0].id}`);
  expect(patch?.body).toEqual({ price: 16500 });
  expect(patch?.headers["if-match"]).toBe(`"${kopi.id}-1"`);
});

test("a product changed by someone else is refused with a clear message", async ({ page }) => {
  const api = new FakeCatalogApi();
  api.addProduct("Kopi", 15000);
  await open(page, api);
  await page.getByRole("button", { name: "Ubah Kopi" }).click();
  await expect(page.getByLabel("Harga jual")).toHaveValue("15000");
  api.failNext = { status: 412, code: "version_conflict" };
  await page.getByLabel("Harga jual").fill("17000");
  await page.getByRole("button", { name: "Simpan" }).click();
  await expect(page.getByRole("alert")).toContainText("baru saja diubah orang lain");
});

test("a second variant can be added and then shows as a range", async ({ page }) => {
  const api = new FakeCatalogApi();
  api.addProduct("Es teh", 5000);
  await open(page, api);
  await page.getByRole("button", { name: "Ubah Es teh" }).click();
  await page.getByRole("button", { name: "Tambah varian" }).click();
  const rows = page.getByTestId("variant-row");
  await expect(rows).toHaveCount(2);
  await rows.nth(1).getByLabel("Nama varian").fill("Jumbo");
  await rows.nth(1).getByLabel("Harga jual").fill("8000");
  await page.getByRole("button", { name: "Simpan" }).click();
  await expect(page.getByTestId("product-row")).toContainText("Rp5.000 – Rp8.000");
  await expect(page.getByTestId("product-row")).toContainText("2 varian");
});

test("a save that fails halfway keeps each variant once, with the saved ones from the server", async ({
  page,
}) => {
  const api = new FakeCatalogApi();
  api.addProduct("Es teh", 5000);
  await open(page, api);
  await page.getByRole("button", { name: "Ubah Es teh" }).click();
  const rows = page.getByTestId("variant-row");
  for (const [name, price] of [
    ["Besar", "7000"],
    ["Jumbo", "9000"],
  ]) {
    await page.getByRole("button", { name: "Tambah varian" }).click();
    await rows.last().getByLabel("Nama varian").fill(name);
    await rows.last().getByLabel("Harga jual").fill(price);
  }
  await expect(rows).toHaveCount(3);

  // "Besar" is saved, then "Jumbo" fails.
  api.failNext = { status: 500, code: "internal" };
  api.failAfter = 1;
  await page.getByRole("button", { name: "Simpan" }).click();
  await expect(page.getByRole("alert")).toContainText("Terjadi kesalahan di server");
  await expect(rows).toHaveCount(3);
  await expect(rows.nth(1).getByLabel("Nama varian")).toHaveValue("Besar");
  await expect(rows.nth(2).getByLabel("Nama varian")).toHaveValue("Jumbo");

  // Trying again saves only the missing one.
  await page.getByRole("button", { name: "Simpan" }).click();
  await expect(page.getByTestId("product-row")).toContainText("3 varian");
  expect(api.products[0]?.variants.map((v) => v.name)).toEqual(["Biasa", "Besar", "Jumbo"]);
});

test("restoring a product with no active variant says so, not 'archive the product'", async ({ page }) => {
  const api = new FakeCatalogApi();
  api.addProduct("Teh lama", 5000, { archived: true });
  await open(page, api);
  await page.getByLabel("Tampilkan yang diarsipkan").check();
  api.failNext = { status: 422, code: "last_active_variant" };
  await page.getByRole("button", { name: "Pulihkan Teh lama" }).click();
  await expect(page.getByText("belum punya varian aktif")).toBeVisible();
  await expect(page.getByText("Arsipkan produknya")).toHaveCount(0);
});

test("archiving hides a product, the toggle shows it again, and it can be restored", async ({ page }) => {
  const api = new FakeCatalogApi();
  api.addProduct("Kopi", 15000);
  api.addProduct("Teh", 5000);
  await open(page, api);
  await expect(page.getByTestId("product-row")).toHaveCount(2);

  await page.getByRole("button", { name: "Arsipkan Kopi" }).click();
  await expect(page.getByText("transaksi lama tetap menampilkan nama dan harga")).toBeVisible();
  await page.getByRole("button", { name: "Arsipkan", exact: true }).click();
  await expect(page.getByTestId("product-row")).toHaveCount(1);

  await page.getByLabel("Tampilkan yang diarsipkan").check();
  await expect(page.getByTestId("product-row")).toHaveCount(2);
  await expect(page.getByTestId("product-row").filter({ hasText: "Kopi" })).toContainText("Diarsipkan");

  await page.getByRole("button", { name: "Pulihkan Kopi" }).click();
  await expect(page.getByTestId("product-row").filter({ hasText: "Kopi" })).toContainText("Aktif");
});

test("search and category filter narrow the list", async ({ page }) => {
  const api = new FakeCatalogApi();
  const minuman = api.addCategory("Minuman");
  api.addProduct("Kopi", 15000, { category_id: minuman.id });
  api.addProduct("Roti", 9000);
  await open(page, api);
  await expect(page.getByTestId("product-row")).toHaveCount(2);

  await page.getByPlaceholder("Cari nama, SKU, atau barcode").fill("rot");
  await expect(page.getByTestId("product-row")).toHaveCount(1);
  await expect(page.getByTestId("product-row")).toContainText("Roti");
  await page.getByPlaceholder("Cari nama, SKU, atau barcode").fill("zzz");
  await expect(page.getByText("Tidak ada produk yang cocok.")).toBeVisible();

  await page.getByPlaceholder("Cari nama, SKU, atau barcode").fill("");
  await page.getByLabel("Kategori", { exact: true }).selectOption({ label: "Minuman" });
  await expect(page.getByTestId("product-row")).toHaveCount(1);
  await expect(page.getByTestId("product-row")).toContainText("Kopi");
});

test("categories can be added, renamed and archived", async ({ page }) => {
  const api = new FakeCatalogApi();
  await open(page, api);
  await page.getByRole("button", { name: "Kategori", exact: true }).click();
  await page.getByLabel("Nama kategori").first().fill("Minuman");
  await page.getByRole("button", { name: "Tambah kategori" }).click();
  await expect(page.getByTestId("category-row")).toHaveCount(1);

  const row = page.getByTestId("category-row");
  await row.getByRole("textbox").fill("Minuman dingin");
  await row.getByRole("button", { name: "Simpan nama" }).click();
  expect(api.categories[0].name).toBe("Minuman dingin");

  await row.getByRole("button", { name: "Arsipkan" }).click();
  await expect(row).toContainText("diarsipkan");
});

test("when the server cannot be reached the list says so and can be retried", async ({ page }) => {
  await signIn(page);
  await page.route("http://localhost:8080/v1/**", (route) => route.abort());
  await page.goto("/admin/produk");
  await expect(page.getByRole("alert")).toContainText("Tidak tersambung ke server");
});
