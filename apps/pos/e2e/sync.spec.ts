import { expect, test } from "@playwright/test";
import { computeOrder } from "@pos/contracts";
import {
  completes,
  fakeServer,
  pair,
  pin,
  ping,
  SARI,
  sell,
  settingsChange,
  staffBtn,
  TOKEN,
  uuid,
} from "./fake-api";

// A paired tablet against a fake API: catalog and staff arrive by sync, the PIN screen uses them, a sale is sent,
// a refused token ends in the "revoked" state. The PINs are FAKE and exist only in these tests; the hashes are
// made with the same settings the server uses for staff PINs (argon2id m=8192, t=2, p=1).
test.use({ viewport: { width: 1366, height: 860 } });

test("after pairing, the staff list comes from the server; a 4-digit and a 6-digit PIN sign in", async ({
  page,
}) => {
  await fakeServer(page);
  await pair(page);

  await expect(page.getByTestId("pin-staff")).toHaveText(["Dewi", "Sari"]);
  await staffBtn(page, "Sari").click();
  await expect(page.getByTestId("pin-dots").locator("span")).toHaveCount(4);
  await pin(page, "4821");
  await expect(page.getByTestId("cashier-name")).toContainText("Kasir Sari");
  // The catalog came with it.
  await expect(page.getByRole("button", { name: /^Nasi Goreng/ })).toBeVisible();

  await page.getByTestId("cashier-name").click();
  await staffBtn(page, "Dewi").click();
  await expect(page.getByTestId("pin-dots").locator("span")).toHaveCount(6);
  await pin(page, "000000");
  await expect(page.getByTestId("pin-error")).toHaveText("PIN salah. Sisa 4 kali coba.");
  await pin(page, "135790");
  await expect(page.getByTestId("cashier-name")).toContainText("Kasir Dewi");
});

test("a wrong PIN against a real server hash is refused", async ({ page }) => {
  await fakeServer(page);
  await pair(page);
  await staffBtn(page, "Sari").click();
  await pin(page, "4822");
  await expect(page.getByTestId("pin-error")).toHaveText("PIN salah. Sisa 4 kali coba.");
  await expect(page.getByTestId("cashier-name")).toHaveCount(0);
});

test("a paid sale is sent with the device token, as the server wants it", async ({ page }) => {
  const server = await fakeServer(page);
  await pair(page);
  await sell(page);

  await expect.poll(() => completes(server).length).toBe(1);
  expect(server.pushed.every((p) => p.auth === `Bearer ${TOKEN}`)).toBe(true);
  const sale = completes(server)[0];
  expect(sale.actor_id).toBe(SARI);
  const { order, lines, payments } = sale.payload as {
    order: Record<string, unknown>;
    lines: Array<Record<string, unknown>>;
    payments: Array<Record<string, unknown>>;
  };
  expect(order).toMatchObject({ total: 25_000, channel: "pos", service_order_types: [] });
  expect(order.number).toMatch(/^KMG-K\d+-\d{6}-\d{4}$/);
  expect(lines).toHaveLength(1);
  expect(lines[0]).toMatchObject({
    product_name: "Nasi Goreng",
    variant_id: uuid(41),
    qty: 1,
    unit_price: 25_000,
  });
  expect(payments[0]).toMatchObject({
    method_code: "cash",
    status: "captured",
    amount: 25_000,
    order_id: order.id,
  });
  expect(server.applied.size).toBe(1);

  // The server does not know shift.open yet (#27): it is refused and kept for review, the sale is not held back.
  await expect(page.getByTestId("sync-status")).toHaveText("1 perlu ditinjau");
});

test("a sale made while the server is down waits, then arrives once with the same mutation id", async ({
  page,
}) => {
  const server = await fakeServer(page);
  await pair(page);
  server.pushDown = 2;
  await sell(page);

  await expect(page.getByTestId("sync-status")).toContainText("Menunggu sinkron (");
  await expect.poll(() => server.pushed.length).toBeGreaterThanOrEqual(1);
  await ping(page); // back online: the engine tries again
  await expect.poll(() => server.applied.size, { timeout: 15_000 }).toBe(1);

  const ids = completes(server).map((m) => m.mutation_id);
  expect(ids.length).toBeGreaterThanOrEqual(1);
  expect(new Set(ids).size).toBe(1); // every try carries the same id, so the server can answer "duplicate"
  await expect(page.getByTestId("sync-status")).not.toContainText("Menunggu sinkron");
});

