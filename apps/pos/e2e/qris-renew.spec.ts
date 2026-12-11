import { expect, test } from "@playwright/test";
import { completes, fakeServer, pair, pin, staffBtn } from "./fake-api";

// CORE-38: a Piti QR dies in minutes while the bill (the sale window) lasts 15. The pay screen counts down to the QR's
// own expiry, says "QR kedaluwarsa" with a "Perbarui QR" button when it dies, and the same bill is paid with the new
// code. The QR lifetime is kept to a few seconds with the fake server (`qrTtlMs`).
test.use({ viewport: { width: 1366, height: 860 } });

async function toQris(page: import("@playwright/test").Page) {
  await staffBtn(page, "Sari").click();
  await pin(page, "4821");
  await page.getByRole("button", { name: /^Nasi Goreng/ }).click();
  await page.getByTestId("pay").click();
  await page.getByTestId("opening-cash").or(page.getByTestId("pay-total")).first().waitFor();
  if (await page.getByTestId("opening-cash").isVisible()) {
    for (const d of "200000") await page.locator(`[data-slot="numpad"] [data-key="${d}"]`).click();
    await page.locator('[data-key="submit"]').click();
  }
  await page.getByRole("radio", { name: "QRIS" }).click();
  await page.getByTestId("qris-create").click();
}

test("the QR expires inside the open bill, is renewed on the same bill, and paying it completes the sale", async ({
  page,
}) => {
  const server = await fakeServer(page, { qris: true });
  server.qrTtlMs = 4_000;
  await pair(page);
  await toQris(page);

  await expect(page.getByTestId("qris-qr")).toBeVisible();
  const first = await page.getByTestId("qris-qr").getAttribute("aria-label");
  expect(first).toContain("25.000");
  // The countdown is the QR's, a few seconds, not the 15 minutes of the bill.
  await expect(page.getByTestId("qris-countdown")).toContainText(/Berlaku 0:0\d lagi/);

  await expect(page.getByTestId("qris-qr-expired")).toBeVisible({ timeout: 10_000 });
  await expect(page.getByTestId("qris-qr-expired")).toContainText("QR kedaluwarsa");
  await expect(page.getByTestId("qris-qr")).toHaveCount(0);
  await expect(page.getByTestId("qris-countdown")).toContainText(/Tagihan terbuka 1\d:\d\d lagi/);

  server.qrTtlMs = 10 * 60_000;
  await page.getByTestId("qris-renew").click();
  await expect(page.getByTestId("qris-qr")).toBeVisible();
  await expect(page.getByTestId("qris-qr-expired")).toHaveCount(0);
  expect(server.renews).toBe(1);
  expect(server.intents.size).toBe(1);
  await expect(page.getByTestId("qris-countdown")).toContainText(/Berlaku (9|10):\d\d lagi/);

  server.pay([...server.intents.keys()][0] as string);
  await expect(page.getByTestId("paid-total")).toBeVisible({ timeout: 10_000 });
  await expect.poll(() => completes(server).length).toBe(1);
  const sale = completes(server)[0] as unknown as { payload: { payments: Array<Record<string, unknown>> } };
  expect(sale.payload.payments[0]).toMatchObject({ method_code: "qris", amount: 25_000 });
});

test("a provider without qr_expires_at counts down the bill and never shows 'QR kedaluwarsa'", async ({
  page,
}) => {
  const server = await fakeServer(page, { qris: true });
  await pair(page);
  await toQris(page);
  await expect(page.getByTestId("qris-qr")).toBeVisible();
  await expect(page.getByTestId("qris-countdown")).toContainText(/Berlaku 1[45]:\d\d lagi/);
  await expect(page.getByTestId("qris-qr-expired")).toHaveCount(0);
  expect(server.renews).toBe(0);
});

test("a QRIS bill refused because the account is not ready says what to do, not just 'refused'", async ({
  page,
}) => {
  const server = await fakeServer(page, { qris: true });
  server.createFail = { status: 422, code: "payment_account_not_ready" };
  await pair(page);
  await toQris(page);
  await expect(page.getByTestId("qris-failed")).toContainText("Lainnya > Pembayaran digital");
  await expect(page.getByTestId("qris-failed")).toContainText("pilih metode lain");
  // Cash is still there.
  await expect(page.getByRole("radio", { name: "Tunai" })).toBeEnabled();
});
