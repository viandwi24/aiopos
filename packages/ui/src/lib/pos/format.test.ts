import { describe, expect, test } from "bun:test";
import { formatIDR } from "./format";

describe("formatIDR", () => {
  test("full form: Rp, dot thousands, no decimals, no space", () => {
    expect(formatIDR(0)).toBe("Rp0");
    expect(formatIDR(500)).toBe("Rp500");
    expect(formatIDR(12_500)).toBe("Rp12.500");
    expect(formatIDR(158_400)).toBe("Rp158.400");
    expect(formatIDR(4_860_000)).toBe("Rp4.860.000");
    expect(formatIDR(1_000_000_000_000)).toBe("Rp1.000.000.000.000");
  });

  test("negative uses the real minus sign", () => {
    expect(formatIDR(-12_500)).toBe("−Rp12.500");
    expect(formatIDR(-1, { compact: true })).toBe("−Rp1");
  });

  test("compact form", () => {
    expect(formatIDR(800, { compact: true })).toBe("Rp800");
    expect(formatIDR(12_500, { compact: true })).toBe("Rp12,5rb");
    expect(formatIDR(800_000, { compact: true })).toBe("Rp800rb");
    expect(formatIDR(1_200_000, { compact: true })).toBe("Rp1,2 jt");
    expect(formatIDR(1_250_000, { compact: true })).toBe("Rp1,3 jt");
    expect(formatIDR(3_000_000_000, { compact: true })).toBe("Rp3 M");
    expect(formatIDR(2_500_000_000_000, { compact: true })).toBe("Rp2,5 T");
  });

  test("compact rolls over instead of showing 1000rb", () => {
    expect(formatIDR(999_950, { compact: true })).toBe("Rp1 jt");
    expect(formatIDR(999_949, { compact: true })).toBe("Rp999,9rb");
  });

  test("symbol can be left out (chart axes)", () => {
    expect(formatIDR(800_000, { compact: true, symbol: false })).toBe("800rb");
    expect(formatIDR(12_500, { symbol: false })).toBe("12.500");
  });

  test("a fraction or unsafe number is refused", () => {
    expect(() => formatIDR(10.5)).toThrow(RangeError);
    expect(() => formatIDR(Number.NaN)).toThrow(RangeError);
    expect(() => formatIDR(Number.MAX_SAFE_INTEGER + 2)).toThrow(RangeError);
  });
});
