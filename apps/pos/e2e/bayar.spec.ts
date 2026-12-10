import { expect, type Page, test } from "@playwright/test";

// Cash payment (CORE-16) against the demo store (VITE_POS_DEMO=1). Takeaway has no service charge, so
// Nasi Goreng is Rp25.000 + 11% tax = Rp27.750.
test.use({ viewport: { width: 1366, height: 860 } });

const tile = (page: Page, name: string) => page.getByRole("button", { name: new RegExp(`^${name}`) });
const key = (page: Page, digits: string) => async () => {
  for (const d of digits) await page.locator(`[data-slot="numpad"] [data-key="${d}"]`).click();
};

async function ready(page: Page) {
  await page.goto("/kasir");
  await expect(page.getByTestId("receipt-number")).toHaveText(/^KMG-K\d+-\d{6}-\d{4}$/);
  await page.getByTestId("order-type-takeaway").click();
}

/** One order up to the amount screen; opens the shift with Rp200.000 the first time. */
async function toAmount(page: Page) {
  await tile(page, "Nasi Goreng").click();
  await expect(page.getByTestId("total")).toHaveText("Rp27.750");
  await page.getByTestId("pay").click();
  // Wait for whichever comes first: the shift dialog (a fresh shift) or the amount screen (shift already open).
  await page.getByTestId("opening-cash").or(page.getByTestId("pay-total")).first().waitFor();
  if (await page.getByTestId("opening-cash").isVisible()) {
    await key(page, "200000")();
    await expect(page.getByTestId("opening-cash")).toHaveText("Rp200.000");
    await page.locator('[data-key="submit"]').click();
  }
  await expect(page.getByTestId("pay-total")).toHaveText("Rp27.750");
}

test("product, Bayar, Uang pas: paid, no change", async ({ page }) => {
  await ready(page);
  await toAmount(page);
  await page.getByTestId("quick-exact").click();
  await expect(page.getByTestId("paid-total")).toHaveText("Rp27.750");
  await expect(page.getByTestId("paid-change")).toHaveText("Rp0");
  await page.getByTestId("new-order").click();
  await expect(page.getByTestId("total")).toHaveText("Rp0");
  await expect(page.getByTestId("cart-line")).toHaveCount(0);
});

test("with the shift open, the second sale is three taps", async ({ page }) => {
  await ready(page);
  await toAmount(page);
  await page.getByTestId("quick-exact").click();
  await page.getByTestId("new-order").click();
  await page.getByTestId("order-type-takeaway").click();

  await tile(page, "Es Teh").click(); // 1
  await page.getByTestId("pay").click(); // 2
  await expect(page.getByTestId("opening-cash")).toHaveCount(0); // no second shift
  await page.getByTestId("quick-exact").click(); // 3
  await expect(page.getByTestId("paid-change")).toHaveText("Rp0");
});

test("the quick amounts above Rp27.750, and a note pays with change", async ({ page }) => {
  await ready(page);
  await toAmount(page);
  await expect(page.getByTestId("quick-amount")).toHaveText(["Rp30.000", "Rp50.000", "Rp100.000"]);
  await page.getByTestId("quick-amount").nth(2).click();
  await expect(page.getByTestId("paid-tendered")).toHaveText("Rp100.000");
  await expect(page.getByTestId("paid-change")).toHaveText("Rp72.250");
});

test("a typed amount shows the change; less than the total cannot be paid", async ({ page }) => {
  await ready(page);
  await toAmount(page);
  await key(page, "20000")();
  await expect(page.getByTestId("short")).toHaveText("Kurang Rp7.750");
  await page.locator('[data-key="submit"]').click();
  await expect(page.getByTestId("pay-error")).toBeVisible();
  await expect(page.getByTestId("paid-total")).toHaveCount(0);

  await page.locator('[data-key="back"]').click();
  await page.locator('[data-key="back"]').click();
  await page.locator('[data-key="back"]').click();
  await page.locator('[data-key="back"]').click();
  await page.locator('[data-key="back"]').click();
  await key(page, "50000")();
  await expect(page.getByTestId("change-preview")).toHaveText("Rp22.250");
  await page.locator('[data-key="submit"]').click();
  await expect(page.getByTestId("paid-change")).toHaveText("Rp22.250");
});

test("going back from the amount screen keeps the order", async ({ page }) => {
  await ready(page);
  await toAmount(page);
  await page.getByRole("button", { name: "Kembali ke pesanan" }).click();
  await expect(page.getByTestId("cart-line")).toHaveCount(1);
  await expect(page.getByTestId("total")).toHaveText("Rp27.750");
});

test("after closing and reopening on the paid screen, the shift is open and the cart is new", async ({
  page,
  context,
}) => {
  await ready(page);
  await toAmount(page);
  await page.getByTestId("quick-exact").click();
  await expect(page.getByTestId("paid-total")).toBeVisible();
  await page.close();

  const again = await context.newPage();
  await again.goto("/kasir");
  await expect(again.getByTestId("receipt-number")).toHaveText(/-0002$/);
  await expect(again.getByTestId("cart-line")).toHaveCount(0);
  await again.getByTestId("order-type-takeaway").click();
  await tile(again, "Es Teh").click();
  await again.getByTestId("pay").click();
  await expect(again.getByTestId("opening-cash")).toHaveCount(0);
  await expect(again.getByTestId("pay-total")).toBeVisible();
});

test("payment works with no network", async ({ page, context }) => {
  await ready(page);
  await context.setOffline(true);
  await toAmount(page);
  await page.getByTestId("quick-exact").click();
  await expect(page.getByTestId("paid-total")).toHaveText("Rp27.750");
});

test("a fresh device that goes offline right after first render still opens Pay and completes a cash sale", async ({
  page,
  context,
}) => {
  // No wait for the service worker: Pay and the opening-cash step are in the first load, not fetched on first tap.
  await ready(page);
  await context.setOffline(true);
  await toAmount(page);
  await page.getByTestId("quick-exact").click();
  await expect(page.getByTestId("paid-total")).toHaveText("Rp27.750");
});
