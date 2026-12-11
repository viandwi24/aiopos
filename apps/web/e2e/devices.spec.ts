import { expect, test } from "@playwright/test";
import { FakeCatalogApi, OUTLET, OUTLET_2 } from "./fake-catalog-api";

async function open(page: import("@playwright/test").Page, api: FakeCatalogApi) {
  await api.install(page);
  await page.goto("/admin/perangkat");
}

test("with no tablet yet the screen says how to start", async ({ page }) => {
  await open(page, new FakeCatalogApi());
  await expect(page.getByText("Belum ada tablet terpasang")).toBeVisible();
  await expect(page.getByRole("button", { name: "Buat kode pasang" }).first()).toBeEnabled();
});

test("the list shows code, outlet, last seen and unsynced data of each tablet", async ({ page }) => {
  const api = new FakeCatalogApi();
  api.addDevice({
    name: "Kasir depan",
    last_seen_at: new Date(Date.now() - 5 * 60_000).toISOString(),
    pending_mutations: 3,
  });
  api.addDevice({ name: "Kasir belakang" });
  await open(page, api);

  const rows = page.getByTestId("device-row");
  await expect(rows).toHaveCount(2);
  const first = rows.filter({ hasText: "Kasir depan" });
  await expect(first).toContainText("K1");
  await expect(first).toContainText("Kemang");
  await expect(first).toContainText("5 menit lalu");
  await expect(first).toContainText("3 data");
  await expect(rows.filter({ hasText: "Kasir belakang" })).toContainText("Belum pernah");
});

test("a pairing code is made for the outlet, shown in two groups with a countdown, and gone after closing", async ({
  page,
}) => {
  const api = new FakeCatalogApi();
  await open(page, api);
  await page.getByRole("button", { name: "Buat kode pasang" }).first().click();
  await page.getByRole("button", { name: "Buat kode", exact: true }).click();

  await expect(page.getByTestId("pairing-code")).toHaveText("482 913");
  await expect(page.getByTestId("pairing-left")).toContainText(/Berlaku (9:5\d|10:00) lagi/);
  const post = api.seen.find((s) => s.path === "/devices/pairing-codes");
  expect(post?.body).toEqual({ outlet_id: OUTLET, role: "cashier" });
  expect(post?.headers["x-csrf-token"]).toBe("csrf-test");
  expect(post?.headers["x-business-id"]).toBeTruthy();

  await page.getByRole("button", { name: "Selesai" }).click();
  await page.getByRole("button", { name: "Buat kode pasang" }).first().click();
  await expect(page.getByTestId("pairing-code")).toHaveCount(0);
});

test("a code that has run out says so and offers a new one", async ({ page }) => {
  const api = new FakeCatalogApi();
  await page.clock.install({ time: new Date() });
  await open(page, api);
  await page.getByRole("button", { name: "Buat kode pasang" }).first().click();
  await page.getByRole("button", { name: "Buat kode", exact: true }).click();
  await expect(page.getByTestId("pairing-code")).toHaveText("482 913");

  await page.clock.fastForward("10:01");
  await expect(page.getByText("Kode ini sudah kedaluwarsa")).toBeVisible();
  await expect(page.getByTestId("pairing-left")).toHaveCount(0);

  await page.getByRole("button", { name: "Buat kode baru" }).click();
  await expect(page.getByTestId("pairing-code")).toHaveText("482 914");
});

test("a tablet that pairs while the code is on screen shows up in the list", async ({ page }) => {
  const api = new FakeCatalogApi();
  await open(page, api);
  await page.getByRole("button", { name: "Buat kode pasang" }).first().click();
  await page.getByRole("button", { name: "Buat kode", exact: true }).click();
  await expect(page.getByTestId("pairing-code")).toBeVisible();

  api.addDevice({ name: "Tablet baru" });
  await expect(page.getByTestId("device-row")).toHaveCount(1, { timeout: 8000 });
});

test("revoking asks first, then the tablet shows as revoked and loses its button", async ({ page }) => {
  const api = new FakeCatalogApi();
  api.addDevice({ name: "Kasir depan", pending_mutations: 2 });
  await open(page, api);

  await page.getByRole("button", { name: "Cabut K1" }).click();
  await expect(page.getByRole("dialog")).toContainText("Cabut Kasir depan (K1)?");
  await expect(page.getByRole("dialog")).toContainText("tetap dikirim");
  await page.getByRole("button", { name: "Cabut tablet" }).click();

  const row = page.getByTestId("device-row");
  await expect(row).toContainText("Dicabut");
  await expect(page.getByRole("button", { name: "Cabut K1" })).toHaveCount(0);
  await expect(row).toContainText("2 data");
  const post = api.seen.find((s) => s.path.endsWith("/revoke"));
  expect(post?.headers["x-csrf-token"]).toBe("csrf-test");
});

test("a refused revoke keeps the dialog open with the reason", async ({ page }) => {
  const api = new FakeCatalogApi();
  api.addDevice({ name: "Kasir depan" });
  await open(page, api);
  api.failNext = { status: 403, code: "forbidden" };
  await page.getByRole("button", { name: "Cabut K1" }).click();
  await page.getByRole("button", { name: "Cabut tablet" }).click();
  await expect(page.getByRole("alert")).toContainText("tidak boleh mengatur perangkat");
  await expect(page.getByRole("dialog")).toBeVisible();
});

