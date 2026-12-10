import { describe, expect, test } from "bun:test";
import {
  addLine,
  type CartLine,
  checkChoice,
  lineKey,
  MAX_QTY_PER_LINE,
  MAX_QTY_TOTAL,
  type MenuGroup,
  orderBody,
  orderUrl,
  setQty,
  subtotal,
  toggleOption,
  totalQty,
} from "./cart.js";

const line = (over: Partial<CartLine> = {}): CartLine => ({
  key: lineKey("v1", [], ""),
  product_id: "p1",
  product_name: "Kopi",
  variant_id: "v1",
  variant_name: "",
  unit_price: 15000,
  modifier_ids: [],
  modifier_names: [],
  modifiers_total: 0,
  qty: 1,
  note: "",
  ...over,
});

const size: MenuGroup = {
  id: "g1",
  name: "Ukuran",
  min_select: 1,
  max_select: 1,
  options: [
    { id: "o1", name: "Biasa", price_delta: 0 },
    { id: "o2", name: "Besar", price_delta: 3000 },
  ],
};
const extras: MenuGroup = {
  id: "g2",
  name: "Tambahan",
  min_select: 0,
  max_select: 2,
  options: [
    { id: "e1", name: "Es", price_delta: 0 },
    { id: "e2", name: "Boba", price_delta: 5000 },
    { id: "e3", name: "Jelly", price_delta: 4000 },
  ],
};

describe("choices", () => {
  test("a required group stays unmet until one option is picked", () => {
    expect(checkChoice([size, extras], {})).toEqual({ g1: "below_min" });
    expect(checkChoice([size, extras], { g1: ["o1"] })).toEqual({});
    expect(checkChoice([size], { g1: ["o1", "o2"] })).toEqual({ g1: "above_max" });
  });
  test("a group of one is a radio, a larger group toggles up to its maximum", () => {
    expect(toggleOption(size, [], "o1")).toEqual(["o1"]);
    expect(toggleOption(size, ["o1"], "o2")).toEqual(["o2"]);
    expect(toggleOption(size, ["o1"], "o1")).toEqual(["o1"]); // a required radio cannot be cleared
    expect(toggleOption(extras, ["e1"], "e2")).toEqual(["e1", "e2"]);
    expect(toggleOption(extras, ["e1", "e2"], "e3")).toEqual(["e1", "e2"]); // past the maximum
    expect(toggleOption(extras, ["e1", "e2"], "e1")).toEqual(["e2"]);
  });
});

describe("cart", () => {
  test("the same choice adds up, another option is its own line", () => {
    const a = addLine([], line());
    const b = addLine(a.lines, line());
    expect(b.lines).toHaveLength(1);
    expect(b.lines[0]?.qty).toBe(2);
    const c = addLine(
      b.lines,
      line({ key: lineKey("v1", ["o2"], ""), modifier_ids: ["o2"], modifiers_total: 3000 }),
    );
    expect(c.lines).toHaveLength(2);
  });
  test("the option order does not matter for the key", () => {
    expect(lineKey("v", ["b", "a"], "")).toBe(lineKey("v", ["a", "b"], ""));
  });
  test("limits: per line, in total, and in lines", () => {
    const full = addLine([], line({ qty: MAX_QTY_PER_LINE }));
    expect(addLine(full.lines, line()).result).toBe("too_many_items");
    let lines: CartLine[] = [];
    for (let i = 0; i < 3; i++) lines = addLine(lines, line({ key: `k${i}`, qty: MAX_QTY_PER_LINE })).lines;
    expect(totalQty(lines)).toBe(MAX_QTY_TOTAL);
    expect(addLine(lines, line({ key: "x" })).result).toBe("too_many_items");
    let many: CartLine[] = [];
    for (let i = 0; i < 30; i++) many = addLine(many, line({ key: `m${i}` })).lines;
    expect(addLine(many, line({ key: "m30" })).result).toBe("too_many_lines");
  });
  test("a quantity of zero removes the line, above the limit it is refused", () => {
    const lines = [line({ qty: 2 })];
    expect(setQty(lines, lines[0]?.key ?? "", 0)).toEqual([]);
    expect(setQty(lines, lines[0]?.key ?? "", 3)[0]?.qty).toBe(3);
    expect(setQty(lines, lines[0]?.key ?? "", MAX_QTY_PER_LINE + 1)[0]?.qty).toBe(2);
  });
  test("subtotal is (price + options) x quantity through the shared money function", () => {
    expect(subtotal([line({ qty: 2, modifiers_total: 3000 }), line({ key: "t", unit_price: 20000 })])).toBe(
      56000,
    );
  });
});

describe("request", () => {
  test("the body has ids, quantities, options and notes, and no price", () => {
    const body = orderBody(
      "id-1",
      [line({ qty: 2, modifier_ids: ["o2"], modifiers_total: 3000, note: " tanpa es " })],
      " Sari ",
      "  ",
    );
    expect(body).toEqual({
      id: "id-1",
      customer_name: "Sari",
      lines: [{ variant_id: "v1", qty: 2, modifier_ids: ["o2"], note: "tanpa es" }],
    });
    const raw = JSON.stringify(body);
    expect(raw).not.toContain("price");
    expect(raw).not.toContain("total");
  });
  test("the QR address is origin plus /pesan/token", () => {
    expect(orderUrl("https://pos.example/", "abc")).toBe("https://pos.example/pesan/abc");
  });
});

describe("polling pace", () => {
  test("backs off after failures and obeys Retry-After", async () => {
    const { nextPollDelay } = await import("./view.js");
    expect(nextPollDelay(0, null)).toBe(4000);
    expect(nextPollDelay(1, null)).toBe(8000);
    expect(nextPollDelay(2, null)).toBe(15000);
    expect(nextPollDelay(9, null)).toBe(30000);
    expect(nextPollDelay(0, 45)).toBe(45000);
    expect(nextPollDelay(3, 5)).toBe(30000);
  });
});
