import { type Browser, expect, type Page, test } from "@playwright/test";

// The cashier screen (CORE-11) against the demo store (VITE_POS_DEMO=1, see playwright.config.ts).
test.use({ viewport: { width: 1366, height: 860 } });

const RECEIPT = /^KMG-K\d+-\d{6}-\d{4}$/;

const tile = (page: Page, name: string) => page.getByRole("button", { name: new RegExp(`^${name}`) });
const lines = (page: Page) => page.getByTestId("cart-line");

async function ready(page: Page, query = "") {
  await page.goto(`/kasir${query}`);
  await expect(page.getByTestId("receipt-number")).toHaveText(RECEIPT);
}

/**
 * Type like a barcode scanner. The app tells a scan from a person by speed (every key within 100 ms of the last), and
 * one CDP round trip per key from `keyboard.type` can pass that under CPU load, so the whole burst is dispatched inside
 * the page in one task. The text also lands in a focused input, as a real scanner's would.
 */
async function scan(page: Page, code: string) {
  await page.evaluate(async (text) => {
    const target = document.activeElement ?? document.body;
    const send = (key: string) =>
      target.dispatchEvent(new KeyboardEvent("keydown", { key, bubbles: true, cancelable: true }));
    for (const ch of text) {
      send(ch);
      if (target instanceof HTMLInputElement) {
        target.value += ch;
        target.dispatchEvent(new Event("input", { bubbles: true }));
      }
    }
    await new Promise((resolve) => setTimeout(resolve, 0)); // let the page apply the typed text, as between real keys
    send("Enter");
  }, code);
}

test("one tap on a product puts it in the order, a second tap makes it 2", async ({ page }) => {
  await ready(page);
  await tile(page, "Nasi Goreng").click();
  await expect(lines(page)).toHaveCount(1);
  await expect(page.getByTestId("line-total")).toHaveText("Rp25.000");
  await tile(page, "Nasi Goreng").click();
  await expect(lines(page)).toHaveCount(1);
  await expect(page.getByTestId("line-qty")).toHaveText("2");
  await expect(page.getByTestId("subtotal")).toHaveText("Rp50.000");
});

test("totals follow the order type: service charge only for dine in", async ({ page }) => {
  await ready(page);
  await tile(page, "Nasi Goreng").click();
  // 25.000 + 5% service 1.250 + 11% tax on 25.000 = 2.750 (service is outside the tax base)
  await expect(page.getByTestId("total")).toHaveText("Rp29.000");
  await page.getByTestId("order-type-takeaway").click();
  await expect(page.getByTestId("total")).toHaveText("Rp27.750");
});

test("search and category narrow the grid", async ({ page }) => {
  await ready(page);
  await page.getByTestId("search").fill("teh");
  await expect(page.getByTestId("product-tile")).toHaveCount(1);
  await page.getByTestId("search").fill("zzz");
  await expect(page.getByText("Tidak ada produk yang cocok dengan “zzz”.")).toBeVisible();
  await page.getByTestId("search").fill("");
  await page.getByRole("tab", { name: /^Minuman/ }).click();
  await expect(page.getByTestId("product-tile")).toHaveCount(3);
});

test("a product with variants asks which one", async ({ page }) => {
  await ready(page);
  await tile(page, "Kopi Susu").click();
  await page.getByRole("button", { name: /Dingin/ }).click();
  await expect(lines(page)).toHaveCount(1);
  await expect(page.getByTestId("line-total")).toHaveText("Rp22.000");
});

test("quantity can be set with a decimal for weighed goods", async ({ page }) => {
  await ready(page);
  await tile(page, "Roti Bakar").click();
  await page.getByTestId("line-qty").click();
  await page.getByLabel("Jumlah", { exact: true }).fill("1,5");
  // The cart also has a "Simpan" (save as open bill), so scope the click to the quantity dialog.
  await page.getByRole("dialog").getByRole("button", { name: "Simpan" }).click();
  await expect(page.getByTestId("line-qty")).toHaveText("1,5");
  await expect(page.getByTestId("subtotal")).toHaveText("Rp22.500");
});

test("force-closing the app brings the cart back", async ({ page, context }) => {
  await ready(page);
  await tile(page, "Nasi Goreng").click();
  await tile(page, "Nasi Goreng").click();
  await tile(page, "Es Teh").click();
  const number = await page.getByTestId("receipt-number").textContent();
  await expect(page.getByTestId("save-state")).toHaveText("Tersimpan di perangkat");
  await page.close(); // the tablet app is killed

  const again = await context.newPage();
  await again.goto("/kasir");
  await expect(again.getByTestId("receipt-number")).toHaveText(number ?? "");
  await expect(lines(again)).toHaveCount(2);
  await expect(again.getByTestId("line-qty").first()).toHaveText("2");
  await expect(again.getByTestId("subtotal")).toHaveText("Rp55.000");
});

test("a keyboard scanner adds the product with that barcode or SKU", async ({ page }) => {
  await ready(page);
  await scan(page, "8990000000011");
  await expect(lines(page)).toHaveCount(1);
  await expect(page.getByTestId("notice")).toContainText("Nasi Goreng masuk ke pesanan.");
  await scan(page, "et-01");
  await expect(lines(page)).toHaveCount(2);
});

