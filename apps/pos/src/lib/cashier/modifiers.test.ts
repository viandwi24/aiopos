import { describe, expect, test } from "bun:test";
import { addItem, lineTotal, totals } from "./cart";
import { normalizeCatalog, normalizeGroups } from "./catalog";
import { emptyCart, product } from "./fixtures";
import {
  checkSelection,
  modifiersTotal,
  productGroups,
  sameModifiers,
  toggleOption,
  toLineModifiers,
} from "./modifiers";
import { cartToRows, readModifiers, rowsToCart } from "./rows";
import type { ModifierGroup } from "./types";

const SIZE: ModifierGroup = {
  id: "g-size",
  name: "Ukuran",
  min_select: 1,
  max_select: 1,
  options: [
    { id: "s", name: "Kecil", price_delta: 0 },
    { id: "l", name: "Besar", price_delta: 5_000 },
  ],
};
const TOP: ModifierGroup = {
  id: "g-top",
  name: "Topping",
  min_select: 0,
  max_select: 2,
  options: [
    { id: "a", name: "Boba", price_delta: 3_000 },
    { id: "b", name: "Jelly", price_delta: 2_000 },
    { id: "c", name: "Keju", price_delta: 4_000 },
  ],
};
const deps = {
  id: () => "0193a6f2-4000-7000-8000-000000000001",
  now: () => new Date("2026-12-09T03:00:00Z"),
};

describe("selection rules (CORE-09)", () => {
  test("a required group without a choice blocks the line; an optional one does not", () => {
    expect(checkSelection([SIZE, TOP], {})).toEqual({ "g-size": "below_min" });
    expect(checkSelection([SIZE, TOP], { "g-size": ["l"] })).toEqual({});
    expect(checkSelection([TOP], { "g-top": ["a", "b", "c"] })).toEqual({ "g-top": "above_max" });
    expect(checkSelection([TOP], { "g-top": ["zzz"] })).toEqual({ "g-top": "unknown_option" });
    expect(toLineModifiers([SIZE], {})).toBeNull();
  });

  test("a group of one acts like a radio; a group of more toggles up to its max", () => {
    expect(toggleOption(SIZE, ["s"], "l")).toEqual(["l"]);
    expect(toggleOption(SIZE, ["l"], "l")).toEqual(["l"]); // required: cannot be cleared
    expect(toggleOption({ ...SIZE, min_select: 0 }, ["l"], "l")).toEqual([]);
    expect(toggleOption(TOP, ["a", "b"], "c")).toEqual(["a", "b"]);
    expect(toggleOption(TOP, ["a", "b"], "a")).toEqual(["b"]);
  });

  test("options are copied in group then option order with name and price", () => {
    const mods = toLineModifiers([SIZE, TOP], { "g-top": ["b", "a"], "g-size": ["l"] });
    expect(mods?.map((m) => m.name)).toEqual(["Besar", "Boba", "Jelly"]);
    expect(mods?.[0]).toEqual({
      group_id: "g-size",
      group_name: "Ukuran",
      modifier_id: "l",
      name: "Besar",
      price_delta: 5_000,
    });
    expect(modifiersTotal(mods ?? [])).toBe(10_000);
  });

  test("line total = (variant + options) x qty (criterion 2), and the same choice adds to the same line", () => {
    const p = product(1, "Teh", 10_000);
    const mods = toLineModifiers([SIZE], { "g-size": ["l"] }) ?? [];
    let cart = addItem(emptyCart(), p, p.variants[0], deps, 2000, mods);
    expect(lineTotal(cart.lines[0])).toBe(30_000);
    expect(totals(cart).subtotal).toBe(30_000);
    cart = addItem(cart, p, p.variants[0], deps, 1000, mods);
    expect(cart.lines).toHaveLength(1);
    const plain = addItem(cart, p, p.variants[0], { ...deps, id: () => "other" });
    expect(plain.lines).toHaveLength(2);
    expect(sameModifiers(plain.lines[0].modifiers, plain.lines[1].modifiers)).toBe(false);
  });

  test("modifiers survive the local store round trip; a broken item is dropped", () => {
    const p = product(1, "Teh", 10_000);
    const cart = addItem(
      emptyCart(),
      p,
      p.variants[0],
      deps,
      1000,
      toLineModifiers([SIZE], { "g-size": ["l"] }) ?? [],
    );
    const { order, lines } = cartToRows(cart);
    expect(lines[0].modifiers_total).toBe(5_000);
    expect(rowsToCart(order, lines)?.lines[0].modifiers?.[0].name).toBe("Besar");
    expect(readModifiers([{ group_id: "g", modifier_id: "m", name: "X", price_delta: -1 }])).toEqual([]);
  });
});

describe("catalog groups", () => {
  test("groups whose minimum cannot be met are dropped; products keep only known groups in order", () => {
    const groups = normalizeGroups([
      {
        id: "g1",
        name: "Gula",
        min_select: 1,
        max_select: 1,
        options: [{ id: "o", name: "Normal", price_delta: 0 }],
      },
      {
        id: "g2",
        name: "Rusak",
        min_select: 2,
        max_select: 2,
        options: [{ id: "o", name: "A", price_delta: 0 }],
      },
      {
        id: "g3",
        name: "Arsip",
        min_select: 0,
        max_select: 1,
        options: [{ id: "o", name: "A", price_delta: 0 }],
        archived_at: "x",
      },
    ]);
    expect(Object.keys(groups)).toEqual(["g1"]);
    const catalog = normalizeCatalog(
      [],
      [{ id: "p", name: "Teh", modifier_group_ids: ["g2", "g1", "g3"] }],
      [{ id: "v", product_id: "p", price: 5_000 }],
      [
        {
          id: "g1",
          name: "Gula",
          min_select: 1,
          max_select: 1,
          options: [{ id: "o", name: "Normal", price_delta: 0 }],
        },
      ],
    );
    expect(catalog.products[0].modifier_group_ids).toEqual(["g1"]);
    expect(productGroups(catalog.products[0], catalog).map((g) => g.name)).toEqual(["Gula"]);
  });
});
