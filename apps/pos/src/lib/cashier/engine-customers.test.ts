import { describe, expect, test } from "bun:test";
import { IDBFactory } from "fake-indexeddb";
import type { ApprovalGrant } from "./approval";
import type { Deps } from "./cart";
import { CUSTOMERS_TABLE, RECEIVABLES_TABLE } from "./customers";
import { CashierEngine } from "./engine";
import { CASHIER, IDENTITY, product } from "./fixtures";
import { CashierRepository, META } from "./repository";
import { STAFF_TABLE } from "./staff";
import { openCashierStore } from "./store";
import type { PaymentMethod } from "./types";

let seq = 0;
const NOW = new Date("2026-12-06T03:00:00.000Z");
const deps: Deps = {
  id: () => `0193a6f2-7000-7000-8000-${String(++seq).padStart(12, "0")}`,
  now: () => NOW,
};
const KASBON: PaymentMethod = { id: "pm-k", code: "receivable", name: "Kasbon", kind: "receivable", sort: 9 };
const nasi = product(1, "Nasi Goreng", 25_000, {
  variants: [{ id: "v-ng", name: "Standar", sku: "NG-1", barcode: null, price: 25_000, is_default: true }],
});
const RINA = { id: "c-rina", name: "Bu Rina", phone: "081234567890", note: null, receivable_limit: 40_000 };

async function boot(permissions: string[] = []) {
  const store = await openCashierStore(new IDBFactory());
  await store.setMeta(META.device, IDENTITY);
  await store.setMeta(META.session, CASHIER);
  await store.setMeta(META.settings, { tax_rate_bp: 0, shift_required: true });
  await store.write({
    puts: [
      { table: "products", row: { id: nasi.id, name: nasi.name, category_id: null, kind: "item" } },
      {
        table: "product_variants",
        row: {
          id: "v-ng",
          product_id: nasi.id,
          name: "Standar",
          sku: "NG-1",
          barcode: null,
          price: 25_000,
          is_default: true,
        },
      },
      { table: CUSTOMERS_TABLE, row: { ...RINA, archived_at: null } },
      {
        table: RECEIVABLES_TABLE,
        row: {
          id: "k-old",
          customer_id: RINA.id,
          order_id: "o-old",
          order_number: "KMG-K1-261201-0001",
          amount: 20_000,
          paid_amount: 0,
          outstanding: 20_000,
          due_date: "2026-12-03",
          created_at: "2026-12-01T03:00:00Z",
          archived_at: null,
        },
      },
      {
        table: STAFF_TABLE,
        row: {
          id: CASHIER.membership_id,
          display_name: CASHIER.display_name,
          role: "cashier",
          pin_hash: "h",
          pin_length: 4,
          permissions,
          discount_limit_bp: 0,
          archived_at: null,
        },
      },
    ],
  });
  const engine = new CashierEngine(new CashierRepository(store), deps);
  await engine.init();
  return { engine, store };
}

async function toPay(engine: CashierEngine, pick = true) {
  engine.tap(nasi.id);
  if (pick) await engine.setCustomer(engine.snapshot().customers[0]);
  await engine.startPay();
  await engine.openShift(100_000);
}

const pending = async (store: Awaited<ReturnType<typeof boot>>["store"]) => await store.pendingMutations();

