import { describe, expect, test } from "bun:test";
import { MemoryJobStore, MockPrinter, type PrintJob, PrintQueue } from "@pos/ui/print";
import { IDBFactory } from "fake-indexeddb";
import { emptyCart, line, NO_TAX, SETTINGS } from "../fixtures";
import type { CashierSettings, Sale } from "../types";
import { IdbJobStore } from "./job-store";
import { PrintService } from "./printing";
import { buildReceipt, formatIssuedAt, paperOf, type SaleForPrint } from "./receipt";

function sale(orderId: string, n: number): Sale {
  return {
    order_id: orderId,
    number: `KMG-K1-261206-000${n}`,
    total: 47_500,
    tendered: 50_000,
    change: 2_500,
    paid_at: "2026-12-06T03:05:00.000Z",
  };
}

function input(orderId: string, settings: CashierSettings = SETTINGS, n = 1): SaleForPrint {
  const cart = emptyCart(NO_TAX);
  cart.lines = [
    line(1, 25_000, 1000, { product_name: "Nasi Goreng", variant_name: "Pedas", note: "tanpa telur" }),
    line(2, 22_500, 1000, { product_name: "Kopi" }),
  ];
  return { cart, sale: sale(orderId, n), settings, cashierName: "Sari" };
}

describe("receipt", () => {
  test("lines, totals and cash come from the order", () => {
    const r = buildReceipt(input("o1"));
    expect(r.businessName).toBe("KMG"); // falls back to the outlet code
    expect(r.receiptNo).toBe("KMG-K1-261206-0001");
    expect(r.issuedAt).toBe("2026-12-06 10:05"); // Asia/Jakarta
    expect(r.lines.map((l) => [l.name, l.qty, l.total])).toEqual([
      ["Produk 1 Pedas".replace("Produk 1", "Nasi Goreng"), 1, 25_000],
      ["Kopi", 1, 22_500],
    ]);
    expect(r.lines[0]?.options).toEqual(["tanpa telur"]);
    expect(r.total).toBe(47_500);
    expect(r.payments).toEqual([{ method: "Tunai", amount: 50_000 }]);
    expect(r.change).toBe(2_500);
  });

  test("the unit price on a line includes its options, so qty x unit price equals the line total", () => {
    const cart = emptyCart(NO_TAX);
    cart.lines = [
      line(1, 22_000, 1000, {
        product_name: "Es Kopi Susu",
        modifiers: [
          { group_id: "g1", group_name: "Ukuran", modifier_id: "m1", name: "Large", price_delta: 4_000 },
          { group_id: "g2", group_name: "Topping", modifier_id: "m2", name: "Boba", price_delta: 5_000 },
        ],
      }),
    ];
    const r = buildReceipt({ cart, sale: sale("o1", 1), settings: SETTINGS, cashierName: "Dewi" });
    expect(r.lines[0]?.unitPrice).toBe(31_000);
    expect(r.lines[0]?.total).toBe(31_000);
  });

  test("a pulled tax rate shows on the receipt with the same total as the cart (#142)", () => {
    const cart = emptyCart({ ...NO_TAX, tax_rate_bp: 1100 });
    cart.lines = [
      line(1, 18_000, 1000, { product_name: "Americano" }),
      line(2, 20_000, 1000, { product_name: "Roti Bakar" }),
    ];
    const r = buildReceipt({
      cart,
      sale: { ...sale("o1", 1), total: 42_180, tendered: 50_000, change: 7_820 },
      settings: SETTINGS,
      cashierName: "Dewi",
    });
    expect(r.subtotal).toBe(38_000);
    expect(r.tax).toBe(4_180);
    expect(r.total).toBe(42_180);
  });

  test("outlet settings fill the header and footer; paper defaults to 58", () => {
    const settings: CashierSettings = {
      ...SETTINGS,
      receipt: { business_name: "Warung Sari", outlet_name: "Kemang", footer: "Terima kasih", paper: 80 },
    };
    const r = buildReceipt(input("o1", settings));
    expect(r.businessName).toBe("Warung Sari");
    expect(r.outletName).toBe("Kemang");
    expect(r.footer).toBe("Terima kasih");
    expect(paperOf(settings)).toBe(80);
    expect(paperOf(SETTINGS)).toBe(58);
  });

  test("the time uses the business time zone", () => {
    expect(formatIssuedAt("2026-12-06T17:30:00.000Z", "Asia/Jakarta")).toBe("2026-12-07 00:30");
    expect(formatIssuedAt("2026-12-06T17:30:00.000Z", "Asia/Jayapura")).toBe("2026-12-07 02:30");
  });
});

