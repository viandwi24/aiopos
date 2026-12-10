import { describe, expect, test } from "bun:test";
import { combine, generate, MAX_GENERATED, splitValues } from "./variant-generator.js";

const base = { first: "Merah, Biru, Hijau", second: "S, M, L", price: "25.000", cost: "12000", skuStem: "" };

describe("splitValues", () => {
  test("splits on comma, newline and semicolon, trims, drops empties and repeats of any case", () => {
    expect(splitValues(" Merah ,biru\nHijau;; merah ,  ")).toEqual(["Merah", "biru", "Hijau"]);
    expect(splitValues("Biru  Tua, Biru Tua")).toEqual(["Biru Tua"]);
    expect(splitValues("")).toEqual([]);
  });
});

describe("generate", () => {
  test("3 x 3 makes 9 variants named 'Merah / S' in reading order with the price and cost given", () => {
    const r = generate(base);
    if (!r.ok) throw new Error(r.problem);
    expect(r.variants).toHaveLength(9);
    expect(r.variants[0]).toEqual({ name: "Merah / S", price: 25000, cost: 12000, sku: "" });
    expect(r.variants[1].name).toBe("Merah / M");
    expect(r.variants[8].name).toBe("Hijau / L");
    expect(combine(["a", "b"], ["x"])).toEqual(["a / x", "b / x"]);
  });

  test("an empty cost is no cost", () => {
    const r = generate({ ...base, cost: "" });
    if (!r.ok) throw new Error(r.problem);
    expect(r.variants[0].cost).toBeNull();
  });

  test("at most 100 combinations: 10 x 10 passes, 10 x 11 does not", () => {
    const ten = Array.from({ length: 10 }, (_, i) => `a${i}`).join(",");
    const eleven = Array.from({ length: 11 }, (_, i) => `b${i}`).join(",");
    const ok = generate({ ...base, first: ten, second: ten });
    expect(ok.ok && ok.variants.length).toBe(MAX_GENERATED);
    expect(generate({ ...base, first: ten, second: eleven })).toEqual({ ok: false, problem: "too_many" });
  });

  test("problems: an empty attribute, a bad price, a bad cost", () => {
    expect(generate({ ...base, first: " , " })).toEqual({ ok: false, problem: "first_empty" });
    expect(generate({ ...base, second: "" })).toEqual({ ok: false, problem: "second_empty" });
    expect(generate({ ...base, price: "" })).toEqual({ ok: false, problem: "price_invalid" });
    expect(generate({ ...base, price: "1,5" })).toEqual({ ok: false, problem: "price_invalid" });
    expect(generate({ ...base, cost: "abc" })).toEqual({ ok: false, problem: "cost_invalid" });
  });

  test("a name the product already has is refused, ignoring case", () => {
    expect(generate(base, ["merah / s"])).toEqual({ ok: false, problem: "duplicate_value" });
    expect(generate(base, ["Standar"]).ok).toBe(true);
  });

  test("SKUs from a stem are numbered, unique, and skip the ones already taken", () => {
    const r = generate({ ...base, first: "Merah,Biru", second: "S,M", skuStem: "ts" }, [], ["TS-2", "ts-3"]);
    if (!r.ok) throw new Error(r.problem);
    expect(r.variants.map((v) => v.sku)).toEqual(["ts-1", "ts-4", "ts-5", "ts-6"]);
    expect(new Set(r.variants.map((v) => v.sku.toLowerCase())).size).toBe(4);
  });

  test("without a stem the SKU stays empty so the server fills a unique one", () => {
    const r = generate(base);
    if (!r.ok) throw new Error(r.problem);
    expect(r.variants.every((v) => v.sku === "")).toBe(true);
  });
});
