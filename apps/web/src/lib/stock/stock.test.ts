import { describe, expect, test } from "bun:test";
import { adjustBody, balanceAfter, defaultReason, reasonsFor } from "./adjust.js";
import type { StockCountLine, StockLevel, StockMovement } from "./api.js";
import {
  countRows,
  draftOf,
  editState,
  filterRows,
  invalidEdits,
  pendingLines,
  progress,
  reviewLines,
  reviewSummary,
  settleEdits,
  shownText,
} from "./count.js";
import {
  emptyFilter,
  filterLevels,
  isFiltered,
  itemName,
  levelState,
  levelStats,
  mayAdjust,
  NO_CATEGORY,
  parseMinStock,
  withMinStock,
} from "./levels.js";
import {
  actorText,
  historyFromUrl,
  historyQuery,
  historyToUrl,
  movementSource,
  reasonText,
  recordedLate,
} from "./movements.js";
import { formatQty, fromApi, inputText, parseQty, toApi } from "./qty.js";

const OUTLET = "0190a000-0000-7000-8000-000000000001";
const V1 = "0190a000-0000-7000-8000-0000000000a1";
const V2 = "0190a000-0000-7000-8000-0000000000a2";
const V3 = "0190a000-0000-7000-8000-0000000000a3";

function level(over: Partial<StockLevel>): StockLevel {
  return {
    variant_id: V1,
    product_id: "p1",
    category_id: null,
    product_name: "Kopi Susu",
    variant_name: "",
    sku: "KS-1",
    outlet_id: OUTLET,
    outlet_name: "Pusat",
    on_hand: "10",
    min_stock: null,
    low: false,
    negative: false,
    updated_at: null,
    ...over,
  };
}

function line(over: Partial<StockCountLine>): StockCountLine {
  return {
    variant_id: V1,
    product_name: "Kopi Susu",
    variant_name: "",
    sku: "KS-1",
    counted_qty: "10",
    system_qty: "10",
    difference: "0",
    counted_by: null,
    counted_by_name: "Ani",
    updated_at: "2026-12-01T00:00:00Z",
    ...over,
  };
}

describe("qty", () => {
  test("API text round-trips through thousandths", () => {
    expect(fromApi("12.5")).toBe(12_500);
    expect(fromApi("-2")).toBe(-2_000);
    expect(fromApi("0.001")).toBe(1);
    expect(fromApi("12.000")).toBe(12_000);
    expect(fromApi("abc")).toBeNull();
    expect(toApi(12_500)).toBe("12.5");
    expect(toApi(-2_000)).toBe("-2");
    expect(toApi(1)).toBe("0.001");
    expect(toApi(0)).toBe("0");
  });

  test("typed quantities take a comma or a dot, at most three decimals", () => {
    expect(parseQty("2,5")).toEqual({ ok: true, milli: 2_500 });
    expect(parseQty(" 2.25 ")).toEqual({ ok: true, milli: 2_250 });
    expect(parseQty("007")).toEqual({ ok: true, milli: 7_000 });
    expect(parseQty("")).toEqual({ ok: false, reason: "empty" });
    expect(parseQty("1,2345")).toEqual({ ok: false, reason: "invalid" });
    expect(parseQty("1.000.000")).toEqual({ ok: false, reason: "invalid" });
    expect(parseQty("-3")).toEqual({ ok: false, reason: "invalid" });
    expect(parseQty("-3", { signed: true })).toEqual({ ok: true, milli: -3_000 });
    expect(parseQty("99999999999")).toEqual({ ok: false, reason: "too_large" });
  });

  test("display is Indonesian, with a sign on request", () => {
    expect(formatQty("1250.5")).toBe("1.250,5");
    expect(formatQty("-3")).toBe("−3");
    expect(formatQty("4", { sign: true })).toBe("+4");
    expect(formatQty("0", { sign: true })).toBe("0");
    expect(formatQty(null)).toBe("–");
    expect(inputText("12.5")).toBe("12,5");
    expect(inputText(null)).toBe("");
  });
});

