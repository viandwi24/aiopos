import { expect, type Page, test } from "@playwright/test";
import { ACCOUNT } from "./fake-catalog-api";
import { FakeStaffApi, SELF, STAFF_OUTLET, STAFF_OUTLET_2 } from "./fake-staff-api";

async function open(page: Page, api: FakeStaffApi) {
  await api.install(page);
  await page.goto("/admin/staf");
}

function row(page: Page, name: string) {
  return page.getByTestId("staff-row").filter({ hasText: name });
}

/** The PIN and "Ulangi PIN" fields of whatever dialog or sheet is open. */
function pins(page: Page, title: string) {
  const dialog = page.getByRole("dialog", { name: title });
  return {
    dialog,
    pin: dialog.locator("input[type=password]").nth(0),
    again: dialog.locator("input[type=password]").nth(1),
  };
}

const changes = (api: FakeStaffApi) =>
  api.seen.filter((s) => s.path.startsWith("/staff") && s.method !== "GET");

test("the list shows owner first, then role and name, with outlets and whether a PIN is set", async ({
  page,
}) => {
  const api = new FakeStaffApi();
  api.addPerson("Wati", "cashier");
  api.addPerson("Budi", "manager", "123456", { all_outlets: false, outlet_ids: [STAFF_OUTLET] });
  api.addPerson("Tanpa PIN", "cashier", null);
  await open(page, api);

  const rows = page.getByTestId("staff-row");
  await expect(rows).toHaveCount(4);
  await expect(rows.nth(0)).toContainText("Rani");
  await expect(rows.nth(0)).toContainText("Pemilik");
  await expect(rows.nth(1)).toContainText("Budi");
  await expect(row(page, "Budi")).toContainText("Kemang");
  await expect(row(page, "Wati")).toContainText("Semua outlet");
  await expect(row(page, "Wati")).toContainText("Sudah diatur");
  await expect(row(page, "Tanpa PIN")).toContainText("Belum diatur");
});

test("adding a cashier sends the id as the idempotency key and the PIN once, and never shows the PIN", async ({
  page,
}) => {
  const api = new FakeStaffApi();
  await open(page, api);
  await page.getByRole("button", { name: "Tambah staf" }).click();
  const { dialog, pin, again } = pins(page, "Tambah staf");
  await dialog.getByRole("textbox", { name: /^Nama/ }).fill("  Sari  ");
  await pin.fill("4821");
  await again.fill("4821");
  await dialog.getByRole("button", { name: "Simpan" }).click();

  await expect(row(page, "Sari")).toContainText("Kasir");
  await expect(row(page, "Sari")).toContainText("Sudah diatur");
  const post = changes(api).find((s) => s.method === "POST");
  expect(post?.body).toMatchObject({ display_name: "Sari", role: "cashier", pin: "4821", all_outlets: true });
  expect(post?.headers["idempotency-key"]).toBe((post?.body as { id: string } | undefined)?.id);
  expect(post?.headers["x-csrf-token"]).toBe("csrf-test");
  expect(post?.headers["x-business-id"]).toBeTruthy();
  await expect(page.locator("body")).not.toContainText("4821");
});

test("a PIN of the wrong length for the role, or two PINs that differ, are refused before any request", async ({
  page,
}) => {
  const api = new FakeStaffApi();
  await open(page, api);
  await page.getByRole("button", { name: "Tambah staf" }).click();
  const { dialog, pin, again } = pins(page, "Tambah staf");
  await dialog.getByRole("textbox", { name: /^Nama/ }).fill("Budi");
  await dialog.getByLabel("Peran").selectOption("manager");
  await pin.fill("1234");
  await again.fill("1234");
  await dialog.getByRole("button", { name: "Simpan" }).click();
  await expect(dialog.getByText("PIN harus 6 angka untuk peran ini.")).toBeVisible();

  await pin.fill("123456");
  await again.fill("123457");
  await dialog.getByRole("button", { name: "Simpan" }).click();
  await expect(dialog.getByText("Kedua PIN harus sama.")).toBeVisible();
  expect(changes(api)).toHaveLength(0);
});

