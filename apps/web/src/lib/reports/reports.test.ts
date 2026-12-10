import { describe, expect, test } from "bun:test";
import { messages } from "#lib";
import {
  daySpan,
  defaultFilter,
  exportName,
  filenameFromDisposition,
  filterFromUrl,
  filterToUrl,
  MAX_RANGE_DAYS,
  rangeOf,
  toQuery,
  withPreset,
} from "./filters.js";
import {
  bars,
  compareValues,
  count,
  day,
  HIDDEN,
  methodColor,
  money,
  nextSort,
  percent,
  quantity,
  rangeText,
  signedMoney,
  sortRows,
  topBy,
} from "./format.js";
import { tabAt } from "./tabs.js";
import { profitHiddenText, trendOf } from "./trend.js";
import { bucketLabel } from "./visitors.js";

const OUTLET = "0193a1b2-c3d4-7e5f-8a9b-0c1d2e3f4a5b";
const today = "2026-12-09";

describe("date presets in the business zone", () => {
  test("each preset covers its days, both ends counted", () => {
    expect(rangeOf("today", today)).toEqual({ from: today, to: today });
    expect(rangeOf("yesterday", today)).toEqual({ from: "2026-12-08", to: "2026-12-08" });
    expect(rangeOf("7d", today)).toEqual({ from: "2026-12-03", to: today });
    expect(rangeOf("month", today)).toEqual({ from: "2026-12-01", to: today });
  });

  test("yesterday and last 7 days cross months and years", () => {
    expect(rangeOf("yesterday", "2027-01-01")).toEqual({ from: "2026-12-31", to: "2026-12-31" });
    expect(rangeOf("7d", "2026-03-03")).toEqual({ from: "2026-02-25", to: "2026-03-03" });
    expect(rangeOf("month", "2026-03-01")).toEqual({ from: "2026-03-01", to: "2026-03-01" });
  });

  test("choosing custom keeps the days shown, choosing a preset keeps the outlet", () => {
    const base = { ...defaultFilter(today), outlet: OUTLET };
    const custom = withPreset({ ...base, preset: "today", from: today, to: today }, "custom", today);
    expect(custom).toEqual({ preset: "custom", from: today, to: today, outlet: OUTLET });
    expect(withPreset(custom, "month", today)).toEqual({
      preset: "month",
      from: "2026-12-01",
      to: today,
      outlet: OUTLET,
    });
  });

  test("day span counts both ends", () => {
    expect(daySpan(today, today)).toBe(1);
    expect(daySpan("2026-01-01", "2026-12-31")).toBe(365);
    expect(daySpan("2026-12-09", "2026-12-08")).toBe(0);
  });
});

describe("filter in the URL", () => {
  test("the default (last 7 days, all outlets) is an empty query", () => {
    expect(filterToUrl(defaultFilter(today))).toBe("");
    expect(filterFromUrl(new URLSearchParams(), today)).toEqual(defaultFilter(today));
  });

  test("a preset is kept by name so the link stays relative to today", () => {
    const f = withPreset(defaultFilter(today), "month", today);
    expect(filterToUrl(f)).toBe("?range=month");
    expect(filterFromUrl(new URLSearchParams("range=month"), "2027-02-14")).toMatchObject({
      preset: "month",
      from: "2027-02-01",
      to: "2027-02-14",
    });
  });

  test("chosen days and the outlet round-trip", () => {
    const f = { preset: "custom" as const, from: "2026-11-01", to: "2026-11-30", outlet: OUTLET };
    const url = filterToUrl(f);
    expect(url).toBe(`?from=2026-11-01&to=2026-11-30&outlet=${OUTLET}`);
    expect(filterFromUrl(new URLSearchParams(url), today)).toEqual(f);
  });

  test("unknown range and a broken outlet fall back", () => {
    expect(filterFromUrl(new URLSearchParams("range=year&outlet=x"), today)).toEqual(defaultFilter(today));
    expect(filterFromUrl(new URLSearchParams("range=custom"), today).preset).toBe("7d");
  });
});

