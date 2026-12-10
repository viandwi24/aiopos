import { describe, expect, test } from "bun:test";
import { sampleReceipt } from "./fixtures";
import { MockPrinter } from "./mock-printer";
import { MemoryJobStore, type PaymentPrintPlan, PrintQueue } from "./print-queue";
import { PrintError, type PrintTransport } from "./transport";

const plan = (tender: "cash" | "other", orderId = "o1"): PaymentPrintPlan => ({
  orderId,
  tender,
  receipt: sampleReceipt,
  render: { paper: 58 },
});

const setup = (): { q: PrintQueue; p: MockPrinter; store: MemoryJobStore } => {
  const p = new MockPrinter({ columns: 32 });
  const store = new MemoryJobStore();
  let t = 0;
  const q = new PrintQueue({
    store,
    transport: () => p,
    now: () => `2026-12-08T14:00:${String(t++).padStart(2, "0")}Z`,
  });
  return { q, p, store };
};

describe("drawer", () => {
  test("cash opens the drawer exactly once and prints the receipt", async () => {
    const { q, p } = setup();
    await q.planPayment(plan("cash"));
    await q.drain();
    expect(p.drawerOpens).toBe(1);
    expect(p.preview).toContain("Rp66.600");
  });

  test("non-cash never opens the drawer", async () => {
    const { q, p } = setup();
    await q.planPayment(plan("other"));
    await q.drain();
    expect(p.drawerOpens).toBe(0);
    expect(p.jobs).toBe(1);
  });

  test("planning the same payment twice adds nothing", async () => {
    const { q, p } = setup();
    await q.planPayment(plan("cash"));
    await q.planPayment(plan("cash"));
    await q.drain();
    expect(p.drawerOpens).toBe(1);
    expect(p.jobs).toBe(2);
  });

  test("manual open is its own job per key", async () => {
    const { q, p } = setup();
    await q.openDrawer("cm1");
    await q.openDrawer("cm1");
    await q.openDrawer("cm2");
    await q.drain();
    expect(p.drawerOpens).toBe(2);
  });
});

describe("a dead printer does not touch the sale", () => {
  test("offline printer: jobs fail, receipt is listed as unprinted, retry prints it once", async () => {
    const { q, p } = setup();
    p.setOffline(true);
    await q.planPayment(plan("cash")); // never throws
    await q.drain();
    const un = await q.unprinted("o1");
    expect(un.map((j) => j.kind)).toEqual(["drawer", "receipt"]);
    expect(un[0]?.status).toBe("failed");
    expect(un[0]?.lastError?.code).toBe("offline");
    expect(un[1]?.status).toBe("queued"); // later job keeps its place
    expect(p.jobs).toBe(0);

    p.setOffline(false);
    await q.retryAll();
    expect(await q.unprinted("o1")).toEqual([]);
    expect(p.drawerOpens).toBe(1);
    expect(p.jobs).toBe(2);
  });

  test("cash: drawer prints, receipt write fails, retry resends the receipt only (drawer stays at 1)", async () => {
    const p = new MockPrinter({ columns: 32 });
    let writes = 0;
    const flaky: PrintTransport = {
      kind: "mock",
      write: async (d) => {
        if (++writes === 2) throw new PrintError("io", "link dropped");
        await p.write(d);
      },
      close: () => p.close(),
    };
    const q = new PrintQueue({ store: new MemoryJobStore(), transport: () => flaky });
    await q.planPayment(plan("cash"));
    await q.drain();
    expect(p.drawerOpens).toBe(1);
    expect((await q.unprinted("o1")).map((j) => [j.kind, j.status])).toEqual([["receipt", "failed"]]);
    await q.retryAll();
    expect(p.drawerOpens).toBe(1);
    expect(p.preview).toContain("TOTAL");
    expect(await q.unprinted("o1")).toEqual([]);
  });

  test("write error on the receipt: retry sends complete bytes starting with ESC @", async () => {
    const { q, p } = setup();
    await q.planPayment(plan("other"));
    p.failNextWrites(1);
    await q.drain();
    const failed = (await q.unprinted("o1"))[0];
    expect(failed?.status).toBe("failed");
    expect(failed?.attempts).toBe(1);
    const done = await q.retry(failed?.id ?? "");
    expect(done?.status).toBe("done");
    expect(done?.attempts).toBe(2);
    expect(p.bytes.slice(0, 2)).toEqual(Uint8Array.from([0x1b, 0x40]));
    expect(p.jobs).toBe(1);
  });

  test("printer dies mid-job: bytesAccepted is recorded, retry prints the full receipt", async () => {
    const { q, p } = setup();
    await q.planPayment(plan("other"));
    p.dieAfterBytes(40);
    await q.drain();
    const j = (await q.unprinted("o1"))[0];
    expect(j?.status).toBe("failed");
    expect(j?.lastError?.bytesAccepted).toBe(40);
    p.clear();
    p.setOffline(false); // power is back
    await q.retry(j?.id ?? "");
    expect(p.preview).toContain("TOTAL");
    expect(p.bytes.length).toBe(j?.bytes.length ?? -1);
  });

  test("no printer chosen counts as offline", async () => {
    const q = new PrintQueue({ store: new MemoryJobStore(), transport: () => undefined });
    await q.planPayment(plan("other"));
    await q.drain();
    expect((await q.unprinted())[0]?.lastError?.code).toBe("offline");
  });
});

