import { afterEach, describe, expect, test } from "bun:test";
import { saleMutations } from "../../cashier/sale-hooks";
import type { Cart, CartLine } from "../../cashier/types";
import { registry } from "../index";
import "./hook";
import { asksForStaff, linesMutation } from "./logic";
import { COMMISSION_KEY, LINES_MUTATION } from "./rows";
import { allStaff, clearStaff, setStaff } from "./state";

const line = (id: string, status: "active" | "removed" = "active"): CartLine =>
  ({
    id,
    product_id: "p",
    variant_id: "v",
    product_name: "Potong",
    variant_name: "",
    category_id: null,
    qty_milli: 1000,
    unit_price: 50000,
    tax_exempt: false,
    note: "",
    status,
    created_at: "",
  }) as CartLine;
const cart = (lines: CartLine[]): Cart => ({ id: "order-1", lines }) as unknown as Cart;

afterEach(() => {
  registry.setActive([]);
  clearStaff();
});

describe("staff per line", () => {
  test("only services ask for a staff member", () => {
    expect(asksForStaff("service")).toBe(true);
    expect(asksForStaff("item")).toBe(false);
    expect(asksForStaff(undefined)).toBe(false);
  });

  test("the mutation names the chosen staff of active lines only", () => {
    const chosen = new Map([
      ["a", { id: "s1", name: "Rina" }],
      ["b", { id: "s2", name: "Dewi" }],
    ]);
    const out = linesMutation(cart([line("a"), line("b", "removed"), line("c")]), chosen);
    expect(out).toEqual([
      { type: LINES_MUTATION, payload: { order_id: "order-1", lines: [{ line_id: "a", staff_id: "s1" }] } },
    ]);
    expect(linesMutation(cart([line("c")]), chosen)).toEqual([]);
  });

  test("module off: the sale gets no extra mutation and keeps nothing", () => {
    setStaff("a", { id: "s1", name: "Rina" });
    expect(saleMutations(cart([line("a")])).filter((m) => m.type === LINES_MUTATION)).toEqual([]);
  });

  test("module on: the choices ride the sale once and are forgotten", () => {
    registry.setActive([COMMISSION_KEY]);
    setStaff("a", { id: "s1", name: "Rina" });
    const sale = saleMutations(cart([line("a")])).filter((m) => m.type === LINES_MUTATION);
    expect(sale).toHaveLength(1);
    expect(allStaff().size).toBe(0);
  });
});
