import { describe, expect, test } from "bun:test";
import {
  breakdownRows,
  defaultShiftFilter,
  type ShiftSummary,
  shiftFilterFromUrl,
  shiftFilterToUrl,
  shiftQuery,
  varianceView,
  withVariance,
} from "./summary.js";

const today = "2026-12-09";

describe("shift filters", () => {
  test("default is the last seven days and an empty URL; a URL round-trips", () => {
    const base = defaultShiftFilter(today);
    expect(shiftFilterToUrl(base, today)).toBe("");
    const f = { ...base, status: "conflict" as const, from: "2026-11-01" };
    expect(shiftFilterFromUrl(new URLSearchParams(shiftFilterToUrl(f, today)), today)).toEqual(f);
  });

  test("bad values fall back, from after to is refused", () => {
    const f = shiftFilterFromUrl(new URLSearchParams("status=gone&device=x&from=nope"), today);
    expect(f.status).toBe("");
    expect(f.device).toBe("");
    expect(f.from).toBe("");
    expect(shiftQuery({ ...defaultShiftFilter(today), from: "2026-12-10" }).ok).toBe(false);
  });
});

describe("variance", () => {
  test("hidden when the server sends null; short is red, over amber, exact green, each with a word", () => {
    expect(varianceView(null)).toEqual({ tone: "hidden", label: "", amount: "" });
    expect(varianceView(undefined).tone).toBe("hidden");
    expect(varianceView(0)).toEqual({ tone: "success", label: "Pas", amount: "Rp0" });
    expect(varianceView(5000)).toEqual({ tone: "warning", label: "Lebih", amount: "+Rp5.000" });
    expect(varianceView(-12000)).toEqual({ tone: "destructive", label: "Kurang", amount: "−Rp12.000" });
  });

  test("only shown variances count as alerts", () => {
    const s = (variance: number | null) => ({ id: String(variance), variance }) as ShiftSummary;
    expect(withVariance([s(0), s(null), s(-500), s(100)]).map((x) => x.variance)).toEqual([-500, 100]);
  });
});

describe("breakdown", () => {
  test("null without permission; otherwise the parts in order with their sign", () => {
    expect(breakdownRows({ breakdown: null })).toBeNull();
    const rows = breakdownRows({
      breakdown: {
        opening_cash: 200000,
        cash_sales: 500000,
        receivable_cash: 0,
        pay_in: 0,
        pay_out: 50000,
        refunds_cash: 10000,
      },
    });
    expect(rows?.map((r) => `${r.sign}${r.id}`)).toEqual([
      "opening",
      "+cash_sales",
      "+receivable",
      "+pay_in",
      "−pay_out",
      "−refunds",
    ]);
  });
});
