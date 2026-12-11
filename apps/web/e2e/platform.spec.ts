import { expect, test } from "@playwright/test";
import { BUSINESS, BUSINESS_2, OUTLET, OUTLET_2 } from "./fake-catalog-api";
import { FakePlatformApi, TALLY } from "./fake-platform-api";
import { chooseBusiness } from "./shell";

async function open(page: import("@playwright/test").Page, api: FakePlatformApi, path = "/admin") {
  await api.install(page);
  await page.goto(path);
}

function twoHours(api: FakePlatformApi, outlet = OUTLET) {
  api.sales.set(outlet, {
    order_count: 3,
    revenue: 90_000,
    hours: [
      { hour: 9, order_count: 2, revenue: 70_000 },
      { hour: 11, order_count: 1, revenue: 20_000 },
    ],
  });
}

test("with no module on, the home page says so and asks for no sales", async ({ page }) => {
  const api = new FakePlatformApi();
  await open(page, api);
  await expect(page.getByTestId("home-no-cards")).toBeVisible();
  await expect(page.getByRole("link", { name: "Buka halaman Modul" })).toBeVisible();
  await expect(page.getByTestId("tally-card")).toHaveCount(0);
  expect(api.seen.some((s) => s.path.startsWith("/insights/"))).toBe(false);
});

test("the daily-sales card shows today's orders and gross revenue, per hour, with the gross note", async ({
  page,
}) => {
  const api = new FakePlatformApi();
  api.turnOn();
  twoHours(api);
  await open(page, api);

  const card = page.getByTestId("tally-card");
  await expect(card).toContainText("Penjualan hari ini");
  await expect(card).toContainText("Rabu, 9 Desember 2026");
  await expect(page.getByTestId("tally-orders")).toHaveText("3");
  await expect(page.getByTestId("tally-revenue")).toHaveText("Rp90.000");
  await expect(page.getByTestId("tally-gross-note")).toHaveText("Omzet kotor, belum dikurangi void/refund.");
  await expect(page.getByTestId("tally-since")).toHaveText("Dihitung sejak modul aktif 8 Desember 2026.");
  // 09, 10 (quiet) and 11: a quiet hour between two busy ones stays in the timeline.
  await expect(page.getByTestId("tally-hour")).toHaveCount(3);
  await expect(page.getByTestId("tally-hours")).toContainText("09.00–10.00: 2 transaksi, Rp70.000");
  await expect(page.getByTestId("tally-hours")).toContainText("10.00–11.00: 0 transaksi, Rp0");
  await expect(page.getByTestId("home-no-cards")).toHaveCount(0);

  // The first read is for all outlets: no outlet_id.
  const read = api.seen.find((s) => s.path === "/insights/daily-tally");
  expect(read?.headers["x-business-id"]).toBe(BUSINESS);
  expect(api.tallyQueries[0]).toBe("");
});

test("a day without sales says so instead of showing an empty chart", async ({ page }) => {
  const api = new FakePlatformApi();
  api.turnOn();
  await open(page, api);
  await expect(page.getByTestId("tally-orders")).toHaveText("0");
  await expect(page.getByTestId("tally-empty")).toHaveText("Belum ada penjualan hari ini.");
  await expect(page.getByTestId("tally-hours")).toHaveCount(0);
});

test("with two outlets the card starts with all of them and a select picks one", async ({ page }) => {
  const api = new FakePlatformApi();
  api.turnOn();
  api.outlets = [
    { id: OUTLET, name: "Kemang", code: "KMG" },
    { id: OUTLET_2, name: "Senopati", code: "SNP" },
  ];
  twoHours(api);
  api.sales.set(OUTLET_2, {
    order_count: 1,
    revenue: 15_000,
    hours: [{ hour: 14, order_count: 1, revenue: 15_000 }],
  });
  await open(page, api);
  // All outlets together to begin with: 3 + 1 orders.
  await expect(page.getByTestId("tally-orders")).toHaveText("4");
  await expect(page.getByTestId("tally-revenue")).toHaveText("Rp105.000");

  await page.getByTestId("tally-outlet").selectOption(OUTLET);
  await expect(page.getByTestId("tally-orders")).toHaveText("3");

  await page.getByTestId("tally-outlet").selectOption(OUTLET_2);
  await expect(page.getByTestId("tally-orders")).toHaveText("1");
  await expect(page.getByTestId("tally-revenue")).toHaveText("Rp15.000");
  expect(api.tallyQueries.length).toBeGreaterThanOrEqual(3);
  expect(api.tallyQueries.at(-1)).toContain(`outlet_id=${OUTLET_2}`);
});

test("a failed read shows a sentence and a retry that works", async ({ page }) => {
  const api = new FakePlatformApi();
  api.turnOn();
  twoHours(api);
  api.tallyFailNext = 500;
  await open(page, api);
  await expect(page.getByTestId("tally-card").getByRole("alert")).toContainText(
    "Penjualan belum bisa dimuat",
  );
  await page.getByTestId("tally-card").getByRole("button", { name: "Coba lagi" }).click();
  await expect(page.getByTestId("tally-orders")).toHaveText("3");
});

