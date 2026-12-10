import { expect, type Page, test } from "@playwright/test";
import { completes, fakeServer, pair, pin, SARI, staffBtn } from "./fake-api";

// One active cashier tab per device (#132). Two pages of one browser context share the device's IndexedDB, like two
// tabs of one tablet do. Only the tab with the lease prints and syncs; the other says so and can take over.
// The PIN is a FAKE one from fake-api.ts.
test.use({ viewport: { width: 1366, height: 860 } });

const blocked = (page: Page) => page.getByTestId("blocked-other-tab");

/** Every request a page sends to the (fake) API from now on. */
function apiCalls(page: Page): string[] {
  const urls: string[] = [];
  page.on("request", (r) => {
    if (r.url().startsWith("http://localhost:8080/")) urls.push(new URL(r.url()).pathname);
  });
  return urls;
}

async function signIn(page: Page) {
  await staffBtn(page, "Sari").click();
  await pin(page, "4821");
  await expect(page.getByTestId("cashier-name")).toContainText("Kasir Sari");
}

async function payExact(page: Page) {
  await page.getByRole("button", { name: /^Nasi Goreng/ }).click();
  await page.getByTestId("pay").click();
  // Wait for whichever comes first: the shift dialog (a fresh shift) or the amount screen (shift already open).
  await page.getByTestId("opening-cash").or(page.getByTestId("pay-total")).first().waitFor();
  if (await page.getByTestId("opening-cash").isVisible()) {
    for (const d of "200000") await page.locator(`[data-slot="numpad"] [data-key="${d}"]`).click();
    await page.locator('[data-key="submit"]').click();
  }
  await page.getByTestId("quick-exact").click();
  await expect(page.getByTestId("paid-total")).toBeVisible();
}

/** The print jobs of the device, read from the shared database. */
const jobs = (page: Page) =>
  page.evaluate(
    () =>
      new Promise<Array<{ id: string; kind: string; status: string; attempts: number }>>(
        (resolve, reject) => {
          const open = indexedDB.open("pos-print");
          open.onerror = () => reject(open.error);
          open.onsuccess = () => {
            const all = open.result.transaction("jobs").objectStore("jobs").getAll();
            all.onsuccess = () => {
              open.result.close();
              resolve(
                (all.result as Array<{ id: string; kind: string; status: string; attempts: number }>).map(
                  (j) => ({ id: j.id, kind: j.kind, status: j.status, attempts: j.attempts }),
                ),
              );
            };
            all.onerror = () => reject(all.error);
          };
        },
      ),
  );

/** What a tab leaves behind when it dies in the middle of a print: the receipt is "printing" and nobody finishes it. */
const leaveReceiptPrinting = (page: Page) =>
  page.evaluate(
    () =>
      new Promise<void>((resolve, reject) => {
        const open = indexedDB.open("pos-print");
        open.onerror = () => reject(open.error);
        open.onsuccess = () => {
          const tx = open.result.transaction("jobs", "readwrite");
          const store = tx.objectStore("jobs");
          const all = store.getAll();
          all.onsuccess = () => {
            for (const j of all.result as Array<{ kind: string }>)
              if (j.kind === "receipt") store.put({ ...j, status: "printing" });
          };
          tx.oncomplete = () => {
            open.result.close();
            resolve();
          };
          tx.onerror = () => reject(tx.error);
        };
      }),
  );

const receiptsOnPaper = async (page: Page) => {
  await page.getByTestId("demo-printer-show").click();
  const text = (await page.getByTestId("demo-printer-text").textContent()) ?? "";
  await page.keyboard.press("Escape");
  await expect(page.getByTestId("demo-printer-preview")).toHaveCount(0);
  return (text.match(/Nasi Goreng/g) ?? []).length;
};

test("a second tab prints and syncs nothing; taking over moves the cashier and the old tab stops", async ({
  context,
}) => {
  const server = await fakeServer(context);
  const one = await context.newPage();
  await pair(one);
  await signIn(one);

  // A sale whose receipt is still on its way when the second tab opens.
  await one.getByTestId("demo-printer-toggle").click(); // printer off: the receipt does not print in this tab
  await payExact(one);
  await expect.poll(() => completes(server).length).toBe(1);
  await leaveReceiptPrinting(one);
  const before = await jobs(one);
  expect(before.filter((j) => j.kind === "receipt").map((j) => j.status)).toEqual(["printing"]);

  const two = await context.newPage();
  const twoCalls = apiCalls(two);
  await two.goto("/kasir");
  await expect(blocked(two)).toContainText("Aplikasi sudah terbuka di tab lain");
  await expect(two.getByRole("button", { name: "Pakai di tab ini" })).toBeVisible();
  await expect(two.getByTestId("pay")).toHaveCount(0);
  await expect(one.getByTestId("cashier-name")).toBeVisible(); // the first tab is untouched
  await two.waitForTimeout(1000);
  expect(twoCalls).toEqual([]); // no pull, no push from the blocked tab
  // Its start-up did not put the receipt back in the queue and print it a second time.
  expect(await jobs(two)).toEqual(before);

  // Take over: the cashier moves to the second tab, which finishes the receipt once; the first tab stops.
  const oneCalls = apiCalls(one);
  await two.getByTestId("take-tab").click();
  await expect(two.getByTestId("cashier-name")).toContainText("Kasir Sari");
  await expect(blocked(one)).toBeVisible();
  await expect(one.getByTestId("pay")).toHaveCount(0);
  await expect.poll(async () => (await jobs(two)).find((j) => j.kind === "receipt")?.status).toBe("done");
  expect(await receiptsOnPaper(two)).toBe(1);

  // A new sale in the second tab is sent once, by the second tab only.
  await payExact(two);
  await expect(two.getByTestId("print-done")).toBeVisible();
  await expect.poll(() => completes(server).length).toBe(2);
  await two.waitForTimeout(1500);
  const ids = completes(server).map((m) => m.mutation_id);
  expect(new Set(ids).size).toBe(ids.length); // no sale was sent twice
  expect(server.applied.size).toBe(2);
  expect(completes(server).every((m) => m.actor_id === SARI)).toBe(true);
  expect(oneCalls).toEqual([]); // the old tab sent nothing after losing the lease
  await two.getByTestId("new-order").click();
  expect(await receiptsOnPaper(two)).toBe(2);
});

