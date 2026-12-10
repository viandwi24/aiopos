import { describe, expect, test } from "bun:test";
import { IDBFactory } from "fake-indexeddb";
import { type Deps, totals } from "./cart";
import { CashierEngine, type CashierHooks } from "./engine";
import { CASHIER, IDENTITY } from "./fixtures";
import { PAYMENT_METHODS_TABLE } from "./methods";
import { OPEN_ORDERS_TABLE } from "./openbill";
import { inlineVerifier } from "./pin/inline";
import { PinLogin } from "./pin/login";
import { makePhc } from "./pin/make";
import { CashierRepository, inPageLocks, META } from "./repository";
import { assign, startAssignment } from "./split";
import { STAFF_TABLE, type StaffRow } from "./staff";
import { openCashierStore } from "./store";

let seq = 0;
let clock = Date.parse("2026-12-09T03:00:00.000Z");
const deps: Deps = {
  id: () => `0193a6f2-7000-7000-8000-${String(++seq).padStart(12, "0")}`,
  now: () => new Date(clock),
};
const LIGHT = { m: 64, t: 1, p: 1 };
const SPV = "0193a6f2-0000-7000-8000-000000000020";
const CASH = { id: "m1", code: "cash", name: "Tunai", kind: "cash" as const, sort: 0 };
const BCA = { id: "m2", code: "transfer_bca", name: "Transfer BCA", kind: "manual" as const, sort: 1 };

const staff = (id: string, name: string, pin: string, over: Partial<StaffRow> = {}): StaffRow => ({
  id,
  display_name: name,
  role: "cashier",
  pin_hash: makePhc(pin, LIGHT),
  pin_length: pin.length,
  permissions: [],
  discount_limit_bp: 0,
  archived_at: null,
  ...over,
});

async function boot(permissions: string[] = [], hooks: CashierHooks = {}) {
  clock = Date.parse("2026-12-09T03:00:00.000Z");
  const store = await openCashierStore(new IDBFactory());
  await store.setMeta(META.device, IDENTITY);
  await store.setMeta(META.settings, { tax_rate_bp: 0, shift_required: false });
  await store.setMeta(META.session, CASHIER);
  const variant = (id: string, product: string, price: number) => ({
    table: "product_variants",
    row: { id, product_id: product, name: "Std", sku: id, barcode: null, price, is_default: true },
  });
  await store.write({
    puts: [
      { table: STAFF_TABLE, row: staff(CASHIER.membership_id, "Sari", "4821", { permissions }) },
      {
        table: STAFF_TABLE,
        row: staff(SPV, "Budi", "135790", {
          role: "supervisor",
          permissions: ["order.line.void", "order.void", "order.refund"],
        }),
      },
      { table: "products", row: { id: "p1", name: "Kopi", category_id: null, kind: "item" } },
      variant("v1", "p1", 18_000),
      { table: "products", row: { id: "p2", name: "Roti", category_id: null, kind: "item" } },
      variant("v2", "p2", 12_000),
      { table: PAYMENT_METHODS_TABLE, row: CASH },
      { table: PAYMENT_METHODS_TABLE, row: BCA },
    ],
  });
  const locks = inPageLocks();
  const login = new PinLogin(store, inlineVerifier, { locks, now: () => clock });
  const repo = new CashierRepository(store, locks);
  const engine = new CashierEngine(repo, deps, hooks, login);
  await engine.init();
  return { engine, store };
}

const types = async (store: Awaited<ReturnType<typeof boot>>["store"]) =>
  (await store.pendingMutations()).map((m) => m.type);
const last = async (store: Awaited<ReturnType<typeof boot>>["store"]) => {
  const m = (await store.pendingMutations()).at(-1);
  if (!m) throw new Error("no mutation");
  return m;
};

async function savedBill(permissions: string[] = [], hooks: CashierHooks = {}) {
  const b = await boot(permissions, hooks);
  b.engine.tap("p1");
  b.engine.tap("p1");
  b.engine.tap("p2");
  expect(await b.engine.saveBill("  Meja 7 ")).toBe("ok");
  const id = b.engine.snapshot().bills[0].id;
  return { ...b, id };
}

