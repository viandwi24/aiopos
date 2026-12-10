import { describe, expect, test } from "bun:test";
import { IDBFactory } from "fake-indexeddb";
import { type Deps, totals } from "./cart";
import { DISCOUNT_PRESETS_TABLE, presetInput } from "./discounts";
import { CashierEngine } from "./engine";
import { CASHIER, IDENTITY } from "./fixtures";
import { PAYMENT_METHODS_TABLE } from "./methods";
import { inlineVerifier } from "./pin/inline";
import { PinLogin } from "./pin/login";
import { makePhc } from "./pin/make";
import { CashierRepository, inPageLocks, META } from "./repository";
import { STAFF_TABLE, type StaffRow } from "./staff";
import { openCashierStore } from "./store";

let seq = 0;
let clock = Date.parse("2026-12-09T03:00:00.000Z");
const deps: Deps = {
  id: () => `0193a6f2-6000-7000-8000-${String(++seq).padStart(12, "0")}`,
  now: () => new Date(clock),
};
const LIGHT = { m: 64, t: 1, p: 1 };
const SPV = "0193a6f2-0000-7000-8000-000000000020";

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

async function boot() {
  clock = Date.parse("2026-12-09T03:00:00.000Z");
  const store = await openCashierStore(new IDBFactory());
  await store.setMeta(META.device, IDENTITY);
  await store.setMeta(META.settings, { tax_rate_bp: 0, shift_required: false });
  await store.setMeta(META.session, CASHIER);
  await store.write({
    puts: [
      { table: STAFF_TABLE, row: staff(CASHIER.membership_id, "Sari", "4821") },
      {
        table: STAFF_TABLE,
        row: staff(SPV, "Budi", "135790", {
          role: "supervisor",
          permissions: ["order.discount", "cash.pay_out"],
          discount_limit_bp: 2000,
        }),
      },
      {
        table: "products",
        row: { id: "p1", name: "Es Teh", category_id: null, kind: "item", modifier_group_ids: ["g1"] },
      },
      {
        table: "product_variants",
        row: {
          id: "v1",
          product_id: "p1",
          name: "Std",
          sku: "T",
          barcode: null,
          price: 10_000,
          is_default: true,
        },
      },
      { table: "products", row: { id: "p2", name: "Nasi", category_id: null, kind: "item" } },
      {
        table: "product_variants",
        row: {
          id: "v2",
          product_id: "p2",
          name: "Std",
          sku: "N",
          barcode: null,
          price: 40_000,
          is_default: true,
        },
      },
      {
        table: "modifier_groups",
        row: {
          id: "g1",
          name: "Gula",
          min_select: 1,
          max_select: 1,
          options: [
            { id: "o1", name: "Sedikit", price_delta: 0 },
            { id: "o2", name: "Ekstra", price_delta: 2_000 },
          ],
        },
      },
      { table: PAYMENT_METHODS_TABLE, row: { id: "m1", code: "cash", name: "Tunai", kind: "cash", sort: 0 } },
      {
        table: PAYMENT_METHODS_TABLE,
        row: { id: "m2", code: "transfer_bca", name: "Transfer BCA", kind: "manual", sort: 1 },
      },
    ],
  });
  const locks = inPageLocks();
  const login = new PinLogin(store, inlineVerifier, { locks, now: () => clock });
  const repo = new CashierRepository(store, locks);
  const engine = new CashierEngine(repo, deps, {}, login);
  await engine.init();
  return { engine, store, repo };
}

function cartTotal(engine: CashierEngine): number {
  const cart = engine.snapshot().cart;
  return cart ? totals(cart).total : -1;
}

const pending = async (store: Awaited<ReturnType<typeof boot>>["store"]) => store.pendingMutations();

describe("modifiers in the cashier (CORE-09)", () => {
  test("a product with groups asks for the options; the chosen option prices the line", async () => {
    const { engine } = await boot();
    expect(engine.tap("p1")).toBe("choose_options");
    expect(engine.snapshot().options).toEqual({ productId: "p1" });
    expect(engine.addWithOptions("p1", "v1", {})).toBe("invalid"); // required group
    expect(engine.addWithOptions("p1", "v1", { g1: ["o2"] })).toBe("added");
    expect(engine.snapshot().options).toBeNull();
    const line = engine.snapshot().cart?.lines[0];
    expect(line?.modifiers?.map((m) => m.name)).toEqual(["Ekstra"]);
    expect(cartTotal(engine)).toBe(12_000);
  });
});

