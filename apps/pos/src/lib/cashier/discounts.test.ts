import { describe, expect, test } from "bun:test";
import { totals } from "./cart";
import {
  checkDiscount,
  discountBase,
  parsePercent,
  percentText,
  presetInput,
  presetsFor,
  previewAmount,
  readDiscountPresets,
  requiredBp,
  uncovered,
  withinLimit,
} from "./discounts";
import { emptyCart, line } from "./fixtures";
import type { Cart, CartDiscount } from "./types";

const cart = (): Cart => ({ ...emptyCart(), lines: [line(1, 20_000), line(2, 30_000)] });
const disc = (over: Partial<CartDiscount>): CartDiscount => ({
  id: "d1",
  kind: "percent",
  value: 1000,
  reason: "",
  created_by: "kasir",
  created_at: "2026-12-09T03:00:00Z",
  approval: null,
  ...over,
});

describe("discount rules (CORE-12)", () => {
  test("an order discount of 10% on 20.000 and 30.000 is allocated 2.000 and 3.000 (criterion 1)", () => {
    const t = totals({ ...cart(), discount: disc({}) });
    expect(t.lines.map((l) => l.order_discount_alloc)).toEqual([2_000, 3_000]);
    expect(t.total).toBe(45_000);
  });

  test("the base is the line gross for a line and the subtotal for the order", () => {
    const c = {
      ...cart(),
      lines: [line(1, 20_000, 1000, { discount: disc({ kind: "amount", value: 5_000 }) }), line(2, 30_000)],
    };
    expect(discountBase(c, { line: c.lines[0].id })).toBe(20_000);
    expect(discountBase(c, "order")).toBe(45_000);
    expect(discountBase(c, { line: "nope" })).toBeNull();
  });

  test("limits by role: cashier 0% needs approval for 5%; supervisor 20% covers 20% but not 21% (criterion 3)", () => {
    expect(withinLimit({ kind: "percent", value: 500 }, 50_000, 0)).toBe(false);
    expect(withinLimit({ kind: "percent", value: 2000 }, 50_000, 2000)).toBe(true);
    expect(withinLimit({ kind: "percent", value: 2100 }, 50_000, 2000)).toBe(false);
    expect(requiredBp({ kind: "amount", value: 5_001 }, 50_000)).toBe(1001); // rounded up
  });

  test("checks: value, over the base, reason length, reason required with approval", () => {
    expect(checkDiscount({ kind: "percent", value: 0, reason: "" }, 1000, false)).toBe("value");
    expect(checkDiscount({ kind: "percent", value: 10_001, reason: "" }, 1000, false)).toBe("value");
    expect(checkDiscount({ kind: "amount", value: 1001, reason: "" }, 1000, false)).toBe("over_base");
    expect(checkDiscount({ kind: "amount", value: 100, reason: "x".repeat(201) }, 1000, false)).toBe(
      "reason_too_long",
    );
    expect(checkDiscount({ kind: "amount", value: 100, reason: " " }, 1000, true)).toBe("reason_required");
    expect(checkDiscount({ kind: "amount", value: 100, reason: "ok" }, 1000, true)).toBeNull();
  });

  test("an approved amount discount that grows past the approval (fewer items) is caught before paying", () => {
    const approval = {
      id: "a",
      permission: "order.discount",
      approver_id: "spv",
      approved_at: "2026-12-09T03:00:00Z",
      target_id: "d1",
    };
    const d = disc({ kind: "amount", value: 10_000, approval, approved_bp: 2000 });
    expect(uncovered({ ...cart(), discount: d }, () => 0)).toHaveLength(0); // 10.000 of 50.000 = 20%
    const smaller = { ...cart(), lines: [line(1, 20_000)], discount: d }; // now 50%
    expect(uncovered(smaller, () => 0).map((x) => x.id)).toEqual(["d1"]);
    expect(uncovered(smaller, () => 10_000)).toHaveLength(0); // the giver's own limit covers it
  });

  test("only a discount flagged by the module path is exempt from the limit, never one with a modul: reason", () => {
    const typed = disc({ kind: "percent", value: 10_000, reason: "modul:promo:x" });
    expect(uncovered({ ...cart(), discount: typed }, () => 0).map((x) => x.id)).toEqual(["d1"]);
    expect(uncovered({ ...cart(), discount: { ...typed, module: true } }, () => 0)).toHaveLength(0);
    expect(checkDiscount({ kind: "percent", value: 1000, reason: "modul:x" }, 1000, false)).toBe(
      "reserved_reason",
    );
    expect(checkDiscount({ kind: "percent", value: 1000, reason: "modul:x" }, 1000, false, true)).toBeNull();
  });

  test("percent text and preview", () => {
    expect(parsePercent("12,5")).toBe(1250);
    expect(parsePercent("100")).toBe(10_000);
    expect(parsePercent("101")).toBeNull();
    expect(percentText(1250)).toBe("12,5");
    expect(previewAmount({ kind: "percent", value: 1000 }, 47_500)).toBe(4_750);
    expect(previewAmount({ kind: "amount", value: 99_999 }, 47_500)).toBe(47_500);
  });
});