test("a person removed on the server is locked out at the next sync", async ({ page }) => {
  const server = await fakeServer(page);
  await pair(page);
  await staffBtn(page, "Sari").click();
  await pin(page, "4821");
  await expect(page.getByTestId("cashier-name")).toBeVisible();

  server.pull.changes = [{ seq: 5, entity: "staff", entity_id: SARI, op: "archive" }];
  await ping(page);
  await expect(page.getByTestId("pin-page")).toBeVisible();
  await expect(page.getByTestId("pin-reason")).toContainText("sudah tidak aktif");
  await expect(page.getByTestId("pin-staff")).toHaveText(["Dewi"]);
});

test("a refused token stops selling: the tablet says it was revoked and points to pairing", async ({
  page,
}) => {
  await fakeServer(page, { bootstrapStatus: 401 });
  await pair(page);
  await expect(page.getByTestId("blocked-revoked")).toContainText("Perangkat ini dicabut");
  await page.reload();
  await expect(page.getByTestId("blocked-revoked")).toBeVisible();
  await page.getByRole("link", { name: "Pasang lagi" }).click();
  await expect(page.getByTestId("revoked")).toBeVisible();
});

test("settings from the server set the tax: Rp18.000 + Rp20.000 is Rp42.180, and the push says the same (#142)", async ({
  page,
}) => {
  const server = await fakeServer(page, { taxRateBp: 1100 });
  await pair(page);
  await staffBtn(page, "Sari").click();
  await pin(page, "4821");
  await page.getByRole("button", { name: /^Americano/ }).click();
  await page.getByRole("button", { name: /^Roti Bakar/ }).click();
  await expect(page.getByTestId("total")).toHaveText("Rp42.180");
  await page.getByTestId("pay").click();
  for (const d of "200000") await page.locator(`[data-slot="numpad"] [data-key="${d}"]`).click();
  await page.locator('[data-key="submit"]').click();
  await page.getByTestId("quick-exact").click();
  await expect(page.getByTestId("paid-total")).toContainText("42.180");

  await expect.poll(() => completes(server).length).toBe(1);
  const { order, payments } = completes(server)[0].payload as {
    order: Record<string, unknown>;
    payments: Array<Record<string, unknown>>;
  };
  // Same figures as the server's own calculation (computeOrder, the code of apps/api core/sales/money).
  const expected = computeOrder({
    lines: [
      { unit_price: 18_000, qty_milli: 1000, tax_exempt: false },
      { unit_price: 20_000, qty_milli: 1000, tax_exempt: false },
    ],
    tax_rate_bp: 1100,
    tax_inclusive: false,
  });
  expect(expected.total).toBe(42_180);
  expect(order).toMatchObject({ tax_rate_bp: 1100, tax_inclusive: false, total: expected.total });
  expect(payments[0]).toMatchObject({ amount: 42_180 });
});

// Client path only: nothing on the server writes a `settings` change to change_log yet (#152), so no real pull
// carries one today. This is what the tablet does on the day the server does.
test("a tax rate changed in admin reaches the next order through pull, client path only (#142, #152)", async ({
  page,
}) => {
  const server = await fakeServer(page, { taxRateBp: 0 });
  await pair(page);
  await staffBtn(page, "Sari").click();
  await pin(page, "4821");
  await page.getByRole("button", { name: /^Americano/ }).click();
  await expect(page.getByTestId("total")).toHaveText("Rp18.000");
  await page.getByTestId("pay").click();
  for (const d of "200000") await page.locator(`[data-slot="numpad"] [data-key="${d}"]`).click();
  await page.locator('[data-key="submit"]').click();
  await page.getByTestId("quick-exact").click();
  await expect(page.getByTestId("paid-total")).toContainText("18.000");

  server.pull.changes = [settingsChange(1100, 5)];
  await ping(page);
  await expect.poll(() => server.pull.changes.length).toBe(0); // the tablet has pulled it
  await page.getByTestId("new-order").click();
  await page.getByRole("button", { name: /^Americano/ }).click();
  await expect(page.getByTestId("total")).toHaveText("Rp19.980");
});

