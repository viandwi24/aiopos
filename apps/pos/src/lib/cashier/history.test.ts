import { describe, expect, test } from "bun:test";
import { SETTINGS } from "./fixtures";
import { filterHistory, type HistoryEntry, historyReceipt, searchHistory, toHistoryEntry } from "./history";
import { formatIssuedAt } from "./print/receipt";

const order = (n: number, total: number, closedAt: string, shift: string | null) => ({
  id: `o${n}`,
  number: `KMG-K1-2612${String(n).padStart(2, "0")}-0001`,
  status: "paid",
  shift_id: shift,
  created_by: "kasir",
  closed_at: closedAt,
  subtotal: total,
  discount_total: 0,
  service_charge_total: 0,
  tax_total: 0,
  rounding: 0,
  total,
  payments: [
    {
      id: `p${n}`,
      method_code: "cash",
      method_name: "Tunai",
      kind: "cash",
      amount: total,
      tendered: total,
      change_due: 0,
    },
  ],
});
const lines = [
  {
    id: "l1",
    product_name: "Es Teh",
    qty_milli: 2000,
    unit_price: 10_000,
    modifiers: [{ group_id: "g", group_name: "Gula", modifier_id: "o", name: "Ekstra", price_delta: 2_000 }],
    note: "",
  },
];

const entries: HistoryEntry[] = [
  toHistoryEntry(order(1, 24_000, "2026-12-09T03:00:00Z", "s1"), lines, [], { kasir: "Sari" }),
  toHistoryEntry(order(2, 47_500, "2026-12-08T03:00:00Z", "s0"), lines, [], { kasir: "Sari" }),
];

describe("history (CORE-34)", () => {
  test("reads lines with options and the payments kept on the order", () => {
    const [l] = entries[0].lines;
    expect([l.name, l.qty_milli, l.modifiers.map((m) => m.name)]).toEqual(["Es Teh", 2000, ["Ekstra"]]);
    expect(entries[0].payments[0]).toMatchObject({ method_name: "Tunai", amount: 24_000 });
  });

  test("search by any part of the number or by the exact amount", () => {
    expect(searchHistory(entries, "261202").map((e) => e.id)).toEqual(["o2"]);
    expect(searchHistory(entries, "47.500").map((e) => e.id)).toEqual(["o2"]);
    expect(searchHistory(entries, "4750").map((e) => e.id)).toEqual([]);
    expect(searchHistory(entries, " ")).toHaveLength(2);
  });

  test("filter by shift or by business day", () => {
    expect(filterHistory(entries, { shiftId: "s1" }).map((e) => e.id)).toEqual(["o1"]);
    const day = formatIssuedAt("2026-12-08T03:00:00Z", "Asia/Jakarta").slice(0, 10);
    expect(filterHistory(entries, { day, timeZone: "Asia/Jakarta" }).map((e) => e.id)).toEqual(["o2"]);
    expect(filterHistory(entries, "all")).toHaveLength(2);
  });

  test("the reprint receipt uses the stored totals and (price + options) x qty per line", () => {
    const r = historyReceipt(entries[0], SETTINGS, "KMG");
    expect(r.total).toBe(24_000);
    expect(r.lines[0].total).toBe(24_000);
  });
});