test("a PIN that another person already uses is refused by the server and the form stays open", async ({
  page,
}) => {
  const api = new FakeStaffApi();
  api.addPerson("Wati", "cashier", "4821");
  await open(page, api);
  await page.getByRole("button", { name: "Tambah staf" }).click();
  const { dialog, pin, again } = pins(page, "Tambah staf");
  await dialog.getByRole("textbox", { name: /^Nama/ }).fill("Sari");
  await pin.fill("4821");
  await again.fill("4821");
  await dialog.getByRole("button", { name: "Simpan" }).click();

  await expect(dialog.getByRole("alert")).toContainText("PIN ini sudah dipakai staf lain");
  await expect(row(page, "Sari")).toHaveCount(0);
  await pin.fill("4822");
  await again.fill("4822");
  await dialog.getByRole("button", { name: "Simpan" }).click();
  await expect(row(page, "Sari")).toBeVisible();
  // The server keeps its refusal under the key, so the second try is a new request with a new key, and one person.
  await expect(row(page, "Sari")).toHaveCount(1);
  const posts = changes(api).filter((s) => s.method === "POST");
  expect(posts).toHaveLength(2);
  expect(posts[1].headers["idempotency-key"]).not.toBe(posts[0].headers["idempotency-key"]);
});

test("after a server error the same Save is sent again with the same key, and only one person is made", async ({
  page,
}) => {
  const api = new FakeStaffApi();
  await open(page, api);
  await page.getByRole("button", { name: "Tambah staf" }).click();
  const { dialog, pin, again } = pins(page, "Tambah staf");
  await dialog.getByRole("textbox", { name: /^Nama/ }).fill("Sari");
  await pin.fill("4821");
  await again.fill("4821");
  api.failNext = { status: 503, code: "unavailable" };
  await dialog.getByRole("button", { name: "Simpan" }).click();
  await expect(dialog.getByRole("alert")).toBeVisible();
  await dialog.getByRole("button", { name: "Simpan" }).click();
  await expect(row(page, "Sari")).toHaveCount(1);
  const posts = changes(api).filter((s) => s.method === "POST");
  expect(posts).toHaveLength(2);
  expect(posts[1].headers["idempotency-key"]).toBe(posts[0].headers["idempotency-key"]);
});

test("changing only the name sends only the name", async ({ page }) => {
  const api = new FakeStaffApi();
  api.addPerson("Wati", "cashier");
  await open(page, api);
  await page.getByRole("button", { name: "Ubah Wati" }).click();
  const dialog = page.getByRole("dialog", { name: "Ubah Wati" });
  await expect(dialog.locator("input[type=password]")).toHaveCount(0);
  await dialog.getByRole("textbox", { name: /^Nama/ }).fill("Wati S.");
  await dialog.getByRole("button", { name: "Simpan" }).click();

  await expect(row(page, "Wati S.")).toBeVisible();
  expect(changes(api)).toHaveLength(1);
  expect(changes(api)[0].body).toEqual({ display_name: "Wati S." });
});

test("saving with nothing changed closes the sheet without a request", async ({ page }) => {
  const api = new FakeStaffApi();
  api.addPerson("Wati", "cashier");
  await open(page, api);
  await page.getByRole("button", { name: "Ubah Wati" }).click();
  await page.getByRole("dialog", { name: "Ubah Wati" }).getByRole("button", { name: "Simpan" }).click();
  await expect(page.getByRole("dialog")).toHaveCount(0);
  expect(changes(api)).toHaveLength(0);
});