test("with two outlets the list can be filtered and the code asks which outlet", async ({ page }) => {
  const api = new FakeCatalogApi();
  api.outlets = [
    { id: OUTLET, name: "Kemang", code: "KMG" },
    { id: OUTLET_2, name: "Senopati", code: "SNP" },
  ];
  api.addDevice({ name: "Di Kemang" });
  api.addDevice({ name: "Di Senopati", outlet_id: OUTLET_2 });
  await open(page, api);
  await expect(page.getByTestId("device-row")).toHaveCount(2);

  await page.getByLabel("Outlet").selectOption(OUTLET_2);
  await expect(page.getByTestId("device-row")).toHaveCount(1);
  await expect(page.getByTestId("device-row")).toContainText("Di Senopati");

  await page.getByRole("button", { name: "Buat kode pasang" }).first().click();
  await expect(page.getByRole("dialog").getByLabel("Outlet")).toHaveValue(OUTLET_2);
  await page.getByRole("button", { name: "Buat kode", exact: true }).click();
  await expect(page.getByTestId("pairing-code")).toBeVisible();
  expect(api.seen.find((s) => s.path === "/devices/pairing-codes")?.body).toEqual({
    outlet_id: OUTLET_2,
    role: "cashier",
  });
});

test("a cashier account is told it may not manage devices", async ({ page }) => {
  const api = new FakeCatalogApi();
  await api.install(page);
  await page.route("**/v1/outlets", (route) =>
    route.fulfill({
      status: 403,
      contentType: "application/problem+json",
      headers: {
        "access-control-allow-origin": "http://localhost:4174",
        "access-control-allow-credentials": "true",
      },
      body: JSON.stringify({ title: "forbidden", status: 403, code: "forbidden" }),
    }),
  );
  await page.goto("/admin/perangkat");
  await expect(page.getByRole("alert")).toContainText("tidak boleh mengatur perangkat");
});

test("a slow answer for an earlier filter does not replace the list of the filter chosen after it", async ({
  page,
}) => {
  const api = new FakeCatalogApi();
  api.outlets = [
    { id: OUTLET, name: "Kemang", code: "KMG" },
    { id: OUTLET_2, name: "Senopati", code: "SNP" },
  ];
  api.addDevice({ name: "Di Kemang" });
  api.addDevice({ name: "Di Senopati", outlet_id: OUTLET_2 });
  await open(page, api);
  await expect(page.getByTestId("device-row")).toHaveCount(2);

  api.listDelayMs = { [OUTLET]: 1500 };
  await page.getByLabel("Outlet").selectOption(OUTLET);
  await page.getByLabel("Outlet").selectOption(OUTLET_2);
  await expect(page.getByTestId("device-row")).toHaveCount(1);
  await expect(page.getByTestId("device-row")).toContainText("Di Senopati");
  // Wait past the slow answer: it must not bring the other outlet's tablet back.
  await page.waitForTimeout(2000);
  await expect(page.getByTestId("device-row")).toHaveCount(1);
  await expect(page.getByTestId("device-row")).toContainText("Di Senopati");
});

test("an idle tablet is marked, says how long and what to do, and a summary shows above the list (#128)", async ({
  page,
}) => {
  const api = new FakeCatalogApi();
  api.idleAfterDays = 5;
  api.addDevice({ name: "Kasir depan" });
  api.addDevice({
    name: "iPad belakang",
    idle: true,
    last_push_at: new Date(Date.now() - 6 * 86_400_000).toISOString(),
    last_pull_at: new Date(Date.now() - 7 * 86_400_000).toISOString(),
  });
  await open(page, api);

  const rows = page.getByTestId("device-row");
  await expect(rows).toHaveCount(2);
  const idle = rows.filter({ hasText: "iPad belakang" });
  await expect(idle.getByTestId("device-idle")).toHaveText("Diam");
  await expect(idle.getByTestId("device-idle-notice")).toContainText("lebih dari 5 hari");
  await expect(idle.getByTestId("device-idle-notice")).toContainText("6 hari lalu");
  await expect(rows.filter({ hasText: "Kasir depan" }).getByTestId("device-idle")).toHaveCount(0);
  await expect(page.getByTestId("idle-summary")).toContainText("1 tablet diam");
});

test('a tablet that may have been paired again says "mungkin" and names the newer one', async ({ page }) => {
  const api = new FakeCatalogApi();
  const newer = api.addDevice({ name: "Kasir depan" });
  api.addDevice({ name: "Kasir depan", replaced_by_device_id: newer.id });
  await open(page, api);

  const rows = page.getByTestId("device-row");
  await expect(rows).toHaveCount(2);
  const old = rows.filter({ has: page.getByTestId("device-reinstalled") });
  await expect(old).toHaveCount(1);
  await expect(old.getByTestId("device-reinstalled")).toHaveText("Mungkin dipasang ulang");
  await expect(old.getByTestId("device-reinstalled-notice")).toContainText("tablet K1");
  await expect(old.getByTestId("device-reinstalled-notice")).toContainText(
    "Data lokal di tablet ini mungkin sudah hilang",
  );
  // The newer tablet carries no marker, and with no idle tablet there is no summary.
  await expect(page.getByTestId("device-reinstalled")).toHaveCount(1);
  await expect(page.getByTestId("idle-summary")).toHaveCount(0);
});

test("a revoked tablet is never marked idle or re-paired", async ({ page }) => {
  const api = new FakeCatalogApi();
  api.addDevice({ name: "Lama", status: "revoked", revoked_at: new Date().toISOString() });
  await open(page, api);
  await expect(page.getByTestId("device-row")).toHaveCount(1);
  await expect(page.getByTestId("device-idle")).toHaveCount(0);
  await expect(page.getByTestId("device-reinstalled")).toHaveCount(0);
});
