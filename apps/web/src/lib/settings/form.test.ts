import { describe, expect, test } from "bun:test";
import {
  ADVANCED_SWITCHES,
  bpToPercent,
  draftOf,
  isDirty,
  patchOf,
  percentToBp,
  rupiahInput,
  type Settings,
} from "./form.js";

const saved: Settings = {
  preset: "fnb",
  tax_rate_bp: 1000,
  tax_inclusive: false,
  tax_includes_service: true,
  service_charge_bp: 500,
  service_order_types: ["dine_in"],
  rounding_mode: "none",
  rounding_unit: 100,
  order_types_enabled: true,
  require_shift: true,
  blind_close: true,
  cash_variance_note_threshold: 10000,
  auto_lock_minutes: 5,
  receipt_show_logo: true,
  receipt_show_address: true,
  receipt_show_cashier: true,
  receipt_show_qr: false,
  receipt_footer: "Terima kasih",
  receipt_auto_print: true,
  receipt_show_total_qty: false,
  receipt_hide_tax_percent: false,
  receipt_show_customer_address: false,
  receipt_show_debt_signature: false,
  receipt_show_points: false,
  receipt_show_sequence: false,
  receipt_number_prefix: "",
  tax_name: "Pajak",
  extra_taxes: [],
  fees: [],
};

describe("percent and basis points (integers only, no floats)", () => {
  test("typed percent to bp", () => {
    expect(percentToBp("11")).toBe(1100);
    expect(percentToBp("11,5")).toBe(1150);
    expect(percentToBp("0,29")).toBe(29);
    expect(percentToBp("0.05")).toBe(5);
    expect(percentToBp("100")).toBe(10000);
    expect(percentToBp(" 0 ")).toBe(0);
  });

  test("anything else is refused", () => {
    for (const bad of ["", "100,01", "101", "-1", "1,234", "abc", "1e2"]) expect(percentToBp(bad)).toBeNull();
  });

  test("bp back to the text the owner typed", () => {
    expect(bpToPercent(1100)).toBe("11");
    expect(bpToPercent(1150)).toBe("11,5");
    expect(bpToPercent(25)).toBe("0,25");
    expect(bpToPercent(105)).toBe("1,05");
    for (const bp of [0, 1, 99, 1000, 1234, 10000]) expect(percentToBp(bpToPercent(bp))).toBe(bp);
  });

  test("rupiah typed with dots", () => {
    expect(rupiahInput("50.000")).toBe(50000);
    expect(rupiahInput("Rp 1.250")).toBe(1250);
    expect(rupiahInput("12,5")).toBeNull();
    expect(rupiahInput("")).toBeNull();
  });
});

describe("the settings patch", () => {
  test("an untouched form sends nothing", () => {
    const result = patchOf(saved, draftOf(saved));
    expect(result).toEqual({ ok: true, patch: {} });
    expect(isDirty(saved, draftOf(saved))).toBe(false);
  });

  test("only changed fields are sent, in server units", () => {
    const draft = {
      ...draftOf(saved),
      tax_rate: "11",
      receipt_show_qr: true,
      service_order_types: ["takeaway", "dine_in"] as const,
    };
    expect(patchOf(saved, { ...draft, service_order_types: [...draft.service_order_types] })).toEqual({
      ok: true,
      patch: { tax_rate_bp: 1100, receipt_show_qr: true, service_order_types: ["dine_in", "takeaway"] },
    });
  });

  test("the order of service types alone is no change", () => {
    const multi = {
      ...saved,
      service_order_types: ["dine_in", "takeaway"] as Settings["service_order_types"],
    };
    expect(isDirty(multi, { ...draftOf(multi), service_order_types: ["takeaway", "dine_in"] })).toBe(false);
  });

  test("values outside the database bounds are refused before sending", () => {
    const result = patchOf(saved, {
      ...draftOf(saved),
      tax_rate: "120",
      auto_lock_minutes: "0",
      cash_variance_note_threshold: "x",
      receipt_footer: "a".repeat(201),
    });
    expect(result.ok).toBe(false);
    if (!result.ok)
      expect(Object.keys(result.errors).sort()).toEqual([
        "auto_lock_minutes",
        "cash_variance_note_threshold",
        "receipt_footer",
        "tax_rate",
      ]);
  });
});

describe("advanced receipt options (PAR-19)", () => {
  test("every switch starts off and an untouched panel sends nothing", () => {
    const d = draftOf(saved);
    for (const k of ADVANCED_SWITCHES) expect(d[k]).toBe(false);
    expect(d.receipt_number_prefix).toBe("");
    expect(isDirty(saved, d)).toBe(false);
  });

  test("a switched option is sent alone, with the prefix trimmed", () => {
    const d = { ...draftOf(saved), receipt_show_total_qty: true, receipt_number_prefix: " TK- " };
    const r = patchOf(saved, d);
    expect(r.ok && r.patch).toEqual({ receipt_show_total_qty: true, receipt_number_prefix: "TK-" });
  });

  test("a prefix with spaces, symbols or more than 10 characters is refused before sending", () => {
    for (const bad of ["TOKO BARU", "toko/1", "ABCDEFGHIJK", "toko_1"]) {
      const r = patchOf(saved, { ...draftOf(saved), receipt_number_prefix: bad });
      expect(r.ok).toBe(false);
    }
    expect(patchOf(saved, { ...draftOf(saved), receipt_number_prefix: "TOKO-1" }).ok).toBe(true);
  });
});

describe("a fee for flagged products only (PAR-16)", () => {
  test("applies_to goes out only for product_flag, and reads back from the server", () => {
    const draft = draftOf(saved);
    draft.fees = [
      {
        name: "Kemasan",
        kind: "amount",
        value: "1.000",
        taxable: false,
        order_types: [],
        applies_to: "product_flag",
      },
      { name: "Admin", kind: "percent", value: "2", taxable: false, order_types: [], applies_to: "all" },
    ];
    const r = patchOf(saved, draft);
    if (!r.ok) throw new Error("patch refused");
    expect(r.patch.fees).toEqual([
      {
        name: "Kemasan",
        kind: "amount",
        value: 1000,
        taxable: false,
        order_types: [],
        applies_to: "product_flag",
      },
      { name: "Admin", kind: "percent", value: 200, taxable: false, order_types: [] },
    ]);
    const back = draftOf({ ...saved, fees: r.patch.fees ?? [] });
    expect(back.fees.map((f) => f.applies_to)).toEqual(["product_flag", "all"]);
  });
});