describe("levels", () => {
  const rows = [
    level({ variant_id: V1, product_id: "p1", category_id: "drinks", product_name: "Teh", on_hand: "5" }),
    level({
      variant_id: V2,
      product_id: "p2",
      category_id: "drinks",
      product_name: "Air",
      on_hand: "-1",
      negative: true,
    }),
    level({ variant_id: V3, product_id: "p3", product_name: "Roti", sku: "RT-9", on_hand: "2", low: true }),
  ];

  test("negative wins over low", () => {
    expect(levelState({ low: true, negative: true })).toBe("negative");
    expect(levelState({ low: true, negative: false })).toBe("low");
    expect(levelState({ low: false, negative: false })).toBe("ok");
  });

  test("problems first, then by name", () => {
    expect(filterLevels(rows, emptyFilter()).map((r) => r.product_name)).toEqual(["Air", "Roti", "Teh"]);
  });

  test("search covers name and SKU, every word must match", () => {
    expect(filterLevels(rows, { ...emptyFilter(), search: "rt-9" }).map((r) => r.product_name)).toEqual([
      "Roti",
    ]);
    expect(filterLevels(rows, { ...emptyFilter(), search: "teh roti" })).toEqual([]);
  });

  test("alerts, negative and category filters", () => {
    expect(filterLevels(rows, { ...emptyFilter(), show: "alerts" })).toHaveLength(2);
    expect(filterLevels(rows, { ...emptyFilter(), show: "negative" })).toHaveLength(1);
    expect(filterLevels(rows, { ...emptyFilter(), category: "drinks" })).toHaveLength(2);
    expect(
      filterLevels(rows, { ...emptyFilter(), category: NO_CATEGORY }).map((r) => r.product_name),
    ).toEqual(["Roti"]);
    expect(isFiltered(emptyFilter())).toBe(false);
    expect(isFiltered({ ...emptyFilter(), search: " x " })).toBe(true);
  });

  test("stats count distinct variants and each alert row once", () => {
    expect(levelStats([...rows, level({ variant_id: V1, outlet_id: "o2" })])).toEqual({
      tracked: 3,
      low: 1,
      negative: 1,
    });
  });

  test("item name leaves out an empty or repeated variant name", () => {
    expect(itemName({ product_name: "Kopi", variant_name: "" })).toBe("Kopi");
    expect(itemName({ product_name: "Kopi", variant_name: "Kopi" })).toBe("Kopi");
    expect(itemName({ product_name: "Kopi", variant_name: "Besar" })).toBe("Kopi · Besar");
  });

  test("minimum stock input and the row it gives", () => {
    expect(parseMinStock("")).toEqual({ ok: true, value: null });
    expect(parseMinStock("5,5")).toEqual({ ok: true, value: "5.5" });
    expect(parseMinStock("-1")).toEqual({ ok: false });
    expect(parseMinStock("x")).toEqual({ ok: false });
    const r = level({ on_hand: "5" });
    expect(withMinStock(r, "5")).toMatchObject({ min_stock: "5", low: true, negative: false });
    expect(withMinStock(r, "4.999")).toMatchObject({ low: false });
    expect(withMinStock(level({ on_hand: "-1", low: true }), null)).toMatchObject({
      low: false,
      negative: true,
    });
  });

  test("write buttons go to roles that hold stock.adjust by default", () => {
    expect(mayAdjust("owner")).toBe(true);
    expect(mayAdjust("supervisor")).toBe(true);
    expect(mayAdjust("cashier")).toBe(false);
    expect(mayAdjust(null)).toBe(false);
  });
});