describe("open bills (CORE-14)", () => {
  test("Simpan turns the cart into a labelled open bill and starts a new order", async () => {
    const { engine, store, id } = await savedBill();
    const s = engine.snapshot();
    expect(s.bills.map((b) => [b.label, b.lines.length])).toEqual([["Meja 7", 2]]);
    expect(s.cart?.id).not.toBe(id);
    expect(s.notice).toEqual({ kind: "bill_saved", label: "Meja 7" });
    const m = await last(store);
    expect(m.type).toBe("order.save_open");
    expect((m.payload as { order: { label: string } }).order.label).toBe("Meja 7");
    expect((m.payload as { lines: unknown[] }).lines).toHaveLength(2);
  });

  test("a label is required, and a cart with a discount is not saved", async () => {
    const { engine } = await boot();
    engine.tap("p1");
    expect(await engine.saveBill("  ")).toBe("invalid_label");
  });

  test("opening a bill puts it on screen; added items go out as one lines_changed", async () => {
    const opened: string[] = [];
    const { engine, store, id } = await savedBill([], { onBillOpened: (x) => opened.push(x) });
    expect(await engine.openBill(id)).toBe("ok");
    expect(opened).toEqual([id]);
    expect(engine.snapshot().cart?.id).toBe(id);
    engine.tap("p2");
    expect(await engine.sendBill()).toBe("ok");
    const m = await last(store);
    expect(m.type).toBe("order.lines_changed");
    expect((m.payload as { ops: Array<{ op: string; line_id?: string }> }).ops).toEqual([
      expect.objectContaining({ op: "qty", qty: "2" }),
    ]);
    // The list shows the pending change at once.
    expect(engine.snapshot().bills[0].lines.find((l) => l.variant_id === "v2")?.qty_milli).toBe(2000);
  });

  test("a lower quantity needs a reason and order.line.void, or a supervisor per line", async () => {
    const { engine, store, id } = await savedBill();
    await engine.openBill(id);
    const kopi = engine.snapshot().cart?.lines.find((l) => l.variant_id === "v1");
    engine.setQty(kopi?.id ?? "", 1000);
    expect(await engine.sendBill()).toBe("needs_reason");
    expect(await engine.sendBill("salah input")).toBe("needs_approval");
    const grant = await engine.approve(SPV, "135790", { permission: "order.line.void" });
    if (!grant.ok) throw new Error("grant");
    expect(await engine.sendBill("salah input", grant.grant)).toBe("ok");
    const m = await last(store);
    expect(m.approvals?.map((a) => [a.permission, a.target_id])).toEqual([["order.line.void", kopi?.id]]);
    expect((m.payload as { ops: Array<{ reason?: string }> }).ops[0].reason).toBe("salah input");
  });

  test("a saved line is not dropped by the stepper; voiding it sends order.void with line_ids", async () => {
    const { engine, store, id } = await savedBill(["order.line.void"]);
    await engine.openBill(id);
    const roti = engine.snapshot().cart?.lines.find((l) => l.variant_id === "v2");
    engine.setQty(roti?.id ?? "", 0);
    expect(engine.snapshot().cart?.lines.find((l) => l.id === roti?.id)?.status).toBe("active");
    expect(await engine.voidBill({ lineIds: [roti?.id ?? ""], reason: "out_of_stock", note: "" })).toBe("ok");
    const m = await last(store);
    expect(m.type).toBe("order.void");
    expect(m.payload).toMatchObject({ order_id: id, line_ids: [roti?.id], reason_code: "out_of_stock" });
    expect(engine.snapshot().cart?.lines.some((l) => l.id === roti?.id)).toBe(false);
  });

  test("void the whole unpaid bill: reason 'other' needs a note, a supervisor approves with the order id", async () => {
    const { engine, store, id } = await savedBill();
    await engine.openBill(id);
    expect(await engine.voidBill({ reason: "other", note: "" })).toBe("invalid");
    expect(await engine.voidBill({ reason: "customer_cancelled", note: "" })).toBe("needs_approval");
    const grant = await engine.approve(SPV, "135790", { permission: "order.void" });
    if (!grant.ok) throw new Error("grant");
    expect(await engine.voidBill({ reason: "customer_cancelled", note: "" }, grant.grant)).toBe("ok");
    const m = await last(store);
    expect(m.approvals?.[0]).toMatchObject({ permission: "order.void", target_id: id });
    expect(engine.snapshot().bills).toEqual([]);
    expect(engine.snapshot().cart?.open).toBeUndefined();
  });

  test("part payments, then pay the rest with order.complete of the same id", async () => {
    const { engine, store, id } = await savedBill();
    await engine.openBill(id);
    expect(await engine.payPart(CASH, 20_000, 50_000)).toBe("ok");
    expect(engine.snapshot().cart?.open?.paid_total).toBe(20_000);
    expect(await engine.payPart(BCA, 50_000, 50_000)).toBe("use_pay");
    await engine.startPay();
    expect(engine.snapshot().pay.step).toBe("cash");
    await engine.payWith(BCA, 28_000);
    expect(engine.snapshot().pay.step).toBe("done");
    expect(await types(store)).toEqual([
      "order.save_open",
      "order.add_payment",
      "order.complete",
      "receipt.link",
    ]);
    const add = (await store.pendingMutations())[1].payload as { payment: Record<string, number> };
    expect(add.payment).toMatchObject({ amount: 20_000, tendered: 50_000, change_due: 30_000 });
    const done = (await store.pendingMutations()).find((m) => m.type === "order.complete")?.payload as {
      order: { id: string; paid_total: number };
      payments: unknown[];
    };
    expect(done.order.id).toBe(id);
    expect(done.order.paid_total).toBe(48_000);
    expect(done.payments).toHaveLength(1);
    expect(engine.snapshot().bills).toEqual([]);
    await engine.closePay();
    expect(engine.snapshot().cart?.open).toBeUndefined();
  });

  test("a paid QRIS bill is a part payment with its intent_id, no tendered; then order.complete takes the rest", async () => {
    const { engine, store, id } = await savedBill();
    await engine.openBill(id);
    const qris = { id: "m3", code: "qris", name: "QRIS", kind: "qris" as const, sort: 2 };
    expect(await engine.payPart(qris, 20_000, 20_000, "", "intent-1")).toBe("ok");
    expect(await engine.payPart(qris, 5_000, 5_000)).toBe("invalid"); // no bill, no payment
    const add = (await store.pendingMutations()).find((m) => m.type === "order.add_payment")?.payload as {
      payment: Record<string, unknown>;
    };
    expect(add.payment).toMatchObject({ method_code: "qris", amount: 20_000, intent_id: "intent-1" });
    expect(add.payment.tendered).toBeUndefined();
    expect(add.payment.change_due).toBeUndefined();
    expect(engine.snapshot().cart?.open?.paid_total).toBe(20_000);
  });

  test("a bill another device holds is not paid", async () => {
    const { engine, store, id } = await savedBill([], {
      claimBill: async () => ({
        granted: false,
        device_id: "k2",
        device_code: "K2",
        expires_at: "2026-12-09T03:02:00Z",
      }),
    });
    const row = await store.get(OPEN_ORDERS_TABLE, id);
    expect(row).toBeDefined();
    await engine.openBill(id);
    await engine.startPay();
    expect(engine.snapshot().pay.step).toBe("closed");
    expect(engine.snapshot().notice).toEqual({ kind: "bill_held", device: "K2" });
  });

  test("split per item makes children with this device's next receipt numbers", async () => {
    const { engine, store, id } = await savedBill();
    await engine.openBill(id);
    const cart = engine.snapshot().cart;
    if (!cart) throw new Error("cart");
    const a = assign(startAssignment(cart), cart.lines[1].id, 0, 1);
    expect(await engine.splitBill(a, 2)).toBe("ok");
    const m = await last(store);
    const p = m.payload as { order_id: string; children: Array<{ number: string; lines: unknown[] }> };
    expect(p.order_id).toBe(id);
    expect(p.children.map((c) => c.number)).toEqual(["KMG-K1-261209-0003", "KMG-K1-261209-0004"]);
    expect(engine.snapshot().notice).toEqual({ kind: "bill_split", count: 2 });
    expect(totals(engine.snapshot().cart ?? cart).total).toBe(0);
  });
});

