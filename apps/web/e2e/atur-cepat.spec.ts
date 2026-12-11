// CORE-37 quick setup, end to end through the apply step (ONB-3 screen, ONB-5 executor) on the in-memory fake.
import { expect, type Page, test } from "@playwright/test";
import { FakeSetupApi } from "./fake-setup-api";

async function open(page: Page, api: FakeSetupApi, preset = "fnb") {
  // The business has the cashier look of a food shop, so choosing a food kind asks no question about the preset.
  api.preset = preset;
  await api.install(page);
  await page.goto("/admin/atur-cepat");
  await expect(page.getByTestId("setup-step")).toBeVisible();
}

async function chooseType(page: Page, name: RegExp) {
  await page.getByRole("radio", { name }).check({ force: true });
}

async function next(page: Page, times: number) {
  for (let i = 0; i < times; i++) {
    await page.getByRole("button", { name: "Lanjut" }).click();
    await expect(page.getByTestId("setup-step")).toBeVisible();
  }
}

async function apply(page: Page) {
  await expect(page.getByTestId("setup-summary")).toBeVisible();
  await page.getByRole("button", { name: "Terapkan" }).click();
}

test.describe("atur cepat", () => {
  test("fast path: type, six taps, defaults enable no module", async ({ page }) => {
    const api = new FakeSetupApi();
    await open(page, api);
    await chooseType(page, /Jajanan/);
    await next(page, 6);
    await apply(page);
    await expect(page.getByTestId("setup-done")).toBeVisible();
    expect(api.enabledOrder).toEqual([]);
    expect(api.writes.some((w) => w.includes("/modules/"))).toBe(false);
    expect(api.tables).toEqual([]);
  });

  test("CORE-38 the payment step links to Pembayaran digital, where QRIS is turned on", async ({ page }) => {
    const api = new FakeSetupApi();
    await open(page, api);
    await chooseType(page, /Kafe/);
    await next(page, 3); // type, scale, selling -> payments
    await expect(page.getByTestId("setup-qris-link")).toHaveAttribute("href", "/admin/pembayaran/digital");
  });

  test("cafe with dine-in and QR: tables 1..10, Meja enabled before Pesan QR", async ({ page }) => {
    const api = new FakeSetupApi();
    await open(page, api);
    await chooseType(page, /Kafe/);
    await next(page, 5); // type, scale, selling, payments, staff -> modules
    const tablesCard = page.locator("[data-module='fnb.tables']");
    await expect(tablesCard.getByRole("radio", { name: "Ya, nyalakan" })).toBeChecked();
    await expect(tablesCard.getByLabel("Jumlah meja")).toHaveValue("10");
    await page
      .locator("[data-module='fnb.qr_order']")
      .getByRole("radio", { name: "Ya, nyalakan" })
      .check({ force: true });
    await next(page, 1);
    await apply(page);
    await expect(page.getByTestId("setup-done")).toBeVisible();
    expect(api.tables).toEqual(Array.from({ length: 10 }, (_, i) => `Meja ${i + 1}`));
    expect(api.enabledOrder.indexOf("fnb.tables")).toBeLessThan(api.enabledOrder.indexOf("fnb.qr_order"));
  });

  test("Pesan QR alone pulls Meja along in the summary", async ({ page }) => {
    const api = new FakeSetupApi();
    await open(page, api);
    await chooseType(page, /Kafe/);
    await next(page, 5);
    await page
      .locator("[data-module='fnb.tables']")
      .getByRole("radio", { name: "Nanti saja" })
      .check({ force: true });
    await page
      .locator("[data-module='fnb.qr_order']")
      .getByRole("radio", { name: "Ya, nyalakan" })
      .check({ force: true });
    await next(page, 1);
    await expect(page.getByTestId("summary-row").filter({ hasText: "Nyalakan Meja" })).toContainText(
      "ikut dinyalakan",
    );
  });

  test("running again is safe: no duplicate tables or categories, no disabling", async ({ page }) => {
    const api = new FakeSetupApi();
    await open(page, api);
    await chooseType(page, /Kafe/);
    await next(page, 6);
    await apply(page);
    await expect(page.getByTestId("setup-done")).toBeVisible();
    const first = { tables: [...api.tables], categories: api.categories.map((c) => c.name) };
    await page.goto("/admin/atur-cepat");
    await expect(page.getByTestId("setup-step")).toBeVisible();
    await chooseType(page, /Kafe/);
    await next(page, 5);
    await expect(page.locator("[data-module='fnb.tables']")).toContainText("Sudah aktif");
    await expect(page.locator("[data-module='fnb.tables']").getByRole("radio")).toHaveCount(0);
    await next(page, 1);
    await apply(page);
    await expect(page.getByTestId("setup-done")).toBeVisible();
    expect(api.tables).toEqual(first.tables);
    expect(api.categories.map((c) => c.name)).toEqual(first.categories);
    expect(api.writes.some((w) => w.includes("/disable"))).toBe(false);
  });

  test("a failed item shows Coba lagi and retries only that item", async ({ page }) => {
    const api = new FakeSetupApi();
    api.refuseOnce.set("/modules/fnb.tables/enable", { status: 409, code: "module_payment_required" });
    await open(page, api);
    await chooseType(page, /Kafe/);
    await next(page, 5);
    await next(page, 1);
    await apply(page);
    await expect(page.getByRole("button", { name: "Coba lagi" })).toBeVisible();
    const before = api.writes.length;
    await page.getByRole("button", { name: "Coba lagi" }).click();
    await expect(page.getByTestId("setup-done")).toBeVisible();
    const retried = api.writes.slice(before);
    expect(
      retried.every((w) => w.includes("/modules/") || w.includes("/fnb/tables") || w.includes("/onboarding")),
    ).toBe(true);
    expect(api.enabledOrder).toContain("fnb.tables");
  });

  test("a taken shop address is shown on its row and can be edited and retried", async ({ page }) => {
    const api = new FakeSetupApi();
    api.refuseOnce.set("/storefront/settings", { status: 409, code: "slug_taken" });
    await open(page, api, "retail");
    await chooseType(page, /Jualan online/);
    await next(page, 5);
    await page
      .locator("[data-module='sales.storefront']")
      .getByRole("radio", { name: "Ya, nyalakan" })
      .check({ force: true });
    await next(page, 1);
    await apply(page);
    const retry = page.getByTestId("slug-retry");
    await expect(retry).toBeVisible();
    await retry.getByRole("textbox").fill("toko-saya-baru");
    await retry.getByRole("button").click();
    await expect(page.getByTestId("setup-done")).toBeVisible();
    expect(api.storefront.slug).toBe("toko-saya-baru");
    expect(api.storefront.store_name).toBe("Toko"); // the rest of the object was kept
  });

  test("closing the tab and coming back resumes at the saved step", async ({ page }) => {
    const api = new FakeSetupApi();
    await open(page, api);
    await chooseType(page, /Kafe/);
    await next(page, 3); // now at payments
    await expect.poll(() => api.onboarding.step).toBe("payments");
    await page.goto("/admin/atur-cepat");
    await expect(page.getByTestId("setup-step")).toHaveAttribute("data-step", "payments");
    expect(JSON.stringify(api.onboarding.answers)).not.toMatch(/pin/i);
  });

  test("an owner without settings.manage is not offered the wizard", async ({ page }) => {
    const api = new FakeSetupApi();
    api.refuseOnce.set("/onboarding", { status: 403, code: "forbidden" });
    await open403(page, api);
    await expect(page.getByRole("button", { name: "Terapkan" })).toHaveCount(0);
    await expect(page.getByRole("alert")).toBeVisible();
  });
});

async function open403(page: Page, api: FakeSetupApi) {
  await api.install(page);
  await page.goto("/admin/atur-cepat");
}
