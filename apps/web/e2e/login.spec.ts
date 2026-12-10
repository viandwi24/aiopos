import { expect, test } from "@playwright/test";
import { ACCOUNT, BUSINESS_2, FakeCatalogApi } from "./fake-catalog-api";
import { chooseBusiness } from "./shell";

async function fresh(page: import("@playwright/test").Page, setup?: (api: FakeCatalogApi) => void) {
  const api = new FakeCatalogApi();
  api.signedIn = false;
  setup?.(api);
  await api.install(page);
  return api;
}

async function fillAndSubmit(page: import("@playwright/test").Page, login: string, password: string) {
  await page.getByLabel("Nomor HP atau email").fill(login);
  await page.getByLabel("Password").fill(password);
  await page.getByRole("button", { name: "Masuk" }).click();
}

test("an admin page without a session goes to the sign-in screen and comes back after", async ({ page }) => {
  const api = await fresh(page);
  await page.goto("/admin/produk");
  await expect(page).toHaveURL(/\/masuk\?next=%2Fadmin%2Fproduk/);

  await fillAndSubmit(page, ACCOUNT.login, ACCOUNT.password);
  await expect(page).toHaveURL(/\/admin\/produk$/);
  await expect(page.getByTestId("user-name")).toContainText(ACCOUNT.name);
  await expect(page.getByTestId("business-name")).toHaveText("Kopi Senja");

  const login = api.seen.find((s) => s.method === "POST" && s.path === "/auth/login");
  expect(login?.body).toEqual({ login: ACCOUNT.login, password: ACCOUNT.password });
});

test("empty fields are named before anything is sent", async ({ page }) => {
  const api = await fresh(page);
  await page.goto("/masuk");
  await page.getByRole("button", { name: "Masuk" }).click();
  await expect(page.getByText("Isi nomor HP atau email.")).toBeVisible();
  await expect(page.getByText("Isi password.")).toBeVisible();
  expect(api.seen.some((s) => s.path === "/auth/login")).toBe(false);
});

test("a wrong password says so, clears the password and keeps the person on the screen", async ({ page }) => {
  await fresh(page);
  await page.goto("/masuk");
  await fillAndSubmit(page, ACCOUNT.login, "salah-sekali");
  await expect(page.getByRole("alert")).toContainText("Nomor, email, atau password salah.");
  await expect(page.getByLabel("Password")).toHaveValue("");
  await expect(page).toHaveURL(/\/masuk$/);
});

test("too many tries shows how long to wait, read from Retry-After", async ({ page }) => {
  await fresh(page, (api) => {
    api.lockAfter = 0;
  });
  await page.goto("/masuk");
  await fillAndSubmit(page, ACCOUNT.login, ACCOUNT.password);
  await expect(page.getByRole("alert")).toContainText("Coba lagi dalam 10 menit.");
});

test("a next address that leaves the site is ignored after sign-in", async ({ page }) => {
  await fresh(page);
  await page.goto("/masuk?next=//evil.example/x");
  await fillAndSubmit(page, ACCOUNT.login, ACCOUNT.password);
  await expect(page).toHaveURL(/\/admin\/produk$/);
});

test("a next address with a tab inside is read like the browser reads it and ignored", async ({ page }) => {
  await fresh(page);
  await page.goto("/masuk?next=%2F%09%2Fevil.example");
  await fillAndSubmit(page, ACCOUNT.login, ACCOUNT.password);
  await expect(page).toHaveURL(/\/admin\/produk$/);
});

test("with two businesses the person switches and the page loads again for the new one", async ({ page }) => {
  const api = new FakeCatalogApi();
  api.businesses = [
    { id: "11111111-1111-4111-8111-111111111111", name: "Kopi Senja", role: "owner" },
    { id: BUSINESS_2, name: "Roti Pagi", role: "manager" },
  ];
  await api.install(page);
  await page.goto("/admin/produk");
  await expect(page.getByText("Belum ada produk")).toBeVisible();

  await chooseBusiness(page, BUSINESS_2);
  await expect
    .poll(() => api.seen.filter((s) => s.path === "/products" && s.method === "GET").length)
    .toBeGreaterThan(1);
  const last = api.seen.filter((s) => s.path === "/products" && s.method === "GET").at(-1);
  expect(last?.headers["x-business-id"]).toBe(BUSINESS_2);
});

test("signing out returns to the sign-in screen and the old address needs a new sign-in", async ({
  page,
}) => {
  const api = new FakeCatalogApi();
  await api.install(page);
  await page.goto("/admin/produk");
  await page.getByRole("button", { name: "Keluar" }).click();
  await expect(page).toHaveURL(/\/masuk$/);
  expect(api.seen.some((s) => s.method === "POST" && s.path === "/auth/logout")).toBe(true);

  await page.goto("/admin/produk");
  await expect(page).toHaveURL(/\/masuk\?next=/);
});

test("when the session check itself fails the screen says so and can retry", async ({ page }) => {
  const api = new FakeCatalogApi();
  await api.install(page);
  let calls = 0;
  await page.route("**/v1/auth/session", (route) => {
    calls += 1;
    if (calls === 1) return route.abort();
    return route.fallback();
  });
  await page.goto("/admin/produk");
  await expect(page.getByText("Sesi belum bisa diperiksa.")).toBeVisible();
  await page.getByRole("button", { name: "Coba lagi" }).click();
  await expect(page.getByTestId("user-name")).toContainText(ACCOUNT.name);
});

test("a next address that cannot be read at all goes to the first screen, not to an error", async ({
  page,
}) => {
  await fresh(page);
  await page.goto("/masuk?next=%2F%2F");
  await fillAndSubmit(page, ACCOUNT.login, ACCOUNT.password);
  await expect(page).toHaveURL(/\/admin\/produk$/);
  await expect(page.getByTestId("user-name")).toContainText(ACCOUNT.name);
});
