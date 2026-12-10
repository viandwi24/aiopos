// The advanced receipt options (PAR-19): every option is off until the owner turns it on, and each one changes
// the receipt it names and nothing else. The digital receipt reads the same options (apps/web receipts/view.test.ts).
import { afterEach, describe, expect, test } from "bun:test";
import { emptyCart, line, NO_TAX, SETTINGS } from "../fixtures";
import { historyReceipt } from "../history";
import type { Cart, CashierSettings, Sale } from "../types";
import { buildReceipt } from "./receipt";
import { registerReceiptExtraLines } from "./receipt-lines";

const sale = (over: Partial<Sale> = {}): Sale => ({
  order_id: "o1",
  number: "KMG-K1-261206-0042",
  total: 42_180,
  tendered: 50_000,
  change: 7_820,
  paid_at: "2026-12-06T03:05:00.000Z",
  ...over,
});

function cart(over: Partial<Cart> = {}): Cart {
  const c = emptyCart({ ...NO_TAX, tax_rate_bp: 1100 });
  c.lines = [
    line(1, 18_000, 2000, { product_name: "Americano" }),
    line(2, 20_000, 1500, { product_name: "Roti" }),
  ];
  return { ...c, ...over };
}

const settingsWith = (receipt: NonNullable<CashierSettings["receipt"]>): CashierSettings => ({
  ...SETTINGS,
  receipt: { ...SETTINGS.receipt, ...receipt },
});