describe("query of the report endpoints", () => {
  test("valid range, outlet only when chosen", () => {
    expect(toQuery(defaultFilter(today))).toEqual({ ok: true, query: { from: "2026-12-03", to: today } });
    expect(toQuery({ ...defaultFilter(today), outlet: OUTLET })).toEqual({
      ok: true,
      query: { from: "2026-12-03", to: today, outlet_id: OUTLET },
    });
  });

  test("broken days, reversed range and too long a range are refused with a sentence", () => {
    const custom = (from: string, to: string) => ({ preset: "custom" as const, from, to, outlet: "" });
    expect(toQuery(custom("", today))).toMatchObject({ ok: false });
    expect(toQuery(custom("2026-02-30", today))).toMatchObject({ ok: false });
    const reversed = toQuery(custom(today, "2026-12-01"));
    expect(reversed.ok).toBe(false);
    if (!reversed.ok) expect(reversed.error).toContain("setelah");
    // 366 days is the longest (both ends counted, like the server); 367 is refused.
    expect(toQuery(custom("2025-12-08", "2026-12-09")).ok).toBe(false);
    expect(toQuery(custom("2025-12-09", "2026-12-09")).ok).toBe(true);
    const long = toQuery(custom("2025-01-01", today));
    if (!long.ok) expect(long.error).toContain(String(MAX_RANGE_DAYS));
  });

  test("export file name matches the server's", () => {
    expect(exportName("sales-by-product", { from: "2026-12-01", to: today }, "csv")).toBe(
      "laporan-sales-by-product-2026-12-01-2026-12-09.csv",
    );
  });

  test("the server's file name is read from Content-Disposition", () => {
    expect(
      filenameFromDisposition('attachment; filename="laporan-shifts-cashiers-2026-12-01-2026-12-09.xlsx"'),
    ).toBe("laporan-shifts-cashiers-2026-12-01-2026-12-09.xlsx");
    expect(filenameFromDisposition("attachment; filename*=UTF-8''laporan%20kas.csv")).toBe("laporan kas.csv");
    expect(filenameFromDisposition('attachment; filename="../../etc/passwd"')).toBe("passwd");
    expect(filenameFromDisposition(null)).toBeNull();
    expect(filenameFromDisposition("attachment")).toBeNull();
  });
});

describe("figures", () => {
  test("rupiah, negative with U+2212, hidden as an em dash", () => {
    expect(money(12_500)).toEqual({ text: "Rp12.500", tone: "plain" });
    expect(money(-3_000)).toEqual({ text: "−Rp3.000", tone: "negative" });
    expect(money(0)).toEqual({ text: "Rp0", tone: "plain" });
    expect(money(null)).toEqual({ text: HIDDEN, tone: "hidden" });
    expect(money(undefined).text).toBe("—");
    expect(money(1.5).tone).toBe("hidden");
    expect(money(1_250_000, { compact: true }).text).toBe("Rp1,3 jt");
  });

  test("a variance shows + when over, − when short", () => {
    expect(signedMoney(5_000)).toEqual({ text: "+Rp5.000", tone: "positive" });
    expect(signedMoney(-2_000)).toEqual({ text: "−Rp2.000", tone: "negative" });
    expect(signedMoney(0)).toEqual({ text: "Rp0", tone: "plain" });
    expect(signedMoney(null).tone).toBe("hidden");
  });

  test("counts and decimal quantities in Indonesian", () => {
    expect(count(1250)).toBe("1.250");
    expect(count(-3)).toBe("−3");
    expect(count(null)).toBe(HIDDEN);
    expect(quantity("12.5")).toBe("12,5");
    expect(quantity("3.000")).toBe("3");
    expect(quantity("1250.250")).toBe("1.250,25");
    expect(quantity("-1")).toBe("−1");
    expect(quantity("0.000")).toBe("0");
    expect(quantity("")).toBe(HIDDEN);
  });

  test("days and ranges", () => {
    expect(day("2026-12-09")).toBe("9 Des 2026");
    expect(day(null)).toBe(HIDDEN);
    expect(rangeText(today, today)).toBe("9 Des 2026");
    expect(rangeText("2026-12-01", today)).toBe("1 Des 2026 – 9 Des 2026");
  });

  test("percent with a comma, never NaN", () => {
    expect(percent(425, 1000)).toBe("42,5%");
    expect(percent(1, 3)).toBe("33,3%");
    expect(percent(5, 0)).toBe("0%");
  });
});