test("an unknown code shows a message and adds nothing", async ({ page }) => {
  await ready(page);
  await scan(page, "0000000000000");
  await expect(page.getByTestId("notice")).toContainText(
    "Kode 0000000000000 tidak dikenal. Tidak ada yang ditambahkan.",
  );
  await expect(lines(page)).toHaveCount(0);
});

test("a scan while the search box has focus adds the product and clears the box", async ({ page }) => {
  await ready(page);
  await page.getByTestId("search").focus();
  await scan(page, "8990000000028");
  await expect(lines(page)).toHaveCount(1);
  await expect(page.getByTestId("search")).toHaveValue("");
});

test("works with no network, and the order number keeps counting", async ({ page, context }) => {
  await ready(page);
  await page.evaluate(() => navigator.serviceWorker.ready.then(() => undefined));
  await expect.poll(() => page.evaluate(() => !!navigator.serviceWorker.controller)).toBe(true);
  await context.setOffline(true);
  await page.reload();
  await expect(page.getByTestId("receipt-number")).toHaveText(RECEIPT);
  await tile(page, "Es Teh").click();
  await expect(page.getByTestId("subtotal")).toHaveText("Rp5.000");
  await expect(page.getByTestId("save-state")).toHaveText("Tersimpan di perangkat");
  await context.setOffline(false);
});

test("the cashier screen never asks the network for anything", async ({ page, baseURL }) => {
  const calls: string[] = [];
  page.on("request", (r) => {
    const type = r.resourceType();
    if ((type === "fetch" || type === "xhr") && !r.url().startsWith("data:")) calls.push(r.url());
  });
  await ready(page);
  await tile(page, "Nasi Goreng").click();
  await scan(page, "8990000000035");
  await page.waitForLoadState("networkidle");
  expect(calls.filter((u) => !u.startsWith(baseURL as string))).toEqual([]);
});

async function receiptOf(browser: Browser, device: string): Promise<string> {
  const context = await browser.newContext({
    viewport: { width: 1366, height: 860 },
    baseURL: "http://localhost:4173",
  });
  const page = await context.newPage();
  await context.setOffline(false);
  await ready(page, `?device=${device}`);
  const number = (await page.getByTestId("receipt-number").textContent()) ?? "";
  await context.close();
  return number;
}

test("two devices never get the same receipt number", async ({ browser }) => {
  const [a, b] = await Promise.all([receiptOf(browser, "K1"), receiptOf(browser, "K2")]);
  expect(a).toMatch(/^KMG-K1-/);
  expect(b).toMatch(/^KMG-K2-/);
  expect(a).not.toBe(b);
});

test("Bayar waits for the first item and is a big button", async ({ page }) => {
  await ready(page);
  await expect(page.getByTestId("pay")).toBeDisabled();
  await tile(page, "Nasi Goreng").click();
  await expect(page.getByTestId("pay")).toHaveCSS("height", "56px");
});

test("emptying the order asks first and keeps the receipt number", async ({ page }) => {
  await ready(page);
  const number = await page.getByTestId("receipt-number").textContent();
  await tile(page, "Nasi Goreng").click();
  await page.getByRole("button", { name: "Kosongkan" }).click();
  await page.getByRole("button", { name: "Ya, kosongkan" }).click();
  await expect(lines(page)).toHaveCount(0);
  await expect(page.getByTestId("receipt-number")).toHaveText(number ?? "");
});

test("without a barcode detector the camera button is hidden and a short note shows", async ({ page }) => {
  await page.addInitScript(() => {
    (window as unknown as { BarcodeDetector?: unknown }).BarcodeDetector = undefined;
  });
  await ready(page);
  await expect(page.getByTestId("scan-camera")).toHaveCount(0);
  await expect(page.getByTestId("scan-camera-hidden")).toBeVisible();
});

test("with a barcode detector the camera button is there", async ({ page }) => {
  await page.addInitScript(() => {
    (window as unknown as { BarcodeDetector: unknown }).BarcodeDetector = class {
      static getSupportedFormats = async () => ["ean_13"];
      detect = async () => [];
    };
  });
  await ready(page);
  await expect(page.getByTestId("scan-camera")).toBeVisible();
  await expect(page.getByTestId("scan-camera-hidden")).toHaveCount(0);
});

test("the camera asks again after a refusal once the dialog was closed", async ({ page }) => {
  await page.addInitScript(() => {
    const w = window as unknown as { BarcodeDetector: unknown; __camera: number };
    w.__camera = 0;
    w.BarcodeDetector = class {
      static getSupportedFormats = async () => ["ean_13"];
      detect = async () => [];
    };
    Object.defineProperty(navigator, "mediaDevices", {
      configurable: true,
      value: {
        getUserMedia: async () => {
          w.__camera += 1;
          if (w.__camera === 1) throw Object.assign(new Error("no"), { name: "NotAllowedError" });
          return document.createElement("canvas").captureStream();
        },
      },
    });
  });
  await ready(page);
  await page.getByTestId("scan-camera").click();
  await expect(page.getByRole("alert")).toBeVisible();
  await page.getByRole("button", { name: "Tutup", exact: true }).first().click();
  await page.getByTestId("scan-camera").click();
  await expect.poll(() => page.evaluate(() => (window as unknown as { __camera: number }).__camera)).toBe(2);
});
