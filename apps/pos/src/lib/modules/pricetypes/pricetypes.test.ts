import { beforeEach, describe, expect, test } from "bun:test";
import { hookedPrice } from "../../cashier/price-hooks";
import { saleMutations } from "../../cashier/sale-hooks";
import type { Cart } from "../../cashier/types";
import { registry } from "../index";
import { pinCart, shared } from "./hook";
import { PriceIndex } from "./logic";
import { readCustomerType, readPrice, readType } from "./rows";
import "./hook";

const T = [
  readType("reseller", { name: "Reseller", sort: 1 }),
  readType("grosir", { name: "Grosir", sort: 2 }),
].filter((x) => x !== null);
const P = [
  readPrice("p1", { type_id: "reseller", variant_id: "kopi", price: 12000 }),
  readPrice("p2", { type_id: "grosir", variant_id: "kopi", price: 10000 }),
].filter((x) => x !== null);
const C = [
  readCustomerType("sari", { type_id: "reseller" }),
  readCustomerType("budi", { type_id: null }),
].filter((x) => x !== null);

beforeEach(() => {
  shared.index = new PriceIndex(T, P, C);
  shared.pins.clear();
  registry.setActive(["retail.price_types"]);
});

describe("price types", () => {
  test("rows refuse malformed data", () => {
    expect(readType("x", { sort: 1 })).toBeNull();
    expect(readPrice("x", { type_id: "a", variant_id: "b", price: 1.5 })).toBeNull();
    expect(readCustomerType("x", { type_id: 5 })).toBeNull();
  });

  test("no customer or no type means the ordinary price", () => {
    pinCart("c1", null);
    expect(hookedPrice("c1", "kopi")).toBeNull();
    pinCart("c2", "budi");
    expect(hookedPrice("c2", "kopi")).toBeNull();
  });

  test("a customer with a type gets the type price; a variant without one gets none", () => {
    pinCart("c1", null);
    expect(pinCart("c1", "sari")).toBe(true); // the type changed: the lines are priced again
    expect(hookedPrice("c1", "kopi")).toBe(12000);
    expect(hookedPrice("c1", "teh")).toBeNull();
  });

  test("changing the customer back restores the ordinary price", () => {
    pinCart("c1", "sari");
    pinCart("c1", null);
    expect(hookedPrice("c1", "kopi")).toBeNull();
  });

  test("the first look at a cart does not ask for a re-price, and a type change of the owner leaves it alone", () => {
    expect(pinCart("c1", "sari")).toBe(false);
    shared.index = new PriceIndex(
      T,
      P,
      [readCustomerType("sari", { type_id: "grosir" })].filter((x) => x !== null),
    );
    expect(pinCart("c1", "sari")).toBe(false);
    expect(hookedPrice("c1", "kopi")).toBe(12000);
  });

  test("an archived type has no price", () => {
    const archived = [{ ...T[0], archived_at: "2026-01-01" }, T[1]];
    shared.index = new PriceIndex(archived, P, C);
    pinCart("c1", "sari");
    expect(hookedPrice("c1", "kopi")).toBeNull();
  });

  test("the sale carries one tag when a type was used, none otherwise", () => {
    pinCart("c1", "sari");
    pinCart("c2", null);
    expect(saleMutations({ id: "c1" } as Cart)).toEqual([
      { type: "retail.price_types.tag", payload: { order_id: "c1", type_id: "reseller" } },
    ]);
    expect(saleMutations({ id: "c2" } as Cart)).toEqual([]);
  });

  test("module off: no price, no tag", () => {
    pinCart("c1", "sari");
    registry.setActive([]);
    expect(hookedPrice("c1", "kopi")).toBeNull();
    expect(saleMutations({ id: "c1" } as Cart)).toEqual([]);
  });
});
