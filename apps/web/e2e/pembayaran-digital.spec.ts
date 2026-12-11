// CORE-38 "Pembayaran digital (QRIS)": the owner turns on QRIS through Piti (register, data, document, payout account,
// submit, agreement, active), points QRIS to Piti, and the own-keys module. Runs on the in-memory fake (`FakePitiApi`),
// with the test playing the Piti reviewer. Only the owner reaches the screens (`settings.manage`).
import { expect, type Page, test } from "@playwright/test";
import { ACCOUNT, BUSINESS } from "./fake-catalog-api";
import { FakePitiApi, PITI_OWN } from "./fake-piti-api";

const PNG = Buffer.from(
  "iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAfFcSJAAAADUlEQVR42mNkYPhfDwAChwGA60e6kgAAAABJRU5ErkJggg==",
  "base64",
);
const PAGE = "/admin/pembayaran/digital";
const OWN_PAGE = `${PAGE}/piti-sendiri`;

async function open(page: Page, api: FakePitiApi, path = PAGE) {
  await api.install(page);
  await page.goto(path);
}

const piti = (api: FakePitiApi) => api.seen.filter((s) => s.path.startsWith("/payments/piti"));
const state = (page: Page) => page.getByTestId("piti-state");

/** Registers, fills the owner data, uploads the KTP and sets the payout account: the draft is complete. */
async function fillEverything(page: Page) {
  await page.getByTestId("reg-email").fill("rani@kopisenja.test");
  await page.getByTestId("reg-submit").click();
  await expect(page.getByTestId("piti-stepper")).toBeVisible();

  await page.getByTestId("vf-owner_name").fill("Rani Wulandari");
  await page.getByTestId("vf-owner_nik").fill("3171000000000001");
  await page.getByTestId("vf-save").click();
  await expect(page.getByText("Data tersimpan.")).toBeVisible();

  await page.getByTestId("doc-file").setInputFiles({ name: "ktp.png", mimeType: "image/png", buffer: PNG });
  await page.getByTestId("doc-upload").click();
  await expect(page.getByTestId("doc-list")).toContainText("KTP pemilik");

  await page.getByTestId("po-bank").fill("BCA");
  await page.getByTestId("po-number").fill("1234567890");
  await page.getByTestId("po-holder").fill("Rani Wulandari");
  await page.getByTestId("po-save").click();
  await expect(page.getByTestId("payout-masked")).toBeVisible();
}

test("CORE-38 register, fill data, upload a document, set the payout account, submit, sign, active", async ({
  page,
}) => {
  const api = new FakePitiApi();
  await open(page, api);
  await expect(state(page)).toHaveAttribute("data-state", "none");
  await expect(page.getByTestId("piti-status")).toContainText("dicairkan Piti langsung ke rekening usaha");
  await expect(page.getByTestId("piti-register")).toBeVisible();

  await fillEverything(page);
  expect(piti(api).find((s) => s.path.endsWith("/merchant") && s.method === "POST")?.body).toMatchObject({
    kind: "mandiri",
    owner_email: "rani@kopisenja.test",
  });
  await expect(state(page)).toHaveAttribute("data-state", "draft");
  // The NIK went to the server once, trimmed, and is not on the page afterwards.
  const patch = piti(api).find((s) => s.method === "PATCH");
  expect(patch?.body).toMatchObject({ owner_nik: "3171000000000001", methods: ["qris"] });
  await expect(page.locator("body")).not.toContainText("3171000000000001");
  expect(api.uploads).toEqual([{ kind: "ktp", filename: "ktp.png", size: expect.any(Number) }]);
  // The account number is masked and the field is empty again.
  await expect(page.getByTestId("payout-masked")).toHaveText("******7890");
  await expect(page.getByTestId("po-number")).toHaveValue("");
  await expect(page.locator("body")).not.toContainText("1234567890");

  await expect(page.locator("[data-step=submit]")).toHaveAttribute("data-status", "current");
  await page.getByTestId("piti-send").click();
  await expect(state(page)).toHaveAttribute("data-state", "submitted");

  api.approve();
  await page.getByTestId("piti-refresh").click();
  await expect(state(page)).toHaveAttribute("data-state", "sign");
  await page.getByTestId("piti-sign-link").click();
  await expect(page.getByTestId("piti-agreement")).toContainText("Tautan dikirim");

  api.sign();
  await page.getByTestId("piti-refresh").click();
  await expect(state(page)).toHaveAttribute("data-state", "active");
  await expect(page.getByTestId("piti-status")).toContainText("ID1234567890");
  await expect(page.locator("[data-step=active]")).toHaveAttribute("data-status", "done");
});