describe("customers at the cashier (US-110)", () => {
  test("customers and their open kasbon are on the screen after start", async () => {
    const { engine } = await boot();
    const s = engine.snapshot();
    expect(s.customers.map((c) => c.name)).toEqual(["Bu Rina"]);
    expect(s.kasbon.map((k) => [k.id, k.outstanding])).toEqual([["k-old", 20_000]]);
  });

  test("a new customer is saved offline with customer.upsert and can be used at once", async () => {
    const { engine, store } = await boot();
    expect(await engine.createCustomer({ name: "Dewi", phone: "0812 3456 7890", note: "" })).toEqual({
      ok: false,
      reason: "phone_taken",
    });
    const r = await engine.createCustomer({ name: "Dewi", phone: "+62 811 1111 111", note: "" });
    if (!r.ok) throw new Error(r.reason);
    expect((await pending(store)).map((m) => [m.type, m.payload])).toEqual([
      ["customer.upsert", { id: r.customer.id, name: "Dewi", phone: "08111111111" }],
    ]);
    expect(engine.snapshot().customers.map((c) => c.name)).toEqual(["Bu Rina", "Dewi"]);
    engine.tap(nasi.id);
    expect(await engine.setCustomer(r.customer)).toBe("ok");
    expect(engine.snapshot().cart?.customer).toEqual({
      id: r.customer.id,
      name: "Dewi",
      phone: "08111111111",
    });
  });

  test("the customer goes with the sale as order.customer_id and stays on the sale for the receipt", async () => {
    const { engine, store } = await boot();
    await toPay(engine);
    await engine.payCash(25_000);
    const complete = (await pending(store)).find((m) => m.type === "order.complete");
    expect((complete?.payload as { order: { customer_id: string } } | undefined)?.order.customer_id).toBe(
      RINA.id,
    );
    expect(engine.snapshot().pay.sale?.customer?.name).toBe("Bu Rina");
  });

  test("the customer survives a reload of the draft", async () => {
    const { engine, store } = await boot();
    engine.tap(nasi.id);
    await engine.setCustomer(engine.snapshot().customers[0]);
    const again = new CashierEngine(new CashierRepository(store), deps);
    await again.init();
    expect(again.snapshot().cart?.customer?.id).toBe(RINA.id);
  });
});

describe("archived customer (CORE-30)", () => {
  test("a customer archived in a later pull leaves the cart before paying, with a notice", async () => {
    const { engine, store } = await boot();
    engine.tap(nasi.id);
    await engine.setCustomer(engine.snapshot().customers[0]);
    await store.write({
      puts: [{ table: CUSTOMERS_TABLE, row: { ...RINA, archived_at: "2026-12-06T02:00:00Z" } }],
    });
    await engine.startPay();
    expect(engine.snapshot().cart?.customer ?? null).toBeNull();
    expect(engine.snapshot().notice).toEqual({ kind: "customer_archived", name: "Bu Rina" });
    expect(engine.snapshot().customers).toEqual([]);
  });
});

describe("kasbon as a payment (US-111)", () => {
  test("needs a customer and a due date from today up to two years", async () => {
    const { engine } = await boot();
    await toPay(engine, false);
    expect(await engine.payKasbon(KASBON, 25_000, "2026-12-13")).toBe("no_customer");
    await engine.setCustomer(engine.snapshot().customers[0]);
    expect(await engine.payKasbon(KASBON, 25_000, "2026-12-05")).toBe("past");
    expect(await engine.payKasbon(KASBON, 25_000, "2029-01-01")).toBe("too_far");
    expect(await engine.payKasbon(KASBON, 25_001, "2026-12-13")).toBe("over");
    expect(engine.snapshot().pay.step).toBe("cash");
  });

  test("within the limit: order.complete with the kasbon payment (its id is the kasbon id) and the due date", async () => {
    const { engine, store } = await boot();
    await toPay(engine);
    expect(await engine.payKasbon(KASBON, 15_000, "2026-12-13")).toBe("ok"); // part: 20.000 + 15.000 <= 40.000
    expect(engine.snapshot().pay.step).toBe("cash");
    expect(await engine.payKasbon(KASBON, 10_000, "2026-12-13")).toBe("multiple");
    await engine.payCash(10_000);
    expect(engine.snapshot().pay.step).toBe("done");
    const complete = (await pending(store)).find((m) => m.type === "order.complete");
    const payload = complete?.payload as { payments: Array<Record<string, unknown>> };
    const kasbon = payload.payments.find((p) => p.method_code === "receivable");
    expect(kasbon).toMatchObject({ amount: 15_000, due_date: "2026-12-13" });
    expect(kasbon).not.toHaveProperty("tendered");
    expect(complete?.approvals ?? []).toEqual([]);
    // The new kasbon counts at once, before the server answers.
    await engine.closePay();
    expect(engine.snapshot().kasbon.map((k) => [k.id, k.outstanding, k.pending])).toEqual([
      ["k-old", 20_000, false],
      [String(kasbon?.id), 15_000, true],
    ]);
  });

  test("over the limit asks a supervisor; the approval names the kasbon id", async () => {
    const { engine, store } = await boot();
    await toPay(engine);
    expect(await engine.payKasbon(KASBON, 25_000, "2026-12-13")).toBe("needs_approval"); // 20.000 + 25.000 > 40.000
    const grant: ApprovalGrant = {
      permission: "receivable.over_limit",
      approver_id: "staff-supervisor",
      approver_name: "Sinta",
      approved_at: NOW.toISOString(),
      approver_limit_bp: 0,
    };
    expect(
      await engine.payKasbon(KASBON, 25_000, "2026-12-13", { ...grant, approved_at: "2026-12-06T02:58:00Z" }),
    ).toBe("expired");
    expect(await engine.payKasbon(KASBON, 25_000, "2026-12-13", grant)).toBe("ok");
    expect(engine.snapshot().pay.step).toBe("done");
    const complete = (await pending(store)).find((m) => m.type === "order.complete");
    const kasbonId = (complete?.payload as { payments: Array<{ id: string }> } | undefined)?.payments[0].id;
    expect(complete?.approvals).toEqual([
      expect.objectContaining({
        permission: "receivable.over_limit",
        approver_id: "staff-supervisor",
        target_id: kasbonId,
      }),
    ]);
  });

  test("a person with receivable.over_limit gives kasbon above the limit without a PIN", async () => {
    const { engine } = await boot(["receivable.over_limit"]);
    await toPay(engine);
    expect(await engine.payKasbon(KASBON, 25_000, "2026-12-13")).toBe("ok");
  });

  test("the customer cannot be changed once a kasbon for them is entered", async () => {
    const { engine } = await boot();
    await toPay(engine);
    await engine.payKasbon(KASBON, 10_000, "2026-12-13");
    expect(await engine.setCustomer(null)).toBe("locked");
  });
});

