import { afterEach, describe, expect, test } from "bun:test";
import { receiptLineDetails } from "../../cashier/print/receipt-lines";
import type { CartLine } from "../../cashier/types";
import { registry } from "../index";
import "./hook";
import { BUNDLES_KEY, readBundle } from "./rows";
import { clearBundles, contentsOf, setBundles } from "./state";

const line = { product_id: "pk" } as CartLine;

afterEach(() => {
  registry.setActive([]);
  clearBundles();
});

function load() {
  const b = readBundle("pk", {
    components: [
      { variant_id: "v1", qty: 2 },
      { variant_id: "v2", qty: 1 },
    ],
  });
  expect(b).not.toBeNull();
  setBundles(
    b ? [b] : [],
    [
      { id: "v1", product_id: "p1", name: "" },
      { id: "v2", product_id: "p2", name: "Besar" },
    ],
    [
      { id: "p1", name: "Kopi" },
      { id: "p2", name: "Roti" },
    ],
  );
}

describe("bundle contents", () => {
  test("entity row is read safely", () => {
    expect(readBundle("pk", { components: [{ variant_id: "v1", qty: 0 }] })).toBeNull();
    expect(readBundle("pk", {})).toBeNull();
    expect(readBundle("pk", { components: [] })?.components).toEqual([]);
  });

  test("text of the contents, names as the cart line shows them", () => {
    load();
    expect(contentsOf("pk")).toBe("2× Kopi, 1× Roti Besar");
    expect(contentsOf("other")).toBeUndefined();
  });

  test("receipt rows only while the module is on", () => {
    load();
    expect(receiptLineDetails(line)).toEqual([]);
    registry.setActive([BUNDLES_KEY]);
    expect(receiptLineDetails(line)).toEqual(["isi: 2× Kopi, 1× Roti Besar"]);
    expect(receiptLineDetails({ product_id: "x" } as CartLine)).toEqual([]);
  });

  test("an archived bundle shows nothing", () => {
    setBundles([{ id: "pk", components: [{ variant_id: "v1", qty: 1 }], archived_at: "t" }], [], []);
    expect(contentsOf("pk")).toBeUndefined();
  });
});