describe("a drawer pulse only means now", () => {
  const clock = (): { now: () => string; advance: (ms: number) => void } => {
    let t = Date.parse("2026-12-08T14:00:00Z");
    return {
      now: () => new Date(t).toISOString(),
      advance: (ms) => {
        t += ms;
      },
    };
  };

  const offlineSales = async (
    n: number,
  ): Promise<{ p: MockPrinter; c: ReturnType<typeof clock>; q: PrintQueue }> => {
    const p = new MockPrinter({ columns: 32 });
    const c = clock();
    const q = new PrintQueue({ store: new MemoryJobStore(), transport: () => p, now: c.now });
    p.setOffline(true);
    for (let i = 1; i <= n; i++) {
      await q.planPayment({ ...plan("cash", `o${i}`), receipt: { ...sampleReceipt, receiptNo: `NO-${i}` } });
      await q.drain();
      c.advance(5_000);
    }
    return { p, c, q };
  };
  const order = (p: MockPrinter): string[] => [...p.preview.matchAll(/NO-\d/g)].map((m) => m[0]);

  test("3 cash sales while off, printer back after 60 s: drawer 0x, 3 receipts, all drawers recorded expired", async () => {
    const { p, c, q } = await offlineSales(3);
    c.advance(60_000);
    p.setOffline(false);
    await q.retryAll();
    expect(p.drawerOpens).toBe(0);
    expect(p.jobs).toBe(3);
    expect((await q.expiredDrawers()).length).toBe(3);
    expect(await q.unprinted()).toEqual([]);
  });

  test("3 cash sales while off, printer back inside 60 s: drawer 1x (newest sale only), receipts 3, 1, 2", async () => {
    const { p, q } = await offlineSales(3);
    p.setOffline(false);
    await q.retryAll();
    expect(p.drawerOpens).toBe(1);
    expect(order(p)).toEqual(["NO-3", "NO-1", "NO-2"]);
    expect((await q.expiredDrawers()).map((j) => j.orderId).sort()).toEqual(["o1", "o2"]);
  });

  test("1 cash sale, printer drops for 5 s: drawer 1x", async () => {
    const { p, q } = await offlineSales(1); // the clock is already 5 s later
    p.setOffline(false);
    await q.retryAll();
    expect(p.drawerOpens).toBe(1);
    expect(p.jobs).toBe(2);
  });

  test("a drawer job older than the window is dropped, not printed", async () => {
    const p = new MockPrinter({ columns: 32 });
    const c = clock();
    const q = new PrintQueue({
      store: new MemoryJobStore(),
      transport: () => p,
      now: c.now,
      drawerTtlMs: 60_000,
    });
    const [drawer] = await q.planPayment(plan("cash"));
    c.advance(61_000);
    await q.drain();
    expect(p.drawerOpens).toBe(0);
    expect(p.jobs).toBe(1);
    expect((await q.expiredDrawers())[0]?.id).toBe(drawer?.id);
    await q.retry(drawer?.id ?? "");
    expect(p.drawerOpens).toBe(0);
  });

  test("a drawer that failed can be retried inside the window", async () => {
    const p = new MockPrinter({ columns: 32 });
    const c = clock();
    const q = new PrintQueue({ store: new MemoryJobStore(), transport: () => p, now: c.now });
    p.failNextWrites(1);
    const [drawer] = await q.planPayment(plan("cash"));
    await q.drain();
    c.advance(10_000);
    await q.retry(drawer?.id ?? "");
    expect(p.drawerOpens).toBe(1);
  });

  test("a newer sale drops the older pulse", async () => {
    const { q, p } = setup();
    p.setOffline(true);
    await q.planPayment(plan("cash", "o1"));
    await q.drain();
    p.setOffline(false);
    await q.planPayment(plan("cash", "o2"));
    await q.drain();
    expect(p.drawerOpens).toBe(1); // o2 only
  });
});

