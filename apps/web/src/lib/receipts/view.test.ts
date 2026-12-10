import { describe, expect, test } from "bun:test";
import type { ApiClient } from "@pos/contracts";
import { loadPublicReceipt, type PublicReceipt, receiptData, sampleReceipt } from "./view.js";

const receipt: PublicReceipt = {
  business_name: "Kopi Senja",
  outlet_name: "Utama",
  outlet_address: null,
  number: "KMG-K1-261206-0042",
  status: "paid",
  closed_at: "2026-12-06T12:42:00Z",
  expires_at: "2027-12-06T12:42:00Z",
  time_zone: "Asia/Jakarta",
  cashier_name: "Sari",
  show_logo: true,
  lines: [{ name: "Kopi", qty: "1.5", unit_price: 15000, amount: 22500, modifiers: ["Es sedikit"] }],
  subtotal: 22500,
  discount_total: 0,
  service_charge_total: 0,
  tax_total: 2475,
  rounding: 25,
  total: 25000,
  payments: [{ method: "Tunai", amount: 25000 }],
  change: 0,
  refunded_total: 0,
  footer: "Terima kasih",
};

describe("advanced options on the digital receipt (PAR-19)", () => {
  test("off or missing leaves the picture as before", () => {
    const d = receiptData({ ...receipt, tax_percent: "11" });
    expect(d.receiptNo).toBe("KMG-K1-261206-0042");
    expect(d.sequence).toBeUndefined();
    expect(d.totalQty).toBeUndefined();
    expect(receiptData(receipt).taxPercent).toBeUndefined();
    expect(d.taxPercent).toBe("11");
  });

  test("prefix, sequence and total quantity follow the business options", () => {
    const d = receiptData({ ...receipt, number_prefix: "TK-", sequence: "42", total_qty: "3.5" });
    expect(d.receiptNo).toBe("TK-KMG-K1-261206-0042");
    expect(d.sequence).toBe("42");
    expect(d.totalQty).toBe(3.5);
  });

  test("no customer address, points or signature ever come from a public link", () => {
    const d = receiptData({
      ...receipt,
      number_prefix: "TK-",
      sequence: "42",
      total_qty: "3.5",
      tax_percent: "11",
    });
    expect(d.customerAddress).toBeUndefined();
    expect(d.signature).toBeUndefined();
    expect(d.notes).toBeUndefined();
  });

  test("the preview shows each option the owner turns on, and nothing when they are off", () => {
    const place = { businessName: "Kopi Senja", outletName: "Utama" };
    const base = {
      receipt_show_logo: true,
      receipt_show_address: true,
      receipt_show_cashier: true,
      receipt_show_qr: true,
      receipt_footer: "",
    };
    const off = sampleReceipt(base, place);
    expect(off.totalQty).toBeUndefined();
    expect(off.sequence).toBeUndefined();
    expect(off.signature).toBeUndefined();
    expect(off.customerAddress).toBeUndefined();
    expect(off.notes).toBeUndefined();
    expect(off.taxPercent).toBe("11");
    const on = sampleReceipt(
      {
        ...base,
        receipt_show_total_qty: true,
        receipt_hide_tax_percent: true,
        receipt_show_customer_address: true,
        receipt_show_debt_signature: true,
        receipt_show_points: true,
        receipt_show_sequence: true,
        receipt_number_prefix: "TK-",
      },
      place,
    );
    expect(on.totalQty).toBe(2);
    expect(on.taxPercent).toBeUndefined();
    expect(on.customerAddress).toBeDefined();
    expect(on.signature).toBe(true);
    expect(on.notes?.[0]?.value).toBe("120");
    expect(on.sequence).toBe("42");
    expect(on.receiptNo.startsWith("TK-")).toBe(true);
  });
});

describe("receipt view", () => {
  test("API receipt to the receipt picture, in the business zone", () => {
    const d = receiptData(receipt);
    expect(d.issuedAt).toBe("6 Des 2026 19.42");
    expect(d.address).toBeUndefined();
    expect(d.cashier).toBe("Sari");
    expect(d.lines[0]).toEqual({
      name: "Kopi",
      qty: 1.5,
      unitPrice: 15000,
      total: 22500,
      options: ["Es sedikit"],
    });
    expect(d.total).toBe(25000);
    expect(d.footer).toBe("Terima kasih");
  });

  test("the five settings change the preview", () => {
    const on = sampleReceipt(
      {
        receipt_show_logo: true,
        receipt_show_address: true,
        receipt_show_cashier: true,
        receipt_show_qr: true,
        receipt_footer: " Sampai jumpa ",
      },
      { businessName: "Kopi Senja", outletName: "Utama", address: "Jl. Melati 1" },
    );
    expect(on.address).toBe("Jl. Melati 1");
    expect(on.cashier).toBeDefined();
    expect(on.footer).toBe("Sampai jumpa");
    const off = sampleReceipt(
      {
        receipt_show_logo: false,
        receipt_show_address: false,
        receipt_show_cashier: false,
        receipt_show_qr: false,
        receipt_footer: "",
      },
      { businessName: "Kopi Senja" },
    );
    expect(off.address).toBeUndefined();
    expect(off.cashier).toBeUndefined();
    expect(off.footer).toBeUndefined();
  });
});

function fakeClient(status: number, body: unknown, headers: Record<string, string> = {}): ApiClient {
  return {
    GET: async () => {
      const response = new Response(null, { status, headers });
      return status === 200 ? { data: body, response } : { error: body, response };
    },
  } as unknown as ApiClient;
}

describe("loadPublicReceipt", () => {
  test("answers by status and code", async () => {
    expect(await loadPublicReceipt(fakeClient(200, receipt), "t")).toEqual({ kind: "ok", receipt });
    expect(await loadPublicReceipt(fakeClient(404, { code: "receipt_not_found" }), "t")).toEqual({
      kind: "not_found",
    });
    expect(await loadPublicReceipt(fakeClient(404, { code: "receipt_expired" }), "t")).toEqual({
      kind: "expired",
    });
    expect(
      await loadPublicReceipt(fakeClient(429, { code: "rate_limited" }, { "Retry-After": "12" }), "t"),
    ).toEqual({
      kind: "rate_limited",
      retryAfter: 12,
    });
    expect(await loadPublicReceipt(fakeClient(500, {}), "t")).toEqual({ kind: "error" });
    const broken = { GET: async () => Promise.reject(new Error("offline")) } as unknown as ApiClient;
    expect(await loadPublicReceipt(broken, "t")).toEqual({ kind: "error" });
  });
});