describe("IdbJobStore", () => {
  const job = (
    id: string,
    key: string,
    createdAt: string,
    status: PrintJob["status"] = "queued",
  ): PrintJob => ({
    id,
    key,
    kind: "receipt",
    orderId: "o",
    status,
    bytes: new Uint8Array([1, 2]),
    attempts: 0,
    createdAt,
    copy: false,
  });

  test("keeps jobs across a restart, by id and by key, oldest first", async () => {
    const factory = new IDBFactory();
    const a = await IdbJobStore.open(factory);
    await a.put(job("2", "receipt:b", "2026-12-06T10:00:02Z"));
    await a.put(job("1", "receipt:a", "2026-12-06T10:00:01Z"));
    a.close();
    const b = await IdbJobStore.open(factory);
    expect((await b.list()).map((j) => j.id)).toEqual(["1", "2"]);
    expect((await b.get("2"))?.key).toBe("receipt:b");
    expect((await b.getByKey("receipt:a"))?.id).toBe("1");
    expect(await b.getByKey("receipt:zzz")).toBeUndefined();
  });

  test("prune drops old finished jobs and keeps waiting ones", async () => {
    const s = await IdbJobStore.open(new IDBFactory());
    await s.put(job("1", "k1", "2026-12-01T00:00:00Z", "done"));
    await s.put(job("2", "k2", "2026-12-01T00:00:00Z", "failed"));
    await s.put(job("3", "k3", "2026-12-06T00:00:00Z", "done"));
    expect(await s.prune("2026-12-03T00:00:00Z")).toBe(1);
    expect((await s.list()).map((j) => j.id)).toEqual(["2", "3"]);
  });
});

async function rig(opts: { printer?: boolean } = {}) {
  const printer = new MockPrinter({ columns: 32 });
  const connected = { on: opts.printer !== false };
  const store = new MemoryJobStore();
  const clock = { ms: Date.parse("2026-12-06T10:00:00Z") };
  const tick = (ms = 1000) => {
    clock.ms += ms;
  };
  const queue = new PrintQueue({
    store,
    transport: () => (connected.on ? printer : undefined),
    now: () => {
      tick(10); // jobs keep their order
      return new Date(clock.ms).toISOString();
    },
  });
  const svc = new PrintService({
    store,
    queue,
    hasPrinter: () => connected.on,
    now: () => new Date(clock.ms),
  });
  return { printer, svc, connected, tick };
}

