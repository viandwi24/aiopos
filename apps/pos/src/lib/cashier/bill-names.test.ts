import { describe, expect, test } from "bun:test";
import { nextBillName } from "./bill-names";

describe("default bill name", () => {
  test("starts at 1 and follows the highest number in use", () => {
    expect(nextBillName([])).toBe("Tagihan 1");
    expect(nextBillName(["Meja 4", "Budi"])).toBe("Tagihan 1");
    expect(nextBillName(["Tagihan 1", "tagihan 3", "Meja 9"])).toBe("Tagihan 4");
  });
});