describe("sorting", () => {
  test("hidden values stay last in both directions", () => {
    const rows = [{ v: 5 }, { v: null }, { v: -2 }, { v: 10 }];
    expect(sortRows(rows, (r) => r.v, "desc").map((r) => r.v)).toEqual([10, 5, -2, null]);
    expect(sortRows(rows, (r) => r.v, "asc").map((r) => r.v)).toEqual([-2, 5, 10, null]);
  });

  test("text sorts in Indonesian order, numbers inside names numerically, ties keep server order", () => {
    expect(compareValues("Kopi 2", "Kopi 10", "asc")).toBeLessThan(0);
    expect(compareValues("es teh", "Es Teh", "asc")).toBe(0);
    const rows = [
      { id: "a", v: 1 },
      { id: "b", v: 1 },
      { id: "c", v: 2 },
    ];
    expect(sortRows(rows, (r) => r.v, "desc").map((r) => r.id)).toEqual(["c", "a", "b"]);
  });

  test("a click flips the same column and starts a new one in its natural direction", () => {
    expect(nextSort(null, "net", "desc")).toEqual({ key: "net", dir: "desc" });
    expect(nextSort({ key: "net", dir: "desc" }, "net", "desc")).toEqual({ key: "net", dir: "asc" });
    expect(nextSort({ key: "net", dir: "asc" }, "name", "asc")).toEqual({ key: "name", dir: "asc" });
  });
});

describe("charts", () => {
  test("bars scale to the largest magnitude and mark negatives", () => {
    expect(
      bars([
        { label: "Kotor", value: 200 },
        { label: "Diskon", value: -50 },
        { label: "Nol", value: 0 },
      ]),
    ).toEqual([
      { label: "Kotor", value: 200, share: 1, negative: false },
      { label: "Diskon", value: -50, share: 0.25, negative: true },
      { label: "Nol", value: 0, share: 0, negative: false },
    ]);
    expect(bars([{ label: "a", value: 0 }])[0]?.share).toBe(0);
  });

  test("top items, largest first", () => {
    expect(topBy([3, 9, 1, 7], (x) => x, 2)).toEqual([9, 7]);
  });

  test("method colours are fixed by kind", () => {
    expect(methodColor("qris")).toBe("var(--chart-1)");
    expect(methodColor("cash")).toBe("var(--chart-2)");
    expect(methodColor("receivable")).toBe("var(--chart-3)");
  });
});

describe("tabs", () => {
  test("each path has its report; unknown falls back to the summary", () => {
    expect(tabAt("/admin/laporan").report).toBe("sales-summary");
    expect(tabAt("/admin/laporan/").report).toBe("sales-summary");
    expect(tabAt("/admin/laporan/produk").report).toBe("sales-by-product");
    expect(tabAt("/admin/laporan/metode-bayar").report).toBe("payment-methods");
    expect(tabAt("/admin/laporan/mdr").id).toBe("mdr");
    expect(tabAt("/admin/laporan/mdr").exportable).toBe(false);
    expect(tabAt("/admin/laporan/shift-kasir").report).toBe("shifts-cashiers");
    expect(tabAt("/admin/laporan/kasbon").report).toBe("receivables");
    expect(tabAt("/admin/laporan/xyz").report).toBe("sales-summary");
  });

  test("the extra reports (PAR-08) are tabs with an export of their own", () => {
    expect(tabAt("/admin/laporan/kategori").report).toBe("sales-by-category");
    expect(tabAt("/admin/laporan/refund-batal").report).toBe("refunds-voids");
    expect(tabAt("/admin/laporan/pengunjung").report).toBe("visitors");
    for (const path of ["kategori", "refund-batal", "pengunjung"]) {
      expect(tabAt(`/admin/laporan/${path}`).exportable).toBe(true);
    }
  });

  test("visitor buckets are named in Indonesian", () => {
    expect(bucketLabel("hour", "07")).toBe("07.00–07.59");
    expect(bucketLabel("weekday", "1")).toBe("Senin");
    expect(bucketLabel("weekday", "7")).toBe("Minggu");
    expect(bucketLabel("month", "2026-12")).toBe("2026-12");
    expect(bucketLabel("day", "2026-12-09")).toContain("2026");
  });
});

describe("summary trend", () => {
  test("one point per day, scaled with the zero line inside the box", () => {
    const t = trendOf(
      [
        { date: "2026-12-07", net_sales: 100_000, orders: 4 },
        { date: "2026-12-08", net_sales: -20_000, orders: 0 },
        { date: "2026-12-09", net_sales: 0, orders: 0 },
      ],
      600,
      120,
    );
    expect(t.points.map((p) => p.x)).toEqual([0, 300, 600]);
    expect(t.points[0]?.y).toBe(0);
    expect(t.points[1]?.y).toBe(120);
    expect(t.zeroY).toBe(100);
    expect(t.line).toBe("M0 0 L300 120 L600 100");
    expect(trendOf([], 600, 120).line).toBe("");
  });

  test("a hidden gross profit says why", () => {
    expect(profitHiddenText("permission")).toContain("izin");
    expect(profitHiddenText("missing_cost")).toContain("harga modal");
    expect(profitHiddenText(null)).toBe(messages.reports.hiddenProfit);
  });
});