test("switching on from the Modul page makes the card appear on the home page", async ({ page }) => {
  const api = new FakePlatformApi();
  twoHours(api);
  await open(page, api, "/admin/modul");

  const row = page.getByTestId("module-row");
  await expect(row).toContainText("Penjualan harian per jam");
  await expect(row.getByTestId("module-state")).toHaveText("Mati");
  await row.getByRole("button", { name: "Nyalakan" }).click();
  await expect(row.getByTestId("module-state")).toHaveText("Nyala");
  await expect(page.getByText("Modul dinyalakan.")).toBeVisible();

  const post = api.seen.find((s) => s.method === "POST");
  expect(post?.path).toBe(`/modules/${TALLY}/enable`);
  expect(post?.headers["x-csrf-token"]).toBe("csrf-test");
  expect(post?.headers["x-business-id"]).toBe(BUSINESS);
  expect(post?.headers["idempotency-key"]).toBeTruthy();

  // To the home page without a reload: the card follows the switch.
  await page.getByRole("link", { name: "Ringkasan" }).click();
  await expect(page.getByTestId("tally-orders")).toHaveText("3");
});

test("switching off removes the card, and switching on again brings it back", async ({ page }) => {
  const api = new FakePlatformApi();
  api.turnOn();
  twoHours(api);
  await open(page, api, "/admin/modul");
  const row = page.getByTestId("module-row");
  await expect(row.getByTestId("module-state")).toHaveText("Nyala");
  await row.getByRole("button", { name: "Matikan" }).click();
  await expect(row.getByTestId("module-state")).toHaveText("Mati");

  await page.getByRole("link", { name: "Ringkasan" }).click();
  await expect(page.getByTestId("home-no-cards")).toBeVisible();
  await expect(page.getByTestId("tally-card")).toHaveCount(0);

  // Back on again: the card is there with its numbers.
  await page.getByRole("link", { name: "Modul", exact: true }).click();
  await row.getByRole("button", { name: "Nyalakan" }).click();
  await page.getByRole("link", { name: "Ringkasan" }).click();
  await expect(page.getByTestId("tally-revenue")).toHaveText("Rp90.000");
});

test("a trial says when it ends", async ({ page }) => {
  const api = new FakePlatformApi();
  api.turnOn(TALLY, BUSINESS, { status: "trial", trial_ends_at: "2026-12-20T20:00:00Z" });
  await open(page, api, "/admin/modul");
  const row = page.getByTestId("module-row");
  await expect(row.getByTestId("module-state")).toHaveText("Uji coba");
  await expect(row).toContainText("Uji coba sampai 21 Desember 2026");
});

test("a refused switch says why and the module stays as it was", async ({ page }) => {
  const api = new FakePlatformApi();
  api.switchFailNext = { status: 403, code: "forbidden" };
  await open(page, api, "/admin/modul");
  const row = page.getByTestId("module-row");
  await row.getByRole("button", { name: "Nyalakan" }).click();
  await expect(row.getByRole("alert")).toContainText("Hanya pemilik atau admin");
  await expect(row.getByTestId("module-state")).toHaveText("Mati");
});

test("a server without module switches shows a plain message and the home page still opens", async ({
  page,
}) => {
  const api = new FakePlatformApi();
  api.modulesDown = 404;
  await open(page, api, "/admin/modul");
  await expect(page.getByRole("alert")).toContainText("belum tersedia di server ini");
  await page.getByRole("link", { name: "Ringkasan" }).click();
  // The home page opens; it does not claim "no cards" when it could not read the modules.
  await expect(page.getByTestId("home-modules-error")).toContainText("belum tersedia di server ini");
  await expect(page.getByTestId("home-no-cards")).toHaveCount(0);
});

test("choosing another business reads its modules, so a card of one never shows in the other", async ({
  page,
}) => {
  const api = new FakePlatformApi();
  api.businesses = [
    { id: BUSINESS, name: "Kopi Senja", role: "owner" },
    { id: BUSINESS_2, name: "Roti Pagi", role: "owner" },
  ];
  api.turnOn();
  twoHours(api);
  await open(page, api);
  await expect(page.getByTestId("tally-card")).toBeVisible();

  await chooseBusiness(page, BUSINESS_2);
  await expect(page.getByTestId("home-no-cards")).toBeVisible();
  await expect(page.getByTestId("tally-card")).toHaveCount(0);

  await chooseBusiness(page, BUSINESS);
  await expect(page.getByTestId("tally-orders")).toHaveText("3");
});

function gate() {
  let open = () => {};
  const wait = new Promise<void>((resolve) => {
    open = resolve;
  });
  return { wait, open };
}

const TWO_BUSINESSES = [
  { id: BUSINESS, name: "Kopi Senja", role: "owner" as const },
  { id: BUSINESS_2, name: "Roti Pagi", role: "owner" as const },
];