describe("restart and reprint", () => {
  test("a job left printing is queued again after restart", async () => {
    const { q, p, store } = setup();
    const [job] = await q.planPayment(plan("other"));
    if (!job) throw new Error("no job");
    await store.put({ ...job, status: "printing" });
    await q.recover();
    await q.drain();
    expect(p.jobs).toBe(1);
  });

  test("reprint adds a SALINAN job each time and never the drawer", async () => {
    const { q, p } = setup();
    await q.planPayment(plan("cash"));
    await q.drain();
    await q.reprint("o1", sampleReceipt, { paper: 58 });
    await q.reprint("o1", sampleReceipt, { paper: 58 });
    await q.drain();
    expect(p.drawerOpens).toBe(1);
    expect(p.preview.match(/SALINAN/g)?.length).toBe(2);
  });

  test("concurrent drains print each job once", async () => {
    const { q, p } = setup();
    await q.planPayment(plan("cash"));
    await Promise.all([q.drain(), q.drain(), q.drain()]);
    expect(p.jobs).toBe(2);
  });
});

describe("print order when the printer comes back", () => {
  const numbered = (tender: "cash" | "other", n: number): PaymentPrintPlan => ({
    orderId: `o${n}`,
    tender,
    receipt: { ...sampleReceipt, receiptNo: `NO-${n}` },
    render: { paper: 58 },
  });
  /** Receipt numbers in the order they were printed (a write never mixes two jobs). */
  const printedOrder = (p: MockPrinter): string[] => [...p.preview.matchAll(/NO-\d/g)].map((m) => m[0]);

  test("3 sales while off, then a 4th: receipt 4 first, then 1, 2, 3; drawer only for 4", async () => {
    const { q, p } = setup();
    p.setOffline(true);
    for (const n of [1, 2, 3]) {
      await q.planPayment(numbered("cash", n));
      await q.drain();
    }
    p.setOffline(false);
    await q.planPayment(numbered("cash", 4));
    await q.drain();
    await q.retryAll(); // a failed job left over from the offline run is requeued behind the others
    expect(printedOrder(p)).toEqual(["NO-4", "NO-1", "NO-2", "NO-3"]);
    expect(p.drawerOpens).toBe(1);
    expect(await q.unprinted()).toEqual([]);
  });

  test("retryAll after the printer returns still serves the newest sale first, then oldest to newest", async () => {
    const { q, p } = setup();
    p.setOffline(true);
    for (const n of [1, 2, 3]) {
      await q.planPayment(numbered("other", n));
      await q.drain();
    }
    p.setOffline(false);
    await q.retryAll();
    expect(printedOrder(p)).toEqual(["NO-3", "NO-1", "NO-2"]);
    expect(p.drawerOpens).toBe(0);
  });

  test("a re-run of an old payment step does not take the front place back", async () => {
    const { q, p } = setup();
    p.setOffline(true);
    await q.planPayment(numbered("other", 1));
    await q.planPayment(numbered("other", 2));
    await q.planPayment(numbered("other", 1)); // double tap on the old sale
    p.setOffline(false);
    await q.drain();
    expect(printedOrder(p)).toEqual(["NO-2", "NO-1"]);
  });

  test("a failed priority job keeps the front place on retry", async () => {
    const { q, p } = setup();
    await q.planPayment(numbered("other", 1)); // queued, not printed yet
    p.setOffline(true);
    await q.planPayment(numbered("other", 2));
    await q.drain(); // receipt 2 fails
    p.setOffline(false);
    await q.retryAll();
    expect(printedOrder(p)).toEqual(["NO-2", "NO-1"]);
  });
});