test("CORE-38 a submit with something missing is not offered, and a rejection shows Piti's note and opens the forms again", async ({
  page,
}) => {
  const api = new FakePitiApi();
  api.registered = true;
  await open(page, api);
  await expect(state(page)).toHaveAttribute("data-state", "draft");
  await expect(page.getByTestId("piti-send")).toBeDisabled();
  await expect(page.getByTestId("piti-missing")).toContainText("owner_nik");

  api.fields = { owner_name: "Rani", owner_nik: "3171000000000001" };
  api.docs = [
    {
      id: "d1",
      kind: "ktp",
      filename: "ktp.png",
      content_type: "image/png",
      size: 10,
      created_at: "2026-12-11T00:00:00Z",
    },
  ];
  api.payout = { bank: "bca", last4: "7890", holder: "Rani" };
  api.reject("Foto KTP buram, unggah ulang.");
  await page.reload();
  await expect(state(page)).toHaveAttribute("data-state", "rejected");
  await expect(page.getByTestId("piti-notes")).toContainText("Foto KTP buram");
  await expect(page.getByTestId("doc-upload")).toBeVisible();
  await expect(page.getByTestId("piti-send")).toBeEnabled();
});

test("CORE-38 a document that is too big or the wrong type is refused before any upload", async ({
  page,
}) => {
  const api = new FakePitiApi();
  api.registered = true;
  await open(page, api);

  await page.getByTestId("doc-file").setInputFiles({ name: "ktp.gif", mimeType: "image/gif", buffer: PNG });
  await page.getByTestId("doc-upload").click();
  await expect(page.getByTestId("piti-documents").getByRole("alert")).toContainText("PDF, JPEG, atau PNG");

  const big = Buffer.alloc(5 * 1024 * 1024 + 1, 1);
  await page.getByTestId("doc-file").setInputFiles({ name: "ktp.png", mimeType: "image/png", buffer: big });
  await page.getByTestId("doc-upload").click();
  await expect(page.getByTestId("piti-documents").getByRole("alert")).toContainText("5 MB");
  expect(piti(api).some((s) => s.path.endsWith("/documents"))).toBe(false);

  // The akta kind is allowed 15 MB: the same size passes the browser check and goes out.
  await page.getByTestId("doc-kind").selectOption("akta");
  await page.getByTestId("doc-upload").click();
  await expect(page.getByTestId("doc-list")).toContainText("Akta pendirian");
  expect(api.uploads[0]?.kind).toBe("akta");
});

test("CORE-38 a NIK that is not 16 digits is refused before the request", async ({ page }) => {
  const api = new FakePitiApi();
  api.registered = true;
  await open(page, api);
  await page.getByTestId("vf-owner_nik").fill("123");
  await page.getByTestId("vf-save").click();
  await expect(page.getByText("NIK harus 16 angka.")).toBeVisible();
  expect(piti(api).some((s) => s.method === "PATCH")).toBe(false);
});

test("CORE-38 QRIS can be routed to Piti only once it is active; the others show why not", async ({
  page,
}) => {
  const api = new FakePitiApi();
  await open(page, api);
  const route = page.getByTestId("piti-route");
  const primary = route.getByTestId("route-primary");
  await expect(primary.locator("option", { hasText: "Piti bawaan" })).toBeDisabled();
  await expect(primary.locator("option", { hasText: "Piti milik sendiri" })).toBeDisabled();
  await expect(route).toContainText("Selesaikan pendaftaran QRIS sampai statusnya Aktif.");
  await expect(route).toContainText("Nyalakan modul Piti milik sendiri");

  api.registered = true;
  api.approve();
  api.sign();
  await page.reload();
  await expect(state(page)).toHaveAttribute("data-state", "finishing"); // signed, not yet active: still not ready
  await page.getByTestId("piti-refresh").click();
  await expect(state(page)).toHaveAttribute("data-state", "active");
  await expect(primary.locator("option", { hasText: "Piti bawaan" })).toBeEnabled();
  await primary.selectOption("piti");
  await route.getByTestId("route-save").click();
  await expect(route).toContainText("Rute disimpan.");
  await expect(route.getByTestId("route-effective")).toContainText("Piti bawaan");
  const put = api.seen.find((s) => s.method === "PUT" && s.path === "/payments/routes/qris");
  expect(put?.body).toMatchObject({ primary: "piti", fallback: null });
  expect(api.routePrimary).toBe("piti");
});