describe("discount above the limit (CORE-12 + CORE-07)", () => {
  test("cashier 0%: 10% needs a supervisor; the grant is written with the order", async () => {
    const { engine, store } = await boot();
    engine.tap("p2");
    const input = { kind: "percent" as const, value: 1000, reason: "Pelanggan tetap" };
    const first = await engine.applyDiscount("order", input);
    expect(first).toEqual({ ok: false, reason: "needs_approval", minBp: 1000 });
    expect(
      (await engine.approvalChoices({ permission: "order.discount", minDiscountBp: 1000 })).map((c) => c.id),
    ).toEqual([SPV]);
    expect(
      await engine.approve(SPV, "000000", { permission: "order.discount", minDiscountBp: 1000 }),
    ).toMatchObject({ ok: false });
    const ok = await engine.approve(SPV, "135790", { permission: "order.discount", minDiscountBp: 1000 });
    if (!ok.ok) throw new Error("approval failed");
    expect(await engine.applyDiscount("order", input, ok.grant)).toEqual({ ok: true });
    expect(cartTotal(engine)).toBe(36_000);
    // The signed-in cashier is still Sari, not the supervisor.
    expect((await store.getMeta(META.session)) as unknown).toMatchObject({
      membership_id: CASHIER.membership_id,
    });
    await engine.startPay();
    await engine.payCash(36_000);
    const complete = (await pending(store)).find((m) => m.type === "order.complete");
    expect(complete?.approvals).toEqual([
      expect.objectContaining({ permission: "order.discount", approver_id: SPV }),
    ]);
    const payload = complete?.payload as { discounts: Array<{ id: string }> };
    expect(complete?.approvals?.[0].target_id).toBe(payload.discounts[0].id);
  });

  test("a reason typed as modul:... in the manual path is refused and buys nothing", async () => {
    const { engine } = await boot();
    engine.tap("p2");
    const forged = { kind: "percent" as const, value: 10000, reason: "modul:promo:x" };
    expect(await engine.applyDiscount("order", forged)).toEqual({ ok: false, reason: "reserved_reason" });
    expect(await engine.applyDiscount("order", { ...forged, reason: "  Modul:poin:5" })).toEqual({
      ok: false,
      reason: "reserved_reason",
    });
    expect(engine.snapshot().cart?.discount).toBeFalsy();
    // A normal reason over the limit still asks for a supervisor.
    expect(await engine.applyDiscount("order", { ...forged, reason: "teman" })).toMatchObject({
      ok: false,
      reason: "needs_approval",
    });
  });

  test("a module discount through the module path needs no PIN, is flagged, and stays exempt when asked again", async () => {
    const { engine } = await boot();
    engine.tap("p2");
    const input = { kind: "percent" as const, value: 1000, reason: "modul:promo:abc" };
    expect(await engine.applyModuleDiscount("order", input)).toEqual({ ok: true });
    expect(engine.snapshot().cart?.discount?.module).toBe(true);
    // The module path itself refuses a reason without the prefix.
    expect(await engine.applyModuleDiscount("order", { ...input, reason: "teman" })).toEqual({
      ok: false,
      reason: "not_allowed",
    });
  });

  test("a grant older than 60 seconds is refused", async () => {
    const { engine } = await boot();
    engine.tap("p2");
    const ok = await engine.approve(SPV, "135790", { permission: "order.discount", minDiscountBp: 1000 });
    if (!ok.ok) throw new Error("approval failed");
    clock += 61_000;
    expect(
      await engine.applyDiscount("order", { kind: "percent", value: 1000, reason: "x" }, ok.grant),
    ).toEqual({ ok: false, reason: "expired" });
  });

  test("the cashier cannot approve their own discount", async () => {
    const { engine } = await boot();
    expect(
      await engine.approvalChoices({ permission: "order.discount", minDiscountBp: 100 }),
    ).not.toContainEqual(expect.objectContaining({ id: CASHIER.membership_id }));
    expect(
      await engine.approve(CASHIER.membership_id, "4821", {
        permission: "order.discount",
        minDiscountBp: 100,
      }),
    ).toEqual({ ok: false, reason: "not_allowed" });
  });
});

describe("mixed payment (CORE-19)", () => {
  test("transfer part with a reference, then cash with change; zero-amount cash is never sent", async () => {
    const { engine, store } = await boot();
    engine.tap("p2"); // 40.000
    await engine.startPay();
    const [cash, bca] = engine.snapshot().paymentMethods;
    expect(bca.name).toBe("Transfer BCA");
    await engine.payWith(bca, 50_000, { partial: true });
    expect(engine.snapshot().pay.error).toBe("over"); // only cash gives change
    await engine.payWith(bca, 15_000, { partial: true, reference: " TRX-99 " });
    expect(engine.snapshot().pay.tenders).toHaveLength(1);
    await engine.payWith(cash, 20_000);
    expect(engine.snapshot().pay.error).toBe("short");
    await engine.payWith(cash, 30_000);
    const sale = engine.snapshot().pay.sale;
    expect(sale?.change).toBe(5_000);
    const complete = (await pending(store)).find((m) => m.type === "order.complete");
    const payments = (complete?.payload as { payments: Array<Record<string, unknown>> } | undefined)
      ?.payments;
    expect(payments).toEqual([
      expect.objectContaining({ method_code: "transfer_bca", amount: 15_000, reference: "TRX-99" }),
      expect.objectContaining({ method_code: "cash", amount: 25_000, tendered: 30_000, change_due: 5_000 }),
    ]);
  });

  test("a partial payment can be taken back before the order is covered", async () => {
    const { engine } = await boot();
    engine.tap("p2");
    await engine.startPay();
    const bca = engine.snapshot().paymentMethods[1];
    await engine.payWith(bca, 10_000, { partial: true });
    const id = engine.snapshot().pay.tenders[0].id;
    engine.removeTender(id);
    expect(engine.snapshot().pay.tenders).toEqual([]);
  });
});