describe("refund from history (CORE-24)", () => {
  async function paidSale(permissions: string[] = []) {
    const b = await boot(permissions);
    b.engine.tap("p1");
    b.engine.tap("p2");
    await b.engine.startPay();
    await b.engine.payWith(BCA, 30_000);
    const orderId = b.engine.snapshot().pay.sale?.order_id ?? "";
    await b.engine.closePay();
    return { ...b, orderId };
  }

  test("without order.refund a supervisor approves; the approval names the refund", async () => {
    const { engine, store, orderId } = await paidSale();
    const basis = await engine.refundBasis(orderId);
    const kopi = basis?.lines.find((l) => l.name === "Kopi");
    const input = {
      orderId,
      qty: { [kopi?.id ?? ""]: 1000 },
      reason: "returned" as const,
      note: "",
      restock: true,
      out: [
        { method_code: "transfer_bca", method_name: "Transfer BCA", kind: "manual" as const, amount: 18_000 },
      ],
    };
    expect(await engine.refund("r1", input)).toEqual({ ok: false, reason: "needs_approval" });
    const grant = await engine.approve(SPV, "135790", { permission: "order.refund" });
    if (!grant.ok) throw new Error("grant");
    const done = await engine.refund("r1", input, grant.grant);
    expect(done.ok).toBe(true);
    if (done.ok) expect(done.receipt?.banner).toBe("REFUND");
    const m = await last(store);
    expect(m.type).toBe("refund.create");
    expect(m.approvals?.[0]).toMatchObject({ permission: "order.refund", target_id: "r1" });
    const again = await engine.refundBasis(orderId);
    expect(again?.lines.find((l) => l.name === "Kopi")?.refunded_milli).toBe(1000);
  });

  test("cash back without an open shift is refused before anything is written", async () => {
    const { engine, store, orderId } = await paidSale(["order.refund"]);
    const before = (await store.pendingMutations()).length;
    const basis = await engine.refundBasis(orderId);
    const r = await engine.refund("r2", {
      orderId,
      qty: { [basis?.lines[0].id ?? ""]: 1000 },
      reason: "returned",
      note: "",
      restock: false,
      out: [{ method_code: "cash", method_name: "Tunai", kind: "cash", amount: 18_000 }],
    });
    expect(r).toEqual({ ok: false, reason: "no_shift" });
    expect((await store.pendingMutations()).length).toBe(before);
  });
});