test("CORE-38 the same disabled providers show on the Cocokkan pembayaran routes tab", async ({ page }) => {
  const api = new FakePitiApi();
  await open(page, api, "/admin/rekonsiliasi");
  await page.getByTestId("tab-routes").click();
  await expect(
    page.getByTestId("route-row").getByTestId("route-primary").locator("option", { hasText: "Piti bawaan" }),
  ).toBeDisabled();
});

test("CORE-38 with the module off, the entry explains and links to Modul; the keys screen says the same", async ({
  page,
}) => {
  const api = new FakePitiApi();
  await open(page, api);
  const entry = page.getByTestId("piti-own-entry");
  await expect(entry).toContainText("mati bawaan");
  await expect(entry.getByTestId("own-modules")).toHaveAttribute("href", "/admin/modul");

  await page.goto(OWN_PAGE);
  await expect(page.getByTestId("own-module-off")).toBeVisible();
  await expect(page.getByTestId("own-api-key")).toHaveCount(0);
});

test("CORE-38 own keys: prepare the webhook, save, see only the last four, test, remove", async ({
  page,
}) => {
  const api = new FakePitiApi();
  api.turnOn(PITI_OWN);
  await open(page, api);
  await expect(page.getByTestId("piti-own-entry").getByTestId("own-open")).toHaveAttribute("href", OWN_PAGE);
  await page.goto(OWN_PAGE);

  await expect(page.getByTestId("own-none")).toBeVisible();
  await page.getByTestId("own-prepare").click();
  await expect(page.getByTestId("own-webhook-url")).toContainText("/v1/webhooks/payments/piti/");

  await expect(page.getByTestId("own-api-key")).toHaveAttribute("type", "password");
  await expect(page.getByTestId("own-secret")).toHaveAttribute("type", "password");
  await page.getByTestId("own-api-key").fill("lbp_test_secretvalue1234");
  await page.getByTestId("own-secret").fill("whsec_topsecret");
  await page.getByTestId("own-save").click();

  await expect(page.getByTestId("own-last4")).toContainText("...1234");
  await expect(page.getByTestId("own-status")).toHaveText("Aktif");
  await expect(page.getByTestId("own-connection")).toContainText("Koneksi berhasil.");
  // Neither the key nor the secret is on the page, and the fields are empty again.
  await expect(page.locator("body")).not.toContainText("secretvalue");
  await expect(page.locator("body")).not.toContainText("topsecret");
  await expect(page.getByTestId("own-api-key")).toHaveValue("");
  await expect(page.getByTestId("own-secret")).toHaveValue("");
  expect(api.seen.find((s) => s.path.endsWith("/own/keys"))?.body).toEqual({
    api_key: "lbp_test_secretvalue1234",
    webhook_secret: "whsec_topsecret",
  });

  await page.getByTestId("own-test").click();
  await expect(page.getByTestId("own-connection")).toContainText("Alamat webhook di Piti sudah sesuai.");

  await page.getByTestId("own-remove").click();
  const dialog = page.getByRole("dialog", { name: "Hapus kunci Piti?" });
  await dialog.getByRole("button", { name: "Hapus kunci" }).click();
  await expect(page.getByTestId("own-none")).toBeVisible();
  expect(api.own.key).toBeNull();
  expect(api.own.status).toBe("suspended");
});

