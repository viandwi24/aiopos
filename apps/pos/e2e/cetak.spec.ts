import { expect, type Page, test } from "@playwright/test";

// Receipt and cash drawer after a cash payment (CORE-21), against the demo store and the demo printer
// (VITE_POS_DEMO=1). Nasi Goreng takeaway is Rp27.750.
test.use({ viewport: { width: 1366, height: 860 } });

const tile = (page: Page, name: string) => page.getByRole("button", { name: new RegExp(`^${name}`) });

async function toAmount(page: Page, opts: { printerOff?: boolean } = {}) {
  await page.goto("/kasir");
  await expect(page.getByTestId("receipt-number")).toHaveText(/^KMG-K\d+-\d{6}-\d{4}$/);
  await page.getByTestId("order-type-takeaway").click();
  // The simulated printer sits in the header, behind the payment dialog: switch it before Bayar.
  if (opts.printerOff) await page.getByTestId("demo-printer-toggle").click();
  await tile(page, "Nasi Goreng").click();
  await page.getByTestId("pay").click();
  // Wait for whichever comes first: the shift dialog (a fresh shift) or the amount screen (shift already open).
  await page.getByTestId("opening-cash").or(page.getByTestId("pay-total")).first().waitFor();
  if (await page.getByTestId("opening-cash").isVisible()) {
    for (const d of "200000") await page.locator(`[data-slot="numpad"] [data-key="${d}"]`).click();
    await page.locator('[data-key="submit"]').click();
  }
  await expect(page.getByTestId("pay-total")).toHaveText("Rp27.750");
}

test("cash payment prints the receipt and opens the drawer once", async ({ page }) => {
  await toAmount(page);
  await page.getByTestId("quick-amount").nth(2).click();
  await expect(page.getByTestId("print-done")).toHaveText("Struk tercetak.");
  await expect(page.getByTestId("drawer-expired")).toHaveCount(0);
  await page.getByTestId("new-order").click();
  await expect(page.getByTestId("demo-drawer")).toHaveText("Laci dibuka 1×");

  await page.getByTestId("demo-printer-show").click();
  const text = page.getByTestId("demo-printer-text");
  await expect(text).toContainText("Nasi Goreng");
  await expect(text).toContainText("Rp27.750");
  await expect(text).toContainText("Rp100.000");
  await expect(text).toContainText("Rp72.250");
});

test("printer off: the sale is saved, the receipt waits, Ulangi does nothing until the printer is back", async ({
  page,
}) => {
  await toAmount(page, { printerOff: true });
  await page.getByTestId("quick-exact").click();
  await expect(page.getByTestId("paid-total")).toHaveText("Rp27.750"); // the sale is not held back
  await expect(page.getByTestId("print-failed")).toContainText("Struk belum tercetak");
  await expect(page.getByTestId("drawer-expired")).toHaveCount(0); // still inside the minute: Ulangi can open it

  await page.getByTestId("print-retry").click(); // still off: it stays waiting, nothing is lost
  await expect(page.getByTestId("print-failed")).toBeVisible();
  await expect(page.getByTestId("print-done")).toHaveCount(0);
});

test("a waiting receipt shows in the banner on the next order, and Ulangi prints it and opens the drawer", async ({
  page,
}) => {
  await toAmount(page, { printerOff: true });
  await page.getByTestId("quick-exact").click();
  await expect(page.getByTestId("print-failed")).toBeVisible();
  await page.getByTestId("new-order").click();
  await expect(page.getByTestId("print-banner")).toContainText("1 struk belum tercetak");

  await page.getByTestId("demo-printer-toggle").click(); // printer back on
  await page.getByTestId("print-banner-retry").click();
  await expect(page.getByTestId("print-banner")).toHaveCount(0);
  await expect(page.getByTestId("demo-drawer")).toHaveText("Laci dibuka 1×"); // within the minute
  await page.getByTestId("demo-printer-show").click();
  await expect(page.getByTestId("demo-printer-text")).toContainText("Nasi Goreng");
});

test("printer back after a minute: the receipt prints, the cashier is told to open the drawer by hand", async ({
  page,
}) => {
  await page.clock.install();
  await toAmount(page, { printerOff: true });
  await page.getByTestId("quick-exact").click();
  await expect(page.getByTestId("print-failed")).toBeVisible();
  await page.clock.fastForward(61_000);
  await page.getByTestId("print-retry").click(); // the printer is still off: the pulse is dropped now
  await expect(page.getByTestId("drawer-expired")).toHaveText("Laci tidak terbuka otomatis, buka manual.");
  await page.getByTestId("new-order").click();
  await page.getByTestId("demo-printer-toggle").click(); // printer back on
  await page.getByTestId("print-banner-retry").click();
  await expect(page.getByTestId("print-banner")).toHaveCount(0);
  await expect(page.getByTestId("demo-drawer")).toHaveText("Laci dibuka 0×");
});