/** The mock printer of a tab, held or let go, and what it recorded (demo build only). */
type Sim = { hold(): void; release(): void; printer: { preview: string } };
const simulator = (page: Page) => ({
  hold: () =>
    page.evaluate(() => (globalThis as unknown as { __posDemoPrinter: Sim }).__posDemoPrinter.hold()),
  release: () =>
    page.evaluate(() => (globalThis as unknown as { __posDemoPrinter: Sim }).__posDemoPrinter.release()),
  receipts: async () =>
    (
      (await page.evaluate(
        () => (globalThis as unknown as { __posDemoPrinter: Sim }).__posDemoPrinter.printer.preview,
      )) ?? ""
    ).match(/Nasi Goreng/g)?.length ?? 0,
});

test("a job in flight in the old tab does not print the next receipt after the cashier moved", async ({
  context,
}) => {
  await fakeServer(context);
  const one = await context.newPage();
  await pair(one);
  await signIn(one);
  const printerOne = simulator(one);

  // The printer of tab one is stuck in the middle of the drawer pulse; the receipt waits behind it.
  await printerOne.hold();
  await payExact(one);
  await expect
    .poll(async () => (await jobs(one)).map((j) => `${j.kind}:${j.status}`).sort())
    .toEqual(["drawer:printing", "receipt:queued"]);

  // The second tab takes over, and its own printer is stuck on the pulse as well.
  const two = await context.newPage();
  await two.addInitScript(() => {
    let sim: { hold(): void } | undefined;
    Object.defineProperty(globalThis, "__posDemoPrinter", {
      configurable: true,
      get: () => sim,
      set: (p) => {
        p.hold();
        sim = p;
      },
    });
  });
  await two.goto("/kasir");
  await two.getByTestId("take-tab").click();
  await expect(two.getByTestId("cashier-name")).toContainText("Kasir Sari");
  await expect(blocked(one)).toBeVisible();
  await two.waitForTimeout(500); // tab two is now writing the pulse; the receipt is still queued
  expect((await jobs(two)).find((j) => j.kind === "receipt")?.status).toBe("queued");

  // The old tab's pulse ends. Its queue moves on to the receipt, but the tab has lost the lease: no receipt is
  // printed from here. (The queue still marks that receipt "failed" in the shared store: it asks for "Ulangi".)
  await printerOne.release();
  await one.waitForTimeout(1500);
  expect(await printerOne.receipts()).toBe(0);

  // The new tab's printer is free: the receipt waits there for "Ulangi", and comes out once.
  await simulator(two).release();
  await expect(two.getByTestId("print-banner")).toContainText("1 struk belum tercetak");
  expect(await receiptsOnPaper(two)).toBe(0);
  await two.getByTestId("print-banner-retry").click();
  await expect.poll(async () => (await jobs(two)).find((j) => j.kind === "receipt")?.status).toBe("done");
  expect(await receiptsOnPaper(two)).toBe(1);
  expect(await printerOne.receipts()).toBe(0);
});

test("without Web Locks the tabs agree over BroadcastChannel", async ({ context }) => {
  await context.addInitScript(() => Object.defineProperty(navigator, "locks", { value: undefined }));
  await fakeServer(context);
  const one = await context.newPage();
  expect(await one.evaluate(() => navigator.locks)).toBeUndefined();
  await pair(one);
  await signIn(one);

  const two = await context.newPage();
  await two.goto("/kasir");
  await expect(blocked(two)).toContainText("Aplikasi sudah terbuka di tab lain");
  await expect(one.getByTestId("cashier-name")).toBeVisible();

  await two.getByTestId("take-tab").click();
  await expect(two.getByTestId("cashier-name")).toContainText("Kasir Sari");
  await expect(blocked(one)).toBeVisible();

  await one.getByTestId("take-tab").click(); // and back again
  await expect(one.getByTestId("cashier-name")).toContainText("Kasir Sari");
  await expect(blocked(two)).toBeVisible();
});

test("a reload keeps the tab the cashier; closing the active tab frees the lease", async ({ context }) => {
  await fakeServer(context);
  const one = await context.newPage();
  await pair(one);
  await signIn(one);

  await one.reload();
  await expect(blocked(one)).toHaveCount(0);
  await expect(one.getByTestId("cashier-name")).toContainText("Kasir Sari");

  await one.close();
  const two = await context.newPage();
  await two.goto("/kasir");
  await expect(two.getByTestId("cashier-name")).toContainText("Kasir Sari");
  await expect(blocked(two)).toHaveCount(0);
});