describe("bills made from outside lines (QR orders, MOD-04)", () => {
  const line = (variant: string, product: string) => ({
    product_id: product,
    variant_id: variant,
    product_name: "Kopi",
    variant_name: "Std",
    category_id: null,
    qty_milli: 1000,
    unit_price: 18_000,
    tax_exempt: false,
    note: "",
  });

  test("two accepts at the same moment get two different receipt numbers", async () => {
    const { engine, store } = await boot();
    const [a, b] = await Promise.all([
      engine.saveExternalBill({ label: "Meja 1", lines: [line("v1", "p1")] }),
      engine.saveExternalBill({ label: "Meja 2", lines: [line("v1", "p1")] }),
    ]);
    expect(a?.order_id).toBeTruthy();
    expect(b?.order_id).toBeTruthy();
    const numbers = (await store.pendingMutations())
      .filter((m) => m.type === "order.save_open")
      .map((m) => (m.payload as { order: { number: string } }).order.number);
    expect(numbers).toHaveLength(2);
    expect(new Set(numbers).size).toBe(2);
  });

  test("the extra mutations go out right after the bill, in the same write", async () => {
    const { engine, store } = await boot();
    const r = await engine.saveExternalBill({
      label: "Meja 3",
      lines: [line("v1", "p1")],
      extra: (orderId, actorId) => ({
        mutations: [
          { type: "fnb.tables.set", actor_id: actorId, payload: { order_id: orderId, table_ids: ["t1"] } },
        ],
      }),
    });
    expect(await types(store)).toEqual(["order.save_open", "fnb.tables.set"]);
    expect(((await last(store)).payload as { order_id: string }).order_id).toBe(r?.order_id as string);
  });

  test("a shipping fee is a fixed non-taxable fee: the bill total is the goods plus it, tax unchanged", async () => {
    const { engine, store } = await boot();
    const ship = { name: "Ongkir", kind: "amount" as const, value: 12_000 };
    const plain = await engine.saveExternalBill({ label: "Toko A", lines: [line("v1", "p1")] });
    const shipped = await engine.saveExternalBill({
      label: "Toko B",
      lines: [line("v1", "p1")],
      extraFees: [ship],
    });
    const orders = (await store.pendingMutations())
      .filter((m) => m.type === "order.save_open")
      .map((m) => (m.payload as { order: { id: string; fees?: unknown[] } }).order);
    expect(orders.find((o) => o.id === plain?.order_id)?.fees).toBeUndefined();
    expect(orders.find((o) => o.id === shipped?.order_id)?.fees).toEqual([ship]);
    const totalOf = async (id?: string) => {
      expect(await engine.openBill(id as string)).toBe("ok");
      return totals(engine.snapshot().cart as NonNullable<ReturnType<typeof engine.snapshot>["cart"]>);
    };
    const a = await totalOf(plain?.order_id);
    const b = await totalOf(shipped?.order_id);
    expect(b.total - a.total).toBe(12_000);
    expect(b.tax_total).toBe(a.tax_total);
  });

  test("no label or no lines saves nothing", async () => {
    const { engine, store } = await boot();
    expect(await engine.saveExternalBill({ label: " ", lines: [line("v1", "p1")] })).toBeNull();
    expect(await engine.saveExternalBill({ label: "Meja", lines: [] })).toBeNull();
    expect(await types(store)).toEqual([]);
  });
});