test("a cashier made manager must get a new 6-digit PIN, sent together with the role", async ({ page }) => {
  const api = new FakeStaffApi();
  api.addPerson("Wati", "cashier");
  await open(page, api);
  await page.getByRole("button", { name: "Ubah Wati" }).click();
  const { dialog, pin, again } = pins(page, "Ubah Wati");
  await dialog.getByLabel("Peran").selectOption("manager");
  await expect(pin).toBeVisible();
  await dialog.getByRole("button", { name: "Simpan" }).click();
  await expect(dialog.getByText("PIN wajib diisi.")).toBeVisible();
  expect(changes(api)).toHaveLength(0);

  await pin.fill("246810");
  await again.fill("246810");
  await dialog.getByRole("button", { name: "Simpan" }).click();
  await expect(row(page, "Wati")).toContainText("Manajer");
  expect(changes(api)[0].body).toEqual({ role: "manager", pin: "246810" });
});

test("access can be limited to chosen outlets, and at least one must be chosen", async ({ page }) => {
  const api = new FakeStaffApi();
  api.addPerson("Wati", "cashier");
  await open(page, api);
  await page.getByRole("button", { name: "Ubah Wati" }).click();
  const dialog = page.getByRole("dialog", { name: "Ubah Wati" });
  await dialog.getByLabel("Semua outlet, termasuk yang dibuat nanti").uncheck();
  await dialog.getByRole("button", { name: "Simpan" }).click();
  await expect(dialog.getByText("Pilih minimal satu outlet")).toBeVisible();
  expect(changes(api)).toHaveLength(0);

  await dialog.getByLabel("Senopati").check();
  await dialog.getByRole("button", { name: "Simpan" }).click();
  await expect(row(page, "Wati")).toContainText("Senopati");
  expect(changes(api)[0].body).toEqual({ all_outlets: false, outlet_ids: [STAFF_OUTLET_2] });
});

test("resetting a PIN sends only the PIN, asks for it twice and never shows it", async ({ page }) => {
  const api = new FakeStaffApi();
  const wati = api.addPerson("Wati", "cashier", "1111");
  await open(page, api);
  await page.getByRole("button", { name: "Atur PIN Wati" }).click();
  const { dialog, pin, again } = pins(page, "Atur PIN Wati");
  await pin.fill("2222");
  await again.fill("2223");
  await dialog.getByRole("button", { name: "Simpan PIN" }).click();
  await expect(dialog.getByText("Kedua PIN harus sama.")).toBeVisible();
  expect(changes(api)).toHaveLength(0);

  await again.fill("2222");
  await dialog.getByRole("button", { name: "Simpan PIN" }).click();
  await expect(page.getByRole("dialog")).toHaveCount(0);
  expect(changes(api)[0].body).toEqual({ pin: "2222" });
  expect(api.pinOf(wati.id)).toBe("2222");
  await expect(page.locator("body")).not.toContainText("2222");
});

test("deactivating asks first, then the person shows as inactive without a PIN; activating needs a new PIN", async ({
  page,
}) => {
  const api = new FakeStaffApi();
  const wati = api.addPerson("Wati", "cashier", "1111");
  await open(page, api);
  await page.getByRole("button", { name: "Nonaktifkan Wati" }).click();
  const confirm = page.getByRole("dialog", { name: "Nonaktifkan Wati?" });
  await expect(confirm).toContainText("PIN dihapus");
  expect(changes(api)).toHaveLength(0);
  await confirm.getByRole("button", { name: "Nonaktifkan" }).click();

  await expect(row(page, "Wati")).toContainText("Nonaktif");
  await expect(row(page, "Wati")).toContainText("Belum diatur");
  expect(changes(api)[0].body).toEqual({ status: "disabled" });
  expect(api.pinOf(wati.id)).toBeUndefined();

  await page.getByRole("button", { name: "Aktifkan Wati" }).click();
  const { dialog, pin, again } = pins(page, "Aktifkan Wati");
  await pin.fill("3333");
  await again.fill("3333");
  await dialog.getByRole("button", { name: "Aktifkan" }).click();
  await expect(row(page, "Wati")).toContainText("Aktif");
  await expect(row(page, "Wati")).toContainText("Sudah diatur");
  expect(changes(api)[1].body).toEqual({ status: "active", pin: "3333" });
});

