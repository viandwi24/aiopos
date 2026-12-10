import { describe, expect, test } from "bun:test";
import { starterCategories } from "./starter.js";
import { defaultSelling, orderedSubtypes, presetOf, SUBTYPES, sellingOptions } from "./subtypes.js";

describe("subtypes", () => {
  test("16 kinds, each deriving one of the four presets", () => {
    expect(SUBTYPES).toHaveLength(16);
    expect(new Set(SUBTYPES.map((s) => s.key)).size).toBe(16);
    expect(new Set(SUBTYPES.map((s) => s.preset))).toEqual(new Set(["fnb", "retail", "service", "other"]));
  });

  test("preset per kind matches the spec table", () => {
    const fnb = ["warung_makan", "kafe", "restoran", "jajanan", "kue_roti"] as const;
    const retail = ["kelontong", "grosir", "fashion", "elektronik", "kecantikan", "toko_online"] as const;
    const service = ["salon", "laundry", "bengkel", "jasa_lain"] as const;
    for (const k of fnb) expect(presetOf(k)).toBe("fnb");
    for (const k of retail) expect(presetOf(k)).toBe("retail");
    for (const k of service) expect(presetOf(k)).toBe("service");
    expect(presetOf("lainnya")).toBe("other");
  });

  test("default selling ways", () => {
    for (const k of ["warung_makan", "kafe", "restoran"] as const)
      expect(defaultSelling(k)).toEqual(["dine_in", "takeaway"]);
    for (const k of ["jajanan", "kue_roti"] as const) expect(defaultSelling(k)).toEqual(["takeaway"]);
    for (const s of SUBTYPES.filter((s) => s.preset !== "fnb")) expect(defaultSelling(s.key)).toEqual([]);
  });

  test("kinds of the sign-up preset come first", () => {
    const list = orderedSubtypes("retail");
    expect(list).toHaveLength(16);
    expect(list.slice(0, 6).every((s) => s.preset === "retail")).toBe(true);
    expect(orderedSubtypes().map((s) => s.key)).toEqual(SUBTYPES.map((s) => s.key));
  });

  test("dine in only offered to food and drink", () => {
    expect(sellingOptions("fnb")).toContain("dine_in");
    expect(sellingOptions("retail")).not.toContain("dine_in");
    expect(sellingOptions("retail")).toContain("wholesale");
  });

  test("art key and label key per kind", () => {
    const s = SUBTYPES.find((x) => x.key === "kue_roti");
    expect(s?.art).toBe("type-kue-roti");
    expect(s?.labelKey).toBe("setup.subtypes.kue_roti");
  });
});

describe("starter categories", () => {
  test("names only, per the spec table", () => {
    expect(starterCategories("kafe")).toEqual(["Kopi", "Non-kopi", "Makanan", "Camilan"]);
    expect(starterCategories("jasa_lain")).toEqual(["Jasa"]);
    expect(starterCategories("toko_online")).toEqual([]);
    expect(starterCategories("lainnya")).toEqual([]);
    expect(starterCategories(null)).toEqual([]);
  });

  test("every kind has a list and no duplicates inside it", () => {
    for (const s of SUBTYPES) {
      const list = starterCategories(s.key).map((n) => n.toLowerCase());
      expect(new Set(list).size).toBe(list.length);
    }
  });
});
