import { expect, test } from "@playwright/test";

// Issue #128: on iPad/iPhone the pairing screen waits for the Home Screen, and every opening asks the browser to
// keep the data. The iPad is pretended with its user agent; "standalone" is what Safari sets on the Home Screen.
test.use({ viewport: { width: 1024, height: 768 } });

const IPAD =
  "Mozilla/5.0 (iPad; CPU OS 17_4 like Mac OS X) AppleWebKit/605.1.15 (KHTML, like Gecko) Version/17.4 Mobile/15E148 Safari/604.1";

test.describe("iPad in a Safari tab", () => {
  test.use({ userAgent: IPAD });

  test("the pairing screen shows how to add the app to the Home Screen and does not offer pairing", async ({
    page,
  }) => {
    await page.goto("/pasang");
    const guide = page.getByTestId("home-screen-guide");
    await expect(guide).toBeVisible();
    await expect(guide).toContainText("Tambahkan ke Layar Utama");
    await expect(page.getByTestId("code-boxes")).toHaveCount(0);
    await expect(page.getByTestId("device-name")).toHaveCount(0);
  });

  test("opened from the Home Screen, pairing is offered", async ({ page }) => {
    await page.addInitScript(() => {
      Object.defineProperty(navigator, "standalone", { value: true });
    });
    await page.goto("/pasang");
    await expect(page.getByTestId("code-boxes")).toBeVisible();
    await expect(page.getByTestId("home-screen-guide")).toHaveCount(0);
  });
});

test("a tablet that is not iOS is never asked for the Home Screen", async ({ page }) => {
  await page.goto("/pasang");
  await expect(page.getByTestId("code-boxes")).toBeVisible();
  await expect(page.getByTestId("home-screen-guide")).toHaveCount(0);
});

test.describe("persistent storage", () => {
  const stub = (persist: boolean | null) => `
    window.__persistCalls = 0;
    const storage = navigator.storage;
    ${
      persist === null
        ? "storage.persist = undefined; storage.persisted = undefined;"
        : `storage.persist = async () => { window.__persistCalls += 1; return ${persist}; };
           storage.persisted = async () => ${persist};`
    }`;

  test("every opening asks, and the device info screen shows the answer", async ({ page }) => {
    await page.addInitScript(stub(true));
    await page.goto("/perangkat");
    await expect(page.getByTestId("info-storage")).toHaveAttribute("data-state", "persistent");
    await expect(page.getByTestId("info-storage")).toContainText("Tetap");
    expect(await page.evaluate(() => (window as unknown as { __persistCalls: number }).__persistCalls)).toBe(
      1,
    );
    await page.reload();
    await expect(page.getByTestId("info-storage")).toHaveAttribute("data-state", "persistent");
    expect(await page.evaluate(() => (window as unknown as { __persistCalls: number }).__persistCalls)).toBe(
      1,
    );
  });

  test("a refusal is shown as 'can be deleted', not as an error", async ({ page }) => {
    await page.addInitScript(stub(false));
    await page.goto("/perangkat");
    await expect(page.getByTestId("info-storage")).toHaveAttribute("data-state", "best_effort");
    await expect(page.getByTestId("info-storage")).toContainText("Bisa dihapus browser");
  });

  test("a browser without the API says it cannot promise", async ({ page }) => {
    await page.addInitScript(stub(null));
    await page.goto("/perangkat");
    await expect(page.getByTestId("info-storage")).toHaveAttribute("data-state", "unsupported");
  });

  test("the screen says how it was opened and that the tablet is not paired", async ({ page }) => {
    await page.goto("/perangkat");
    await expect(page.getByTestId("info-opened")).toContainText("Tab browser");
    await expect(page.getByTestId("info-device")).toContainText("Belum dipasang");
  });

  test("the Android wrapper counts as an installed app, not a browser tab", async ({ page }) => {
    await page.addInitScript(() => {
      (window as unknown as { Capacitor: unknown }).Capacitor = { isNativePlatform: () => true };
    });
    await page.goto("/perangkat");
    await expect(page.getByTestId("info-opened")).toContainText("Layar Utama atau aplikasi terpasang");
  });
});