describe("adjustments", () => {
  const target = { id: "m1", outlet_id: OUTLET, variant_id: V1 };

  test("reasons follow the direction", () => {
    expect(reasonsFor("in")).toEqual(["received", "correction"]);
    expect(reasonsFor("out")).toEqual(["damaged", "lost", "correction"]);
    expect(defaultReason("out", "received")).toBe("damaged");
    expect(defaultReason("out", "correction")).toBe("correction");
    expect(defaultReason("in", null)).toBe("received");
  });

  test("a valid form becomes a signed body", () => {
    expect(adjustBody({ direction: "out", qty: "2,5", reason: "damaged", note: "  pecah " }, target)).toEqual(
      {
        ok: true,
        body: { ...target, qty_delta: "-2.5", reason: "damaged", note: "pecah" },
      },
    );
    const noNote = adjustBody({ direction: "in", qty: "3", reason: "received", note: " " }, target);
    expect(noNote.ok && noNote.body).toEqual({ ...target, qty_delta: "3", reason: "received" });
  });

  test("mistakes are named per field", () => {
    const bad = adjustBody({ direction: "in", qty: "0", reason: "lost", note: "x".repeat(201) }, target);
    expect(bad.ok).toBe(false);
    if (!bad.ok) expect(Object.keys(bad.errors).sort()).toEqual(["note", "qty", "reason"]);
    const empty = adjustBody({ direction: "in", qty: "", reason: "received", note: "" }, target);
    expect(!empty.ok && empty.errors.qty).toBeTruthy();
  });

  test("the preview balance", () => {
    expect(balanceAfter("10", { direction: "out", qty: "2,5" })).toBe(7_500);
    expect(balanceAfter("10", { direction: "in", qty: "" })).toBeNull();
  });
});

describe("history", () => {
  function movement(over: Partial<StockMovement>): StockMovement {
    return {
      id: "m",
      outlet_id: OUTLET,
      outlet_name: "Pusat",
      variant_id: V1,
      product_name: "Kopi",
      variant_name: "",
      sku: "K",
      qty_delta: "-1",
      reason: "sale",
      adjust_reason: null,
      ref_type: null,
      ref_id: null,
      ref_line_id: null,
      ref_number: null,
      note: null,
      actor_id: null,
      actor_name: null,
      device_id: null,
      device_name: null,
      created_at: "2026-12-01T10:00:00Z",
      recorded_at: "2026-12-01T10:00:01Z",
      ...over,
    };
  }

  test("sources link to the order, the refund's receipt, or the count", () => {
    expect(movementSource(movement({ ref_type: "order", ref_id: "o1", ref_number: "#0087" }))).toEqual({
      label: "Struk #0087",
      href: "/admin/transaksi/o1",
    });
    expect(movementSource(movement({ ref_type: "refund", ref_id: "r1", ref_number: "#0087" }))?.href).toBe(
      "/admin/transaksi?by=number&q=%230087",
    );
    expect(movementSource(movement({ ref_type: "refund", ref_id: "r1" }))?.href).toBeNull();
    expect(movementSource(movement({ ref_type: "stock_count", ref_id: "c1" }))?.href).toBe(
      "/admin/stok/opname/c1",
    );
    expect(movementSource(movement({ ref_type: "adjustment", ref_id: "a1" }))).toEqual({
      label: "Penyesuaian",
      href: null,
    });
    expect(movementSource(movement({}))).toBeNull();
  });

  test("reason and actor words", () => {
    expect(reasonText(movement({ reason: "adjustment_out", adjust_reason: "lost" }))).toBe(
      "Penyesuaian keluar · Hilang",
    );
    expect(actorText(movement({ actor_name: "Ani", device_name: "K1" }))).toBe("Ani · K1");
    expect(actorText(movement({}))).toBe("Sistem");
  });

  test("late sync is told apart from ordinary delay", () => {
    expect(recordedLate(movement({}))).toBe(false);
    expect(recordedLate(movement({ recorded_at: "2026-12-01T12:00:00Z" }))).toBe(true);
  });

  test("the filter lives in the URL and drops what it does not know", () => {
    const params = new URLSearchParams({ variant: V1, outlet: "nope", reason: "sale" });
    const filter = historyFromUrl(params);
    expect(filter).toEqual({ outlet: "", variant: V1, reason: "sale" });
    expect(historyToUrl(filter)).toBe(`?variant=${V1}&reason=sale`);
    expect(historyQuery(filter)).toEqual({ variant_id: V1, reason: "sale" });
    expect(historyFromUrl(new URLSearchParams({ reason: "purchase" })).reason).toBe("");
  });
});