test("the server's refusals to disable the last owner or oneself are shown in plain words", async ({
  page,
}) => {
  const api = new FakeStaffApi();
  api.addPerson("Dewi", "owner", null);
  await open(page, api);
  await page.getByRole("button", { name: "Nonaktifkan Rani" }).click();
  const confirm = page.getByRole("dialog", { name: "Nonaktifkan Rani?" });
  await confirm.getByRole("button", { name: "Nonaktifkan" }).click();
  await expect(confirm.getByRole("alert")).toContainText("Anda tidak bisa menonaktifkan diri sendiri");
  await expect(row(page, "Rani")).toContainText("Aktif");

  // Someone else is the only owner.
  const other = new FakeStaffApi();
  other.people = other.people.filter((p) => p.id !== SELF);
  other.addPerson("Dewi", "owner", null);
  await page.unrouteAll();
  await open(page, other);
  await page.getByRole("button", { name: "Nonaktifkan Dewi" }).click();
  const dialog = page.getByRole("dialog", { name: "Nonaktifkan Dewi?" });
  await dialog.getByRole("button", { name: "Nonaktifkan" }).click();
  await expect(dialog.getByRole("alert")).toContainText("Pemilik terakhir tidak bisa dinonaktifkan");
});

test("when the password was typed over 15 minutes ago it is asked again, and the same save then goes through once", async ({
  page,
}) => {
  const api = new FakeStaffApi();
  api.needReauth = true;
  await open(page, api);
  await page.getByRole("button", { name: "Tambah staf" }).click();
  const { dialog, pin, again } = pins(page, "Tambah staf");
  await dialog.getByRole("textbox", { name: /^Nama/ }).fill("Sari");
  await pin.fill("4821");
  await again.fill("4821");
  await dialog.getByRole("button", { name: "Simpan" }).click();

  const ask = page.getByRole("dialog", { name: "Masukkan password lagi" });
  await expect(ask).toBeVisible();
  await ask.getByLabel("Password").fill("salah-sekali");
  await ask.getByRole("button", { name: "Lanjutkan" }).click();
  await expect(ask.getByRole("alert")).toContainText("Password salah");
  await ask.getByLabel("Password").fill(ACCOUNT.password);
  await ask.getByRole("button", { name: "Lanjutkan" }).click();

  await expect(row(page, "Sari")).toBeVisible();
  const posts = changes(api).filter((s) => s.method === "POST" && s.path === "/staff");
  expect(posts).toHaveLength(2);
  expect(posts[1].body).toEqual(posts[0].body);
  expect(posts[1].headers["idempotency-key"]).toBe(posts[0].headers["idempotency-key"]);
});

test("giving up the password prompt leaves the form open with a clear message and nothing saved", async ({
  page,
}) => {
  const api = new FakeStaffApi();
  api.needReauth = true;
  api.addPerson("Wati", "cashier");
  await open(page, api);
  await page.getByRole("button", { name: "Nonaktifkan Wati" }).click();
  await page
    .getByRole("dialog", { name: "Nonaktifkan Wati?" })
    .getByRole("button", { name: "Nonaktifkan" })
    .click();
  await page
    .getByRole("dialog", { name: "Masukkan password lagi" })
    .getByRole("button", { name: "Batal" })
    .click();

  const confirm = page.getByRole("dialog", { name: "Nonaktifkan Wati?" });
  await expect(confirm.getByRole("alert")).toContainText("Perlu password");
  await expect(row(page, "Wati")).toContainText("Aktif");
});

test("a slow first answer still fills the list, and the staff link is in the menu", async ({ page }) => {
  const api = new FakeStaffApi();
  api.staffDelayMs = 800;
  api.addPerson("Wati", "cashier");
  await open(page, api);
  await expect(page.getByRole("status", { name: "Memuat staf…" })).toBeVisible();
  await expect(row(page, "Wati")).toBeVisible();
  await expect(page.getByRole("link", { name: "Staf" })).toHaveAttribute("aria-current", "page");
  // Only the page we are on is marked; the summary link is for /admin alone.
  await expect(page.getByRole("link", { name: "Ringkasan" })).not.toHaveAttribute("aria-current", "page");
});