describe("advanced receipt options", () => {
  const unregister: Array<() => void> = [];
  afterEach(() => {
    for (const u of unregister.splice(0)) u();
  });

  test("a business that touched nothing gets the receipt of before, with the tax percent on the tax row", () => {
    const r = buildReceipt({ cart: cart(), sale: sale(), settings: SETTINGS, cashierName: "Sari" });
    expect(r.receiptNo).toBe("KMG-K1-261206-0042");
    expect(r.sequence).toBeUndefined();
    expect(r.totalQty).toBeUndefined();
    expect(r.customerAddress).toBeUndefined();
    expect(r.signature).toBeUndefined();
    expect(r.notes).toBeUndefined();
    expect(r.taxPercent).toBe("11");
  });

  test("total quantity sums the active lines, fractions included", () => {
    const r = buildReceipt({
      cart: cart(),
      sale: sale(),
      settings: settingsWith({ show_total_qty: true }),
      cashierName: "Sari",
    });
    expect(r.totalQty).toBe(3.5);
  });

  test("hide_tax_percent leaves only the word Pajak", () => {
    const shown = buildReceipt({ cart: cart(), sale: sale(), settings: SETTINGS, cashierName: "Sari" });
    const hidden = buildReceipt({
      cart: cart(),
      sale: sale(),
      settings: settingsWith({ hide_tax_percent: true }),
      cashierName: "Sari",
    });
    expect(shown.taxPercent).toBe("11");
    expect(hidden.taxPercent).toBeUndefined();
  });

  test("a business without tax prints no percent", () => {
    const c = emptyCart(NO_TAX);
    c.lines = [line(1, 18_000)];
    const r = buildReceipt({ cart: c, sale: sale(), settings: SETTINGS, cashierName: "Sari" });
    expect(r.taxPercent).toBeUndefined();
  });

  test("the customer address needs the option, the customer, and an address", () => {
    const withAddress = cart({
      customer: { id: "c1", name: "Bu Sari", phone: null, address: "Jl. Melati 1" },
    });
    const on = settingsWith({ show_customer_address: true });
    expect(
      buildReceipt({ cart: withAddress, sale: sale(), settings: on, cashierName: "S" }).customerAddress,
    ).toBe("Jl. Melati 1");
    expect(
      buildReceipt({ cart: withAddress, sale: sale(), settings: SETTINGS, cashierName: "S" }).customerAddress,
    ).toBeUndefined();
    const noAddress = cart({ customer: { id: "c1", name: "Bu Sari", phone: null } });
    expect(
      buildReceipt({ cart: noAddress, sale: sale(), settings: on, cashierName: "S" }).customerAddress,
    ).toBeUndefined();
    expect(
      buildReceipt({ cart: cart(), sale: sale(), settings: on, cashierName: "S" }).customerAddress,
    ).toBeUndefined();
  });

  test("the signature box only follows a sale that has a kasbon payment", () => {
    const on = settingsWith({ show_debt_signature: true });
    const kasbon = sale({
      payments: [
        {
          id: "p1",
          method_code: "kasbon",
          method_name: "Kasbon",
          kind: "receivable",
          amount: 42_180,
          due_date: "2026-12-13",
        },
      ],
    });
    expect(buildReceipt({ cart: cart(), sale: kasbon, settings: on, cashierName: "S" }).signature).toBe(true);
    expect(
      buildReceipt({ cart: cart(), sale: sale(), settings: on, cashierName: "S" }).signature,
    ).toBeUndefined();
    expect(
      buildReceipt({ cart: cart(), sale: kasbon, settings: SETTINGS, cashierName: "S" }).signature,
    ).toBeUndefined();
  });

  test("the sequence and the prefix change what is shown, not the stored number", () => {
    const r = buildReceipt({
      cart: cart(),
      sale: sale(),
      settings: settingsWith({ show_sequence: true, number_prefix: "TK-" }),
      cashierName: "S",
    });
    expect(r.receiptNo).toBe("TK-KMG-K1-261206-0042");
    expect(r.sequence).toBe("42");
  });

  test("points come from the receipt.extra_lines hook, only when asked for, at most three rows", () => {
    unregister.push(
      registerReceiptExtraLines(() => [
        { label: "Sisa poin", value: "120" },
        { label: "b", value: "1" },
        { label: "c", value: "2" },
      ]),
      registerReceiptExtraLines(() => [{ label: "d", value: "3" }]),
      registerReceiptExtraLines(() => {
        throw new Error("a module must never stop a print");
      }),
    );
    const on = buildReceipt({
      cart: cart(),
      sale: sale(),
      settings: settingsWith({ show_points: true }),
      cashierName: "S",
    });
    expect(on.notes?.map((n) => n.label)).toEqual(["Sisa poin", "b", "c"]);
    const off = buildReceipt({ cart: cart(), sale: sale(), settings: SETTINGS, cashierName: "S" });
    expect(off.notes).toBeUndefined();
  });

  test("a reprint from history follows the options that need only the stored order", () => {
    const entry = {
      id: "o1",
      number: "KMG-K1-261206-0042",
      order_type: null,
      shift_id: null,
      created_by: "m1",
      closed_at: "2026-12-06T03:05:00.000Z",
      subtotal: 10_000,
      discount_total: 0,
      service_charge_total: 0,
      tax_total: 0,
      rounding: 0,
      total: 10_000,
      tax_inclusive: false,
      lines: [
        {
          id: "l1",
          name: "Kopi",
          qty_milli: 2500,
          unit_price: 4000,
          modifiers: [],
          note: "",
          discount: null,
        },
      ],
      discount: null,
      payments: [
        {
          id: "p1",
          method_code: "kasbon",
          method_name: "Kasbon",
          kind: "receivable" as const,
          amount: 10_000,
        },
      ],
      status: "paid",
      customer_name: "",
      receipt_token: null,
      names: {},
    };
    const on = settingsWith({
      show_sequence: true,
      show_total_qty: true,
      show_debt_signature: true,
      number_prefix: "TK-",
    });
    // biome-ignore lint/suspicious/noExplicitAny: a trimmed stored entry is enough for this test
    const r = historyReceipt(entry as any, on, "KMG");
    expect(r.receiptNo).toBe("TK-KMG-K1-261206-0042");
    expect(r.sequence).toBe("42");
    expect(r.totalQty).toBe(2.5);
    expect(r.signature).toBe(true);
  });
});