describe("stock count", () => {
  const levels = [
    level({ variant_id: V1, product_name: "Teh" }),
    level({ variant_id: V2, product_name: "Air", sku: "AIR" }),
  ];
  const lines = [
    line({ variant_id: V1, product_name: "Teh", counted_qty: "4" }),
    line({ variant_id: V3, product_name: "Lama", counted_qty: "1" }),
  ];
  const rows = countRows(levels, lines);

  test("rows join the outlet's variants with lines of variants no longer listed", () => {
    expect(rows.map((r) => [r.name, r.saved])).toEqual([
      ["Air", null],
      ["Lama", "1"],
      ["Teh", "4"],
    ]);
  });

  test("edits: changed, unchanged, removed, invalid", () => {
    const teh = rows.find((r) => r.variant_id === V1);
    const air = rows.find((r) => r.variant_id === V2);
    if (!teh || !air) throw new Error("rows");
    expect(editState(teh, undefined)).toBe("same");
    expect(editState(teh, "4,0")).toBe("same");
    expect(editState(teh, "5")).toBe("changed");
    expect(editState(teh, "")).toBe("changed");
    expect(editState(air, "")).toBe("same");
    expect(editState(air, "abc")).toBe("invalid");
    expect(shownText(teh, {})).toBe("4");
  });

  test("pending lines carry new counts and removals, not invalid text", () => {
    const edits = { [V1]: "", [V2]: "2,5", [V3]: "x" };
    expect(pendingLines(rows, edits)).toEqual([
      { variant_id: V2, counted_qty: "2.5" },
      { variant_id: V1, counted_qty: null },
    ]);
    expect([...invalidEdits(rows, edits)]).toEqual([V3]);
    expect(progress(rows, edits)).toEqual({ done: 1, total: 3 });
    expect(progress(rows, {})).toEqual({ done: 2, total: 3 });
  });

  test("after a save only edits that still differ remain", () => {
    const saved = countRows(levels, [...lines, line({ variant_id: V2, counted_qty: "2.5" })]);
    expect(settleEdits(saved, { [V2]: "2,5", [V1]: "7" })).toEqual({ [V1]: "7" });
  });

  test("search and the uncounted switch", () => {
    expect(filterRows(rows, "air", false, {}).map((r) => r.name)).toEqual(["Air"]);
    expect(filterRows(rows, "", true, {}).map((r) => r.name)).toEqual(["Air"]);
    expect(filterRows(rows, "", true, { [V2]: "1" })).toEqual([]);
  });

  test("review sums the server's differences", () => {
    const review = [
      line({ variant_id: V1, product_name: "Teh", difference: "-2" }),
      line({ variant_id: V2, product_name: "Air", difference: "5" }),
      line({ variant_id: V3, product_name: "Kopi", difference: "0" }),
    ];
    expect(reviewSummary(review)).toEqual({ lines: 3, plus: 1, minus: 1, same: 1 });
    expect(reviewLines(review, true).map((l) => l.product_name)).toEqual(["Air", "Teh"]);
    expect(reviewLines(review, false).map((l) => l.product_name)).toEqual(["Air", "Teh", "Kopi"]);
  });

  test("the draft of an outlet", () => {
    const base = {
      outlet_name: "Pusat",
      started_at: "",
      closed_at: null,
      note: "",
      created_by: "u",
      created_by_name: "Ani",
      closed_by: null,
      closed_by_name: "",
      line_count: 0,
      lines: [],
    };
    const counts = [
      { ...base, id: "c1", outlet_id: OUTLET, status: "completed" as const },
      { ...base, id: "c2", outlet_id: OUTLET, status: "draft" as const },
    ];
    expect(draftOf(counts, OUTLET)?.id).toBe("c2");
    expect(draftOf(counts, "other")).toBeNull();
  });
});