test("CORE-38 own keys: a bad shape is refused locally, a key Piti refuses shows the failure, a password is asked for", async ({
  page,
}) => {
  const api = new FakePitiApi();
  api.turnOn(PITI_OWN);
  await open(page, api, OWN_PAGE);

  await page.getByTestId("own-api-key").fill("sk_nope");
  await page.getByTestId("own-save").click();
  await expect(page.getByTestId("own-keys").getByRole("alert")).toContainText("lbp_test_");
  expect(api.seen.some((s) => s.path.endsWith("/own/keys"))).toBe(false);

  api.needReauth = true;
  await page.getByTestId("own-api-key").fill("lbp_test_xxxxbad");
  await page.getByTestId("own-secret").fill("whsec_x");
  await page.getByTestId("own-save").click();
  const dialog = page.getByRole("dialog");
  await dialog.locator("input[type=password]").fill(ACCOUNT.password);
  await dialog.getByRole("button", { name: /Lanjut|Konfirmasi|Masuk|Kirim|OK/ }).click();
  await expect(page.getByTestId("own-connection")).toContainText("Koneksi gagal: Kunci ditolak Piti");
  await expect(page.getByTestId("own-status")).toHaveText("Belum aktif");
});

test("CORE-38 a manager is told it is for the owner, asks nothing of Piti, and has no menu entry", async ({
  page,
}) => {
  const api = new FakePitiApi();
  api.businesses = [{ id: BUSINESS, name: "Kopi Senja", role: "manager" }];
  await open(page, api);
  await expect(page.getByTestId("piti-forbidden")).toBeVisible();
  await expect(page.getByTestId("piti-status")).toHaveCount(0);
  expect(piti(api)).toEqual([]);

  await page.goto(OWN_PAGE);
  await expect(page.getByTestId("piti-forbidden")).toBeVisible();
  expect(piti(api)).toEqual([]);

  await page.goto("/admin/lainnya");
  await expect(page.getByTestId("more-item").first()).toBeVisible();
  await expect(page.locator('[data-nav="digital-payments"]')).toHaveCount(0);
});

test("CORE-38 the owner finds Pembayaran digital under Lainnya", async ({ page }) => {
  const api = new FakePitiApi();
  await open(page, api, "/admin/lainnya");
  await expect(page.locator('[data-nav="digital-payments"]')).toHaveAttribute("href", PAGE);
});

test("CORE-38 a server without the platform key says so and offers no registration", async ({ page }) => {
  const api = new FakePitiApi();
  api.configured = false;
  await open(page, api);
  await expect(state(page)).toHaveAttribute("data-state", "unavailable");
  await expect(page.getByTestId("piti-unavailable")).toBeVisible();
  await expect(page.getByTestId("piti-register")).toHaveCount(0);
});

const refund = (id: string, status: string, extra: Record<string, unknown> = {}) => ({
  id: `00000000-0000-4000-8000-0000000000${id}`,
  refund_id: `11111111-0000-4000-8000-0000000000${id}`,
  order_id: `333333${id}-0000-4000-8000-0000000000${id}`,
  order_number: `KMG-K1-261211-00${id}`,
  intent_id: `22222222-0000-4000-8000-0000000000${id}`,
  provider_code: "piti",
  amount: 25000,
  status,
  attempt: 1,
  provider_refund_ref: null,
  attempts: 1,
  last_error: null,
  created_at: "2026-12-10T03:00:00Z",
  updated_at: "2026-12-11T03:00:00Z",
  ...extra,
});

