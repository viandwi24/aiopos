import { describe, expect, test } from "bun:test";
import { receiptUrl } from "@pos/contracts";
import { emptyCart, line, NO_TAX, SETTINGS } from "../fixtures";
import type { CashierSettings, Sale } from "../types";
import { buildReceipt } from "./receipt";
import { partReceipt } from "./slips";

const cart = () => {
  const c = emptyCart(NO_TAX);
  c.lines = [
    line(1, 30_000, 1000, { product_name: "Nasi Goreng" }),
    line(2, 20_000, 1000, { product_name: "Teh" }),
  ];
  return c;
};

const sale: Sale = {
  order_id: "o1",
  number: "KMG-K1-261206-0001",
  total: 50_000,
  tendered: 20_000,
  change: 0,
  paid_at: "2026-12-06T03:05:00.000Z",
  receipt_token: "AbCdEfGhIjKlMnOpQrStUg",
  customer: { id: "c-1", name: "Bu Rina", phone: "081234567890" },
  payments: [
    {
      id: "p1",
      method_code: "cash",
      method_name: "Tunai",
      kind: "cash",
      amount: 20_000,
      tendered: 20_000,
      change_due: 0,
    },
    {
      id: "k1",
      method_code: "receivable",
      method_name: "Kasbon",
      kind: "receivable",
      amount: 30_000,
      due_date: "2026-12-13",
    },
  ],
};

const URL = receiptUrl("https://web.example", "AbCdEfGhIjKlMnOpQrStUg");

describe("receipt settings (CORE-21 rule 3)", () => {
  const withReceipt = (receipt: CashierSettings["receipt"]): CashierSettings => ({ ...SETTINGS, receipt });

  test("address and cashier are shown unless switched off; the QR only when switched on", () => {
    const on = buildReceipt({
      cart: cart(),
      sale,
      settings: withReceipt({ address: "Jl. Kemang 1", show_qr: true }),
      cashierName: "Sari",
      receiptUrl: URL,
    });
    expect(on.address).toBe("Jl. Kemang 1");
    expect(on.cashier).toBe("Sari");
    expect(on.qrUrl).toBe(URL);
    const off = buildReceipt({
      cart: cart(),
      sale,
      settings: withReceipt({ address: "Jl. Kemang 1", show_address: false, show_cashier: false }),
      cashierName: "Sari",
      receiptUrl: URL,
    });
    expect(off.address).toBeUndefined();
    expect(off.cashier).toBeUndefined();
    expect(off.qrUrl).toBeUndefined();
  });

  test("a kasbon sale names the customer and the due date, never the phone", () => {
    const r = buildReceipt({ cart: cart(), sale, settings: SETTINGS, cashierName: "Sari" });
    expect(r.customer).toBe("Bu Rina");
    expect(r.payments).toEqual([
      { method: "Tunai", amount: 20_000 },
      { method: "Kasbon", amount: 30_000 },
    ]);
    expect(r.notes).toEqual([{ label: "Jatuh tempo", value: "2026-12-13" }]);
    expect(JSON.stringify(r)).not.toContain("081234567890");
  });
});

describe("part payment slip (CORE-15)", () => {
  test("the bill, this payment with change, what is paid so far and what is left", () => {
    const c = cart();
    const r = partReceipt(
      c,
      {
        id: "pp-2",
        method_name: "Tunai",
        amount: 20_000,
        tendered: 50_000,
        paid_at: "2026-12-06T03:05:00.000Z",
      },
      SETTINGS,
      "Sari",
      10_000,
    );
    expect(r.banner).toBe("PEMBAYARAN SEBAGIAN");
    expect(r.receiptNo).toBe(c.number);
    expect(r.total).toBe(50_000);
    expect(r.payments).toEqual([{ method: "Tunai", amount: 50_000 }]);
    expect(r.change).toBe(30_000);
    expect(r.notes).toEqual([
      { label: "Sudah dibayar", value: "Rp30.000" },
      { label: "Sisa tagihan", value: "Rp20.000" },
    ]);
  });
});