describe("ready-made discounts (PAR-02)", () => {
  const row = (id: string, over: object = {}) => ({
    id,
    name: id,
    kind: "percent",
    value: 1000,
    scope: "both",
    sort: 0,
    archived_at: null,
    ...over,
  });

  test("PAR-02 only enabled, well-formed presets are read, by sort", () => {
    const list = readDiscountPresets([
      row("b", { sort: 2 }),
      row("a", { sort: 1 }),
      row("gone", { archived_at: "2026-12-09T03:00:00Z" }),
      row("bad-kind", { kind: "x" }),
      row("zero", { value: 0 }),
      row("over", { value: 10_001 }),
      row("big-amount", { kind: "amount", value: 10_001 }),
    ]);
    expect(list.map((p) => p.id)).toEqual(["big-amount", "a", "b"]);
  });

  test("PAR-02 no presets means nothing to show (the dialog stays as it was)", () => {
    expect(readDiscountPresets([])).toEqual([]);
    expect(presetsFor([], "order")).toEqual([]);
  });

  test("PAR-02 scope: a line preset is not offered for the order and the other way round", () => {
    const list = readDiscountPresets([
      row("both"),
      row("order", { scope: "order", sort: 1 }),
      row("line", { scope: "line", sort: 2 }),
    ]);
    expect(presetsFor(list, "order").map((p) => p.id)).toEqual(["both", "order"]);
    expect(presetsFor(list, { line: "l1" }).map((p) => p.id)).toEqual(["both", "line"]);
  });

  test("PAR-02 a preset pre-fills a plain discount with the reason preset:<name>", () => {
    expect(presetInput({ name: "Member 10%", kind: "percent", value: 1000 })).toEqual({
      kind: "percent",
      value: 1000,
      reason: "preset:Member 10%",
    });
    expect(presetInput({ name: "x".repeat(300), kind: "amount", value: 5000 }).reason).toHaveLength(200);
  });

  test("PAR-02 a preset follows the limit of the giver and its amount is the one of a typed discount", () => {
    const member = presetInput({ name: "Member 10%", kind: "percent", value: 1000 });
    const cut = presetInput({ name: "Potongan", kind: "amount", value: 5000 });
    // Cashier 0%: above the limit, so the supervisor PIN is still asked; supervisor 20% covers 10%.
    expect(withinLimit(member, 50_000, 0)).toBe(false);
    expect(withinLimit(member, 50_000, 2000)).toBe(true);
    expect(withinLimit(cut, 50_000, 1000)).toBe(true);
    expect(previewAmount(member, 47_500)).toBe(4_750);
    expect(previewAmount(cut, 47_500)).toBe(5_000);
    // Rules of a typed discount apply: not above the base, reason (preset:) is not the reserved module prefix.
    expect(checkDiscount(cut, 3_000, false)).toBe("over_base");
    expect(checkDiscount(member, 50_000, true)).toBeNull();
  });

  test("PAR-02 totals with a preset discount equal those of the same typed discount", () => {
    const typed = totals({ ...cart(), discount: disc({ kind: "percent", value: 1000, reason: "" }) });
    const viaPreset = totals({
      ...cart(),
      discount: disc({ ...presetInput({ name: "Member 10%", kind: "percent", value: 1000 }) }),
    });
    expect(viaPreset.total).toBe(typed.total);
    expect(viaPreset.lines.map((l) => l.order_discount_alloc)).toEqual([2_000, 3_000]);
  });
});