test("CORE-38 refunds to customers via Piti: list, badge on the menu and home, retry after confirming", async ({
  page,
}) => {
  const api = new FakePitiApi();
  api.refunds = [
    refund("01", "succeeded"),
    refund("02", "needs_attention", { amount: 40000, last_error: "Saldo Piti tidak cukup." }),
    refund("03", "pending"),
  ];
  await api.install(page);
  await page.goto("/admin");
  await expect(page.getByTestId("nav-refund-badge")).toHaveText("1");
  await expect(page.getByTestId("home-refund-attention")).toContainText("1 refund QRIS");
  await page.goto("/admin/lainnya");
  await expect(page.getByTestId("more-refund-badge")).toHaveText("1");

  await page.goto(PAGE);
  await expect(page.getByTestId("refund-row")).toHaveCount(3);
  // What needs the owner comes first, with the server's reason.
  const first = page.getByTestId("refund-row").first();
  await expect(first).toHaveAttribute("data-status", "needs_attention");
  await expect(first.getByTestId("refund-reason")).toHaveText("Saldo Piti tidak cukup.");
  await expect(first.getByTestId("refund-amount")).toContainText("40.000");
  await expect(first.getByTestId("refund-order")).toHaveText("Pesanan KMG-K1-261211-0002");
  await expect(first.getByTestId("refund-order")).toHaveAttribute(
    "href",
    "/admin/transaksi/33333302-0000-4000-8000-000000000002",
  );
  await expect(page.getByTestId("refund-retry")).toHaveCount(1);

  await page.getByTestId("refund-filter-attention").click();
  await expect(page.getByTestId("refund-row")).toHaveCount(1);
  await page.getByTestId("refund-filter-all").click();
  await expect(page.getByTestId("refund-row")).toHaveCount(3);

  // The retry asks first; cancelling sends nothing.
  await page.getByTestId("refund-retry").click();
  const dialog = page.getByRole("dialog", { name: "Coba lagi refund ini?" });
  await expect(dialog).toContainText("40.000");
  await dialog.getByRole("button", { name: "Batal" }).click();
  expect(api.seen.some((s) => s.path.endsWith("/retry"))).toBe(false);

  await page.getByTestId("refund-retry").click();
  await page
    .getByRole("dialog", { name: "Coba lagi refund ini?" })
    .getByRole("button", { name: "Coba lagi" })
    .click();
  await expect(page.getByTestId("refund-retry")).toHaveCount(0);
  expect(api.seen.filter((s) => s.path.endsWith("/retry") && s.method === "POST")).toHaveLength(1);
  await expect(page.getByTestId("nav-refund-badge")).toHaveCount(0);
  await expect(page.getByTestId("more-refund-badge")).toHaveCount(0);
});

test("CORE-38 with nothing to handle there is no badge, and an empty list says so", async ({ page }) => {
  const api = new FakePitiApi();
  await open(page, api);
  await expect(page.getByTestId("refund-empty")).toBeVisible();
  await expect(page.getByTestId("nav-refund-badge")).toHaveCount(0);
});

test("CORE-38 the payout account asks for the password on 403 reauth_required and sends the same data again", async ({
  page,
}) => {
  const api = new FakePitiApi();
  await open(page, api);
  await page.getByTestId("reg-email").fill("rani@kopisenja.test");
  await page.getByTestId("reg-submit").click();
  await expect(page.getByTestId("piti-stepper")).toBeVisible();

  api.needPayoutReauth = true;
  await page.getByTestId("po-bank").fill("BCA");
  await page.getByTestId("po-number").fill("1234567890");
  await page.getByTestId("po-holder").fill("Rani Wulandari");
  await page.getByTestId("po-save").click();
  const dialog = page.getByRole("dialog");
  await dialog.locator("input[type=password]").fill(ACCOUNT.password);
  await dialog.getByRole("button", { name: /Lanjut|Konfirmasi|Masuk|Kirim|OK/ }).click();
  await expect(page.getByTestId("payout-masked")).toBeVisible();
  const puts = piti(api).filter((s) => s.path.endsWith("/payout-account"));
  expect(puts).toHaveLength(2);
  expect(puts[1]?.body).toEqual(puts[0]?.body);
});

test("CORE-38 own keys: the exact reason it is not active shows, and removing keys is said to remove the route", async ({
  page,
}) => {
  const api = new FakePitiApi();
  api.turnOn(PITI_OWN);
  api.ownProbe = {
    url_set: true,
    matches: false,
    secret_ok: false,
    message: "Alamat webhook di Piti belum sama.",
  };
  await open(page, api, OWN_PAGE);
  await page.getByTestId("own-api-key").fill("lbp_test_secretvalue1234");
  await page.getByTestId("own-secret").fill("whsec_topsecret");
  await page.getByTestId("own-save").click();
  await expect(page.getByTestId("own-status")).toHaveText("Belum aktif");
  await expect(page.getByTestId("check-key")).toHaveAttribute("data-ok", "true");
  await expect(page.getByTestId("check-url")).toHaveAttribute("data-ok", "false");
  await expect(page.getByTestId("check-secret")).toHaveAttribute("data-ok", "false");
  await expect(page.getByTestId("own-reason")).toContainText("Alamat webhook di Piti belum sama.");

  await page.goto(PAGE);
  await expect(page.getByTestId("route-removed-note")).toContainText("menghapus rute");
  await expect(page.getByTestId("route-reason").first()).toBeVisible();
});
