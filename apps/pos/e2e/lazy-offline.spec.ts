import { expect, test } from "@playwright/test";

// A tablet that goes offline before the service worker finished its precache cannot fetch a lazy chunk. The cashier
// must say so (never a dead tap, never a lost message) and recover on the next tap once the network is back.
test.use({ serviceWorkers: "block", viewport: { width: 1366, height: 860 } });

test("a lazy screen that cannot load says so, then opens on the next tap", async ({ page }) => {
  let offline = false;
  await page.route("**/_app/immutable/**/*.{js,css}", (route) =>
    offline ? route.abort("internetdisconnected") : route.continue(),
  );
  await page.goto("/kasir");
  await expect(page.getByTestId("receipt-number")).toHaveText(/^KMG-K\d+-\d{6}-\d{4}$/);

  offline = true;
  await page.getByTestId("menu").click();
  // Even the toaster could not load, so the plain alert region carries the message.
  await expect(page.getByTestId("toast-fallback")).toHaveText(
    "Layar ini belum bisa dimuat. Periksa koneksi, lalu ketuk lagi.",
  );
  await expect(page.getByRole("dialog")).toHaveCount(0);

  offline = false;
  await page.mouse.click(5, 400); // any tap retries
  await expect(page.getByRole("dialog")).toBeVisible();
});