test("while the module list is still loading the home page does not tell the owner to switch a module on", async ({
  page,
}) => {
  const api = new FakePlatformApi();
  api.turnOn();
  twoHours(api);
  const slow = gate();
  api.modulesGate.set(BUSINESS, slow.wait);
  await open(page, api);
  await expect(page.getByRole("heading", { name: "Ringkasan", level: 1 })).toBeVisible();
  await expect(page.getByLabel("Memuat kartu…")).toBeVisible();
  await expect(page.getByTestId("home-no-cards")).toHaveCount(0);
  slow.open();
  await expect(page.getByTestId("tally-orders")).toHaveText("3");
  await expect(page.getByTestId("home-no-cards")).toHaveCount(0);
});

test("a failed module read shows the problem with a retry on the home page, and the retry brings the card", async ({
  page,
}) => {
  const api = new FakePlatformApi();
  api.turnOn();
  twoHours(api);
  api.modulesFailNext = 500;
  await open(page, api);
  const failed = page.getByTestId("home-modules-error");
  await expect(failed).toContainText("Terjadi masalah di server");
  await expect(page.getByTestId("home-no-cards")).toHaveCount(0);
  await failed.getByRole("button", { name: "Coba lagi" }).click();
  await expect(page.getByTestId("tally-orders")).toHaveText("3");
  await expect(page.getByTestId("home-modules-error")).toHaveCount(0);
});

test("a revenue of eight digits stays inside the card", async ({ page }) => {
  const api = new FakePlatformApi();
  api.turnOn();
  api.sales.set(OUTLET, {
    order_count: 412,
    revenue: 12_345_678,
    hours: [{ hour: 9, order_count: 412, revenue: 12_345_678 }],
  });
  for (const width of [1280, 1024, 390]) {
    await page.setViewportSize({ width, height: 800 });
    await open(page, api);
    const revenue = page.getByTestId("tally-revenue");
    await expect(revenue).toHaveText("Rp12.345.678");
    const box = await revenue.evaluate((el) => {
      const card = el.closest('[data-testid="tally-card"]') as HTMLElement;
      const range = document.createRange();
      range.selectNodeContents(el);
      return { text: range.getBoundingClientRect().right, card: card.getBoundingClientRect().right };
    });
    expect(box.text, `width ${width}`).toBeLessThanOrEqual(box.card);
  }
});

test("a module list that answers after the business was changed does not fill the other business", async ({
  page,
}) => {
  const api = new FakePlatformApi();
  api.businesses = TWO_BUSINESSES;
  api.turnOn();
  twoHours(api);
  const slow = gate();
  api.modulesGate.set(BUSINESS, slow.wait);
  await open(page, api);
  await chooseBusiness(page, BUSINESS_2);
  await expect(page.getByTestId("home-no-cards")).toBeVisible();
  slow.open(); // the answer of the first business arrives late
  await expect.poll(() => api.modulesAnswered).toContain(BUSINESS);
  await page.waitForTimeout(300);
  await expect(page.getByTestId("tally-card")).toHaveCount(0);
  await expect(page.getByTestId("home-no-cards")).toBeVisible();
});

test("a switch that answers after the business was changed is not recorded in the other business", async ({
  page,
}) => {
  const api = new FakePlatformApi();
  api.businesses = TWO_BUSINESSES;
  await open(page, api, "/admin/modul");
  const slow = gate();
  api.switchGate = slow.wait;
  await page.getByRole("button", { name: "Nyalakan" }).click();
  await expect(page.getByRole("button", { name: "Menyalakan…" })).toBeVisible();
  await chooseBusiness(page, BUSINESS_2);
  await expect(page.getByRole("button", { name: "Nyalakan" })).toBeEnabled(); // the other business starts clean
  slow.open();
  await expect.poll(() => api.modulesOf(BUSINESS).get(TALLY)?.status).toBe("active"); // it did land, on the first business
  await page.waitForTimeout(300);
  await expect(page.getByTestId("module-state")).toHaveText("Mati");
  await expect(page.getByRole("button", { name: "Nyalakan" })).toBeEnabled();
  await page.getByRole("link", { name: "Ringkasan" }).click();
  await expect(page.getByTestId("tally-card")).toHaveCount(0);
  expect(api.modulesOf(BUSINESS_2).get(TALLY)).toBeUndefined();
});

test("a module the server does not know gets its own sentence, not the one for a server without switches", async ({
  page,
}) => {
  const api = new FakePlatformApi();
  api.switchFailNext = { status: 404, code: "module_unknown" };
  await open(page, api, "/admin/modul");
  const row = page.getByTestId("module-row");
  await row.getByRole("button", { name: "Nyalakan" }).click();
  await expect(row.getByRole("alert")).toContainText("Modul ini tidak dikenal server");
  await expect(row.getByRole("alert")).not.toContainText("belum tersedia");
});
