import { describe, expect, test } from "bun:test";
import { safeNext } from "./next.js";

describe("safeNext", () => {
  test("keeps a path of this app, with its query", () => {
    expect(safeNext("/admin/produk?x=1")).toBe("/admin/produk?x=1");
  });
  test("refuses another site, in any spelling", () => {
    for (const bad of [
      "https://evil.example",
      "//evil.example",
      "/\\evil.example",
      "/\t/evil.example",
      "/\n/evil.example",
      "//",
      "//[",
      "/\t//",
      "//host:99999",
      "evil",
      "javascript:1",
    ])
      expect(safeNext(bad)).toBe("/admin");
  });
  test("falls back when empty or pointing at the sign-in page", () => {
    expect(safeNext(null)).toBe("/admin");
    expect(safeNext("")).toBe("/admin");
    expect(safeNext("/masuk?next=/admin")).toBe("/admin");
  });
});