describe("PrintService", () => {
  test("a cash kasbon repayment opens the drawer once per repayment", async () => {
    const { printer, svc } = await rig();
    await svc.openDrawer("repay:p1");
    await svc.openDrawer("repay:p1");
    expect(printer.drawerOpens).toBe(1);
  });

  test("a cash sale prints the receipt and opens the drawer once", async () => {
    const { printer, svc } = await rig();
    await svc.printSale(input("o1"));
    expect(printer.drawerOpens).toBe(1);
    expect(printer.preview).toContain("Nasi Goreng");
    expect(printer.preview).toContain("Rp47.500");
    expect(svc.snapshot().orders.o1).toMatchObject({ receipt: "done", drawer: "done" });
    expect(svc.snapshot().unprinted).toBe(0);
  });

  test("printer down for a few seconds: Ulangi prints the receipt and still opens the drawer", async () => {
    const { printer, svc, tick } = await rig();
    printer.setOffline(true);
    await svc.printSale(input("o1"));
    let o = svc.snapshot().orders.o1;
    expect(o).toMatchObject({ receipt: "failed", failure: "offline", drawer: "pending" });
    expect(svc.snapshot().unprinted).toBe(1);

    tick(5_000);
    printer.setOffline(false);
    await svc.retry(o?.receiptJobId ?? "");
    o = svc.snapshot().orders.o1;
    expect(o).toMatchObject({ receipt: "done", drawer: "done" });
    expect(printer.drawerOpens).toBe(1);
    expect(svc.snapshot().unprinted).toBe(0);
  });

  test("printer back after more than a minute: the receipt prints, the drawer says open it by hand", async () => {
    const { printer, svc, tick } = await rig();
    printer.setOffline(true);
    await svc.printSale(input("o1"));
    tick(61_000);
    printer.setOffline(false);
    await svc.retry(svc.snapshot().orders.o1?.receiptJobId ?? "");
    expect(svc.snapshot().orders.o1).toMatchObject({ receipt: "done", drawer: "expired" });
    expect(printer.drawerOpens).toBe(0); // a late pulse is never sent
  });

  test("no printer chosen: the receipt waits and says why", async () => {
    const { svc } = await rig({ printer: false });
    await svc.printSale(input("o1"));
    expect(svc.snapshot().orders.o1).toMatchObject({ receipt: "failed", failure: "no_printer" });
    expect(svc.snapshot().hasPrinter).toBe(false);
  });

  test("auto print off: no receipt yet, the drawer still opens, Cetak struk prints it once", async () => {
    const { printer, svc } = await rig();
    const settings: CashierSettings = { ...SETTINGS, receipt: { auto_print: false } };
    await svc.printSale(input("o1", settings));
    expect(svc.snapshot().orders.o1).toMatchObject({ receipt: "off", drawer: "done" });
    expect(printer.jobs).toBe(1); // the drawer pulse only
    await svc.printNow("o1");
    await svc.printNow("o1");
    expect(svc.snapshot().orders.o1?.receipt).toBe("done");
    expect(printer.drawerOpens).toBe(1);
    expect(printer.preview.match(/Nasi Goreng/g)).toHaveLength(1);
  });

  test("a copy prints a second paper marked SALINAN and keeps the original", async () => {
    const { printer, svc } = await rig();
    await svc.printSale(input("o1"));
    await svc.copy("o1");
    expect(printer.preview).toContain("SALINAN");
    expect(printer.drawerOpens).toBe(1);
    expect(svc.snapshot().unprinted).toBe(0);
  });

  test("a newer cash sale takes the drawer; the older receipt still prints", async () => {
    const { printer, svc, tick } = await rig();
    printer.setOffline(true);
    await svc.printSale(input("o1", SETTINGS, 1));
    tick(2_000);
    printer.setOffline(false);
    await svc.printSale(input("o2", SETTINGS, 2));
    expect(printer.drawerOpens).toBe(1);
    expect(svc.snapshot().orders.o2).toMatchObject({ receipt: "done", drawer: "done" });
    expect(svc.snapshot().orders.o1?.drawer).toBe("expired");
    expect(svc.snapshot().orders.o1?.receipt).toBe("done");
  });

  test("retryAll prints every waiting receipt", async () => {
    const { printer, svc } = await rig();
    printer.setOffline(true);
    await svc.printSale(input("o1", SETTINGS, 1));
    await svc.printSale(input("o2", SETTINGS, 2));
    expect(svc.snapshot().unprinted).toBe(2);
    printer.setOffline(false);
    await svc.retryAll();
    expect(svc.snapshot().unprinted).toBe(0);
  });

  test("start after a restart prints what was waiting", async () => {
    const { printer, svc } = await rig();
    printer.setOffline(true);
    await svc.printSale(input("o1"));
    printer.setOffline(false);
    await svc.start();
    expect(svc.snapshot().unprinted).toBe(0);
  });

  test("a stopped service (tab without the lease) neither recovers nor prints; a late sale stays queued", async () => {
    const { printer, svc } = await rig();
    printer.setOffline(true);
    await svc.printSale(input("o1"));
    printer.setOffline(false);
    svc.stop();
    expect(svc.stopped).toBe(true);
    await svc.start();
    await svc.retryAll();
    expect(printer.preview).not.toContain("Nasi Goreng"); // nothing went to the printer
    await svc.printSale(input("o2", SETTINGS, 2)); // a sale that finished as the lease moved
    expect(printer.preview).not.toContain("Nasi Goreng");
    expect(svc.snapshot().unprinted).toBe(2); // both receipts wait for the active tab
  });

  test("a broken job store never throws into the sale", async () => {
    const store = new MemoryJobStore();
    store.put = async () => {
      throw new Error("disk full");
    };
    const queue = new PrintQueue({ store, transport: () => new MockPrinter({ columns: 32 }) });
    const svc = new PrintService({ store, queue, hasPrinter: () => true });
    await svc.printSale(input("o1"));
    expect(svc.snapshot().orders.o1?.receipt).toBe("failed");
  });
});

describe("print database open", () => {
  test("a request that never answers rejects instead of hanging", async () => {
    const stuck = { open: () => ({}) } as unknown as IDBFactory;
    await expect(IdbJobStore.open(stuck, 20)).rejects.toThrow("did not open");
  });
});