test("with no settings on the tablet it does not sell; it opens when they arrive (#142)", async ({
  page,
}) => {
  const server = await fakeServer(page, { taxRateBp: null });
  await pair(page);
  await staffBtn(page, "Sari").click();
  await pin(page, "4821");
  await expect(page.getByTestId("blocked-no_settings")).toContainText("Pengaturan usaha belum termuat");
  await expect(page.getByTestId("pay")).toHaveCount(0);

  server.pull.changes = [settingsChange(1100, 5)];
  await ping(page);
  await expect(page.getByTestId("blocked-no_settings")).toHaveCount(0);
  await page.getByRole("button", { name: /^Americano/ }).click();
  await expect(page.getByTestId("total")).toHaveText("Rp19.980");
});

test("a tablet paired before the settings were stored asks for the snapshot once and opens (#145)", async ({
  page,
}) => {
  // Paired the old way: the snapshot had settings, the app threw them away, the cursor is past them. The pull
  // answers with no changes, as the real server does: nothing writes a `settings` change (#152).
  const server = await fakeServer(page, { taxRateBp: null });
  await pair(page);
  await expect.poll(() => server.bootstraps).toBe(1);
  await staffBtn(page, "Sari").click();
  await pin(page, "4821");
  await expect(page.getByTestId("blocked-no_settings")).toBeVisible();

  // The new app version starts on that tablet; the server's snapshot has settings.
  server.taxRateBp = 1100;
  await page.reload();
  await expect.poll(() => server.bootstraps).toBe(2);
  await expect(page.getByTestId("blocked-no_settings")).toHaveCount(0);
  await page.getByRole("button", { name: /^Americano/ }).click();
  await expect(page.getByTestId("total")).toHaveText("Rp19.980");

  // Once only: another start does not download it again.
  await page.reload();
  await expect(page.getByTestId("cashier-name")).toBeVisible();
  await page.waitForTimeout(1000);
  expect(server.bootstraps).toBe(2);
});

test("a sale that waited more than a day gets the warning, with an age that keeps counting", async ({
  page,
}) => {
  await page.clock.install(); // time still runs, but the test can jump a day ahead
  const server = await fakeServer(page);
  await pair(page);
  server.pushDown = 1000; // the server stays down
  await sell(page);
  await expect(page.getByTestId("sync-status")).toContainText("Menunggu sinkron (");
  await expect(page.getByTestId("stale-queue-banner")).toHaveCount(0);

  // The engine does not look again by itself; the banner reads the clock.
  await page.clock.fastForward("25:00:00");
  const banner = page.getByTestId("stale-queue-banner");
  await expect(banner).toContainText("Ada perubahan data yang belum terkirim lebih dari 24 jam");
  await expect(banner).toContainText("25 jam lalu");

  await page.clock.fastForward("24:00:00");
  await expect(banner).toContainText("2 hari lalu");
});

test("the warning is also on the PIN screen once the tablet has locked itself", async ({ page }) => {
  await page.clock.install();
  const server = await fakeServer(page);
  await pair(page);
  server.pushDown = 1000; // the server stays down
  await sell(page);
  await page.getByTestId("new-order").click(); // no payment open, so the idle lock can take the screen
  // The fresh order is async; jumping the clock before it is there would meet the lock while the payment still reads as done.
  await expect(page.getByText("Pesanan masih kosong")).toBeVisible();
  await expect(page.getByTestId("stale-queue-banner")).toHaveCount(0);

  await page.clock.fastForward("25:00:00"); // far past the 10 idle minutes
  await expect(page.getByTestId("pin-page")).toBeVisible();
  await expect(page.getByTestId("cashier-name")).toHaveCount(0);
  const banner = page.getByTestId("stale-queue-banner");
  await expect(banner).toBeVisible();
  await expect(banner).toContainText("Ada perubahan data yang belum terkirim lebih dari 24 jam");
  await expect(banner).toContainText("25 jam lalu");
});