describe("cash out without permission (CORE-26 + CORE-07)", () => {
  test("asks for approval, then records with the approver as the movement's approval", async () => {
    const { engine, store } = await boot();
    await engine.startShift(100_000);
    const input = {
      kind: "pay_out" as const,
      amount: 20_000,
      category: "belanja" as const,
      note: "Beli es batu",
    };
    expect(await engine.recordCash(input)).toBe("needs_approval");
    const ok = await engine.approve(SPV, "135790", { permission: "cash.pay_out" });
    if (!ok.ok) throw new Error("approval failed");
    expect(await engine.recordCash(input, ok.grant)).toBe("ok");
    const m = (await pending(store)).find((x) => x.type === "cash.movement");
    expect(m?.approvals?.[0]).toMatchObject({
      permission: "cash.pay_out",
      approver_id: SPV,
      target_id: (m?.payload as { id: string } | undefined)?.id,
    });
  });
});

describe("shift note after a blind close (CORE-27 rule 3)", () => {
  test("a note request of this person is shown and sent as shift.note", async () => {
    const { engine, repo, store } = await boot();
    await repo.recordNoteRequests([
      { shift_id: "0193a6f2-0000-7000-8000-0000000000aa", closed_by: CASHIER.membership_id },
    ]);
    await engine.refreshNoteRequests();
    expect(engine.snapshot().noteRequests).toHaveLength(1);
    expect(await engine.sendShiftNote("0193a6f2-0000-7000-8000-0000000000aa", "  ")).toBe("invalid");
    expect(await engine.sendShiftNote("0193a6f2-0000-7000-8000-0000000000aa", "Uang kembalian salah")).toBe(
      "ok",
    );
    expect(engine.snapshot().noteRequests).toEqual([]);
    const note = (await pending(store)).find((x) => x.type === "shift.note");
    expect(note?.payload).toEqual({
      shift_id: "0193a6f2-0000-7000-8000-0000000000aa",
      close_note: "Uang kembalian salah",
    });
  });
});

describe("history (CORE-34)", () => {
  test("a paid order is listed with its lines and payments", async () => {
    const { engine } = await boot();
    engine.tap("p2");
    await engine.startPay();
    await engine.payCash(50_000);
    const [entry] = await engine.history();
    expect(entry).toMatchObject({ total: 40_000, lines: [expect.objectContaining({ name: "Nasi" })] });
    expect(entry.payments[0]).toMatchObject({ method_code: "cash", amount: 40_000, change_due: 10_000 });
  });
});

describe("ready-made discounts (PAR-02)", () => {
  const member = { id: "pr1", name: "Member 10%", kind: "percent", value: 1000, scope: "both", sort: 0 };

  test("PAR-02 without presets the state has none (the dialog is as before)", async () => {
    const { engine } = await boot();
    expect(engine.snapshot().discountPresets).toEqual([]);
  });

  test("PAR-02 a preset is an ordinary discount: the cashier limit and the supervisor PIN still apply, and the reason is preset:<name>", async () => {
    const { engine, store } = await boot();
    await store.write({ puts: [{ table: DISCOUNT_PRESETS_TABLE, row: member }] });
    await engine.refreshData();
    expect(engine.snapshot().discountPresets.map((p) => p.name)).toEqual(["Member 10%"]);
    engine.tap("p2"); // 40.000
    const input = presetInput(engine.snapshot().discountPresets[0]);
    expect(input).toEqual({ kind: "percent", value: 1000, reason: "preset:Member 10%" });
    // Cashier 0%: no new authority from the preset.
    expect(await engine.applyDiscount("order", input)).toEqual({
      ok: false,
      reason: "needs_approval",
      minBp: 1000,
    });
    const ok = await engine.approve(SPV, "135790", { permission: "order.discount", minDiscountBp: 1000 });
    if (!ok.ok) throw new Error("approval failed");
    expect(await engine.applyDiscount("order", input, ok.grant)).toEqual({ ok: true });
    expect(cartTotal(engine)).toBe(36_000); // the same total as the typed 10%
    await engine.startPay();
    await engine.payCash(36_000);
    const complete = (await pending(store)).find((m) => m.type === "order.complete");
    const payload = complete?.payload as {
      discounts: Array<{ kind: string; value: number; reason: string }>;
    };
    expect(payload.discounts).toEqual([
      expect.objectContaining({ kind: "percent", value: 1000, reason: "preset:Member 10%" }),
    ]);
  });

  test("PAR-02 a preset switched off on the server disappears after the next refresh", async () => {
    const { engine, store } = await boot();
    await store.write({ puts: [{ table: DISCOUNT_PRESETS_TABLE, row: member }] });
    await engine.refreshData();
    await store.write({
      puts: [{ table: DISCOUNT_PRESETS_TABLE, row: { ...member, archived_at: "2026-12-09T03:00:00Z" } }],
    });
    await engine.refreshData();
    expect(engine.snapshot().discountPresets).toEqual([]);
  });
});
