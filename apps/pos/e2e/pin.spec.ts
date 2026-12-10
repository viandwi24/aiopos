import { expect, type Page, test } from "@playwright/test";

// Switching cashier and the PIN screen (CORE-05, CORE-06) against the demo store (VITE_POS_DEMO=1).
// The demo cashiers and their PINs are FAKE and exist only in the demo build: Sari 1234, Budi 5678.
test.use({ viewport: { width: 1366, height: 860 } });

const RECEIPT = /^KMG-K\d+-\d{6}-\d{4}$/;
const tile = (page: Page, name: string) => page.getByRole("button", { name: new RegExp(`^${name}`) });
const who = (page: Page) => page.getByTestId("cashier-name");
const staff = (page: Page, name: string) => page.getByTestId("pin-staff").filter({ hasText: name });

async function ready(page: Page) {
  await page.goto("/kasir");
  await expect(page.getByTestId("receipt-number")).toHaveText(RECEIPT);
}

async function pin(page: Page, digits: string) {
  for (const d of digits) await page.locator(`[data-slot="numpad"] [data-key="${d}"]`).click();
}

test("the name is on the cashier screen; two taps and the PIN switch cashier, the order stays", async ({
  page,
}) => {
  await ready(page);
  await expect(who(page)).toContainText("Kasir Sari");
  await tile(page, "Nasi Goreng").click();
  await expect(page.getByTestId("cart-line")).toHaveCount(1);
  const number = await page.getByTestId("receipt-number").textContent();

  await who(page).click(); // tap 1: the name opens the PIN screen
  await expect(page.getByRole("dialog")).toBeVisible();
  await staff(page, "Budi").click(); // tap 2: pick the name
  await expect(page.getByTestId("pin-who")).toHaveText("PIN Budi");
  await pin(page, "5678"); // then the PIN; the last digit checks it

  await expect(page.getByRole("dialog")).toHaveCount(0);
  await expect(who(page)).toContainText("Kasir Budi");
  await expect(page.getByTestId("cart-line")).toHaveCount(1);
  await expect(page.getByTestId("receipt-number")).toHaveText(number ?? "");

  // It is saved: after a reload the new cashier is still in and the order is still there.
  await page.reload();
  await expect(who(page)).toContainText("Kasir Budi");
  await expect(page.getByTestId("cart-line")).toHaveCount(1);
});

test("a wrong PIN says how many tries are left and keeps the old cashier", async ({ page }) => {
  await ready(page);
  await who(page).click();
  await staff(page, "Budi").click();
  await pin(page, "0000");
  await expect(page.getByTestId("pin-error")).toHaveText("PIN salah. Sisa 4 kali coba.");
  await expect(page.getByTestId("pin-dots")).toHaveCount(1);
  await pin(page, "1111");
  await expect(page.getByTestId("pin-error")).toHaveText("PIN salah. Sisa 3 kali coba.");
  await page.getByTestId("pin-back").click();
  await page.getByRole("button", { name: "Batal" }).click();
  await expect(who(page)).toContainText("Kasir Sari");
});

test("five wrong PINs lock that person for five minutes, on this device, also after a reload", async ({
  page,
}) => {
  await ready(page);
  await who(page).click();
  await staff(page, "Budi").click();
  for (let i = 0; i < 5; i++) await pin(page, "0000");
  await expect(page.getByTestId("pin-error")).toHaveText("PIN salah 5 kali. Coba lagi dalam 5 menit.");
  // Back at the names, Budi shows the lock and the right PIN is not accepted.
  await expect(staff(page, "Budi")).toContainText(/\d:\d\d/);
  await staff(page, "Budi").click();
  await expect(page.getByTestId("pin-locked")).toContainText("Budi masih terkunci");
  await expect(page.locator('[data-slot="numpad"] [data-key="5"]')).toBeDisabled();

  await page.reload();
  await who(page).click();
  await expect(staff(page, "Budi")).toContainText(/\d:\d\d/);
  // Another person is not affected.
  await staff(page, "Sari").click();
  await pin(page, "1234");
  await expect(page.getByRole("dialog")).toHaveCount(0);
  await expect(who(page)).toContainText("Kasir Sari");
});

test("ten idle minutes lock the screen with their own message; the PIN brings the order back", async ({
  page,
}) => {
  await page.clock.install();
  await ready(page);
  await tile(page, "Es Teh").click();
  await expect(page.getByTestId("cart-line")).toHaveCount(1);

  await page.clock.fastForward("10:05");
  await expect(page.getByTestId("pin-page")).toBeVisible();
  await expect(page.getByTestId("pin-reason")).toHaveText(
    "Layar terkunci karena tidak dipakai. Masukkan PIN.",
  );
  await expect(page.getByTestId("cart-line")).toHaveCount(0); // not shown while locked

  // The lock survives a reload.
  await page.reload();
  await expect(page.getByTestId("pin-reason")).toContainText("Layar terkunci karena tidak dipakai");

  await staff(page, "Sari").click();
  await pin(page, "1234");
  await expect(page.getByTestId("receipt-number")).toHaveText(RECEIPT);
  await expect(page.getByTestId("cart-line")).toHaveCount(1);
});

test("a touch inside the ten minutes keeps the screen open", async ({ page }) => {
  await page.clock.install();
  await ready(page);
  await page.clock.fastForward("09:00");
  await page.getByTestId("search").click();
  await page.clock.fastForward("09:00");
  await expect(page.getByTestId("receipt-number")).toHaveText(RECEIPT);
  await expect(page.getByTestId("pin-page")).toHaveCount(0);
});
