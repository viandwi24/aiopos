import { describe, expect, test } from "bun:test";
import {
  createBody,
  emptyFields,
  hasErrors,
  newRow,
  newVariantBody,
  productPatch,
  rowOf,
  validate,
  variantPatch,
} from "./product-form.js";
import type { Variant } from "./summary.js";

const words = { nameRequired: "nama", priceInvalid: "harga", costInvalid: "modal" };
const variant: Variant = {
  id: "v1",
  name: "Biasa",
  is_default: true,
  sku: "A-1",
  barcode: null,
  price: 15000,
  cost: 9000,
  archived: false,
};

describe("validate", () => {
  test("only name and price are required", () => {
    const row = { ...newRow("r"), price: "15.000" };
    expect(hasErrors(validate({ ...emptyFields, name: "Kopi" }, [row], words))).toBe(false);
  });
  test("missing name, bad price and bad cost are each reported", () => {
    const errors = validate(emptyFields, [{ ...newRow("r"), price: "1,5", cost: "abc" }], words);
    expect(errors.name).toBe("nama");
    expect(errors.prices.r).toBe("harga");
    expect(errors.costs.r).toBe("modal");
  });
  test("an archived variant is not checked", () => {
    const row = { ...newRow("r"), price: "", archived: true };
    expect(hasErrors(validate({ ...emptyFields, name: "x" }, [row], words))).toBe(false);
  });
});

describe("createBody", () => {
  test("name and price alone leave every optional key out", () => {
    const body = createBody("id-1", { ...emptyFields, name: " Kopi " }, { ...newRow("r"), price: "15.000" });
    expect(body).toEqual({
      id: "id-1",
      name: "Kopi",
      price: 15000,
      kind: "item",
      track_stock: true,
      tax_exempt: false,
    });
  });
  test("optional boxes are sent when filled, and a service does not track stock", () => {
    const body = createBody(
      "id-1",
      { ...emptyFields, name: "Potong rambut", kind: "service", categoryId: "c1" },
      { ...newRow("r"), price: "30000", cost: "0", sku: " S-1 ", barcode: "899" },
    );
    expect(body).toMatchObject({
      kind: "service",
      track_stock: false,
      category_id: "c1",
      cost: 0,
      sku: "S-1",
      barcode: "899",
    });
  });
});

describe("patches", () => {
  test("product patch carries only changes; clearing the category sends null", () => {
    const before = { ...emptyFields, name: "Kopi", categoryId: "c1" };
    expect(productPatch(before, before)).toEqual({});
    expect(productPatch(before, { ...before, name: "Kopi susu", categoryId: "" })).toEqual({
      name: "Kopi susu",
      category_id: null,
    });
  });
  test("the fee flag is sent on create only when set, and on edit only when changed (PAR-16)", () => {
    const flagged = createBody(
      "id-1",
      { ...emptyFields, name: "Es Krim", feeFlag: true },
      { ...newRow("r"), price: "8000" },
    );
    expect(flagged.fee_flag).toBe(true);
    const before = { ...emptyFields, name: "Es Krim" };
    expect(productPatch(before, { ...before, feeFlag: true })).toEqual({ fee_flag: true });
    expect(productPatch({ ...before, feeFlag: true }, before)).toEqual({ fee_flag: false });
  });
  test("variant patch carries only changes; an emptied cost becomes null", () => {
    const row = rowOf(variant);
    expect(variantPatch(variant, row)).toEqual({});
    expect(variantPatch(variant, { ...row, price: "16.000", cost: "", barcode: "123" })).toEqual({
      price: 16000,
      cost: null,
      barcode: "123",
    });
    expect(variantPatch(variant, { ...row, archived: true })).toEqual({ archived: true });
  });
  test("an unfilled new variant takes a generic name", () => {
    expect(newVariantBody("v2", { ...newRow("k"), price: "1000" })).toEqual({
      id: "v2",
      name: "Varian",
      price: 1000,
    });
  });
});
