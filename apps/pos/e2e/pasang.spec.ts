import { expect, type Page, test } from "@playwright/test";

// Pairing a tablet (CORE-04, cashier side) against a fake API. The build points at http://localhost:8080
// (the default of PUBLIC_API_URL); the browser never reaches it, the test answers instead.
test.use({ viewport: { width: 1024, height: 768 } });

const API = "http://localhost:8080/v1/devices/pair";
// The API must expose Retry-After for the browser to read it across origins; without it the tablet falls back to a message without minutes.
const CORS = {
  "access-control-allow-origin": "*",
  "access-control-allow-headers": "*",
  "access-control-expose-headers": "Retry-After",
};
const uuid = (n: number) => `0193a6f2-9000-7000-8000-${String(n).padStart(12, "0")}`;

const PAIRED = {
  device_id: uuid(1),
  device_code: "K2",
  device_token: "pdv_fake_token_for_the_test",
  business_id: uuid(2),
  outlet_id: uuid(3),
  cash_drawer_id: uuid(4),
  outlet_code: "KMG",
};

interface Reply {
  status: number;
  body: unknown;
  headers?: Record<string, string>;
}

/** Answer POST /devices/pair with `reply` and keep what the tablet sent. */
async function fakeApi(page: Page, reply: Reply | "offline"): Promise<unknown[]> {
  const sent: unknown[] = [];
  await page.route(API, async (route) => {
    const req = route.request();
    if (req.method() === "OPTIONS") return route.fulfill({ status: 204, headers: CORS });
    sent.push(req.postDataJSON());
    if (reply === "offline") return route.abort("failed");
    return route.fulfill({
      status: reply.status,
      contentType: reply.status >= 400 ? "application/problem+json" : "application/json",
      headers: { ...CORS, ...reply.headers },
      body: JSON.stringify(reply.body),
    });
  });
  return sent;
}

async function typeCode(page: Page, digits: string) {
  for (const d of digits) await page.locator(`[data-key="${d}"]`).click();
}

const submit = (page: Page) => page.getByRole("button", { name: "Pasang", exact: true });
const problem = (code: string, status = 422) => ({ title: code, status, code });

test("six digits and a name pair the tablet, then the cashier screen opens", async ({ page }) => {
  const sent = await fakeApi(page, { status: 201, body: PAIRED });
  await page.goto("/pasang");
  await expect(submit(page)).toBeDisabled();

  await typeCode(page, "48291");
  await expect(submit(page)).toBeDisabled();
  await typeCode(page, "3");
  await expect(page.getByTestId("code-boxes").locator("span")).toHaveText(["4", "8", "2", "9", "1", "3"]);
  await page.getByTestId("device-name").fill("Tablet depan");
  await submit(page).click();

  await expect(page).toHaveURL(/\/kasir$/);
  // Paired, but nobody has entered a PIN yet.
  await expect(page.getByRole("heading", { name: "Siapa yang bertugas?" })).toBeVisible();
  expect(sent).toEqual([{ code: "482913", platform: "desktop_web", name: "Tablet depan" }]);

  // The pairing stays: opening the pairing page again shows who this tablet is, not the form.
  await page.goto("/pasang");
  await expect(page.getByTestId("already-paired")).toContainText("KMG · K2");
  await expect(page.getByTestId("code-boxes")).toHaveCount(0);
});

test.describe("a refusal says what to do, and keeps or clears the code as it should", () => {
  const cases: Array<[string, Reply, RegExp, boolean]> = [
    ["unknown code", { status: 422, body: problem("pairing_code_invalid") }, /Kode tidak dikenal/, true],
    ["expired code", { status: 422, body: problem("pairing_code_expired") }, /lewat 10 menit/, true],
    ["used code", { status: 422, body: problem("pairing_code_used") }, /sudah dipakai perangkat lain/, true],
    ["device limit", { status: 422, body: problem("device_limit") }, /mencapai batas/, false],
    [
      "too many tries",
      { status: 429, body: problem("rate_limited", 429), headers: { "Retry-After": "600" } },
      /Coba lagi dalam 10 menit/,
      false,
    ],
    ["server trouble", { status: 503, body: problem("unavailable", 503) }, /Server sedang sibuk/, false],
  ];
  for (const [name, reply, message, cleared] of cases) {
    test(name, async ({ page }) => {
      await fakeApi(page, reply);
      await page.goto("/pasang");
      await typeCode(page, "111111");
      await submit(page).click();
      await expect(page.getByTestId("pair-error")).toContainText(message);
      await expect(page).toHaveURL(/\/pasang$/);
      const boxes = page.getByTestId("code-boxes").locator("span");
      await expect(boxes).toHaveText(cleared ? ["", "", "", "", "", ""] : ["1", "1", "1", "1", "1", "1"]);
    });
  }
});

test("without internet the tablet says so and keeps the code to try again", async ({ page }) => {
  await fakeApi(page, "offline");
  await page.goto("/pasang");
  await typeCode(page, "222222");
  await submit(page).click();
  await expect(page.getByTestId("pair-error")).toContainText("Tidak ada internet");
  await expect(submit(page)).toBeEnabled();

  // Internet is back: the same code goes through.
  await page.unroute(API);
  await fakeApi(page, { status: 201, body: PAIRED });
  await submit(page).click();
  await expect(page).toHaveURL(/\/kasir$/);
});