describe("kasbon repayment (US-112)", () => {
  test("cash needs the open shift; then receivable.payment to that shift, and the kasbon left on the slip", async () => {
    const { engine, store } = await boot();
    const input = {
      customerId: RINA.id,
      amount: 15_000,
      method_code: "cash",
      method_name: "Tunai",
      kind: "cash" as const,
      tendered: 20_000,
    };
    expect(await engine.repayKasbon(input)).toEqual({ ok: false, reason: "no_shift" });
    await engine.startShift(50_000);
    const shift = engine.snapshot().shift;
    const r = await engine.repayKasbon(input);
    if (!r.ok) throw new Error(r.reason);
    const m = (await pending(store)).find((x) => x.type === "receivable.payment");
    expect(m?.payload).toEqual({
      customer_id: RINA.id,
      shift_id: shift?.id,
      payments: [
        expect.objectContaining({
          receivable_id: "k-old",
          method_code: "cash",
          amount: 15_000,
          tendered: 20_000,
          change_due: 5_000,
        }),
      ],
    });
    expect(engine.snapshot().kasbon.map((k) => [k.id, k.outstanding])).toEqual([["k-old", 5_000]]);
    expect(r.receipt?.banner).toBe("PELUNASAN KASBON");
    expect(r.receipt?.notes).toEqual([{ label: "Sisa kasbon", value: "Rp5.000" }]);
    expect(r.receipt?.change).toBe(5_000);
    expect(await engine.repayKasbon({ ...input, amount: 5_001, tendered: 5_001 })).toEqual({
      ok: false,
      reason: "over",
    });
  });

  test("a transfer repayment needs no shift and pays the kasbon off", async () => {
    const { engine, store } = await boot();
    const r = await engine.repayKasbon({
      customerId: RINA.id,
      amount: 20_000,
      method_code: "bca",
      method_name: "Transfer BCA",
      kind: "manual",
      tendered: 20_000,
      reference: "TRX-9",
    });
    if (!r.ok) throw new Error(r.reason);
    expect((await pending(store)).map((m) => m.type)).toEqual(["receivable.payment"]);
    expect(engine.snapshot().kasbon).toEqual([]);
    expect(r.repayment.outstandingAfter).toBe(0);
  });
});
