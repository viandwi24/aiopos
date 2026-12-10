import { describe, expect, test } from "bun:test";
import {
  barcodeProblem,
  barcodeSvg,
  code128Internals,
  code128Modules,
  code128Symbols,
  ean8Modules,
  ean13Modules,
  eanCheckDigit,
  internalEan13,
  isEan8,
  isEan13,
  suggestFormat,
  withEan8Check,
  withEan13Check,
} from "./index";

const str = (m: boolean[] | null): string => (m ?? []).map((b) => (b ? "1" : "0")).join("");

describe("EAN check digits", () => {
  test("known EAN-13 numbers: the check digit of the first 12 digits is the last", () => {
    expect(withEan13Check("590123412345")).toBe("5901234123457");
    expect(withEan13Check("400638133393")).toBe("4006381333931");
    expect(withEan13Check("978020137962")).toBe("9780201379624");
    expect(eanCheckDigit("590123412345")).toBe(7);
  });

  test("known EAN-8 numbers", () => {
    expect(withEan8Check("9638507")).toBe("96385074");
    expect(withEan8Check("5512345")).toBe("55123457");
  });

  test("validity: a wrong check digit, a wrong length or a non-digit is refused", () => {
    expect(isEan13("5901234123457")).toBe(true);
    expect(isEan13("5901234123458")).toBe(false);
    expect(isEan13("590123412345")).toBe(false);
    expect(isEan13("590123412345A")).toBe(false);
    expect(isEan8("96385074")).toBe(true);
    expect(isEan8("96385075")).toBe(false);
  });

  test("a changed digit is always caught for every position of a sample", () => {
    const code = "5901234123457";
    for (let i = 0; i < 13; i++) {
      for (let d = 0; d <= 9; d++) {
        if (String(d) === code[i]) continue;
        // Changing one digit always breaks the sum (weights 1 and 3 are coprime with 10).
        expect(isEan13(code.slice(0, i) + d + code.slice(i + 1))).toBe(false);
      }
    }
  });

  test("internal EAN-13 starts with 2 and carries a valid check digit", () => {
    const code = internalEan13("12345678901");
    expect(code).toHaveLength(13);
    expect(code[0]).toBe("2");
    expect(isEan13(code)).toBe(true);
    expect(() => internalEan13("123")).toThrow();
  });
});

describe("EAN modules", () => {
  test("EAN-13 is 95 modules with guards, and the left digits follow the first digit's parity", () => {
    const m = str(ean13Modules("5901234123457"));
    expect(m).toHaveLength(95);
    expect(m.slice(0, 3)).toBe("101");
    expect(m.slice(45, 50)).toBe("01010");
    expect(m.slice(92)).toBe("101");
    // First digit 5 = LGGLLG; digits 9 0 1 2 3 4.
    expect(m.slice(3, 10)).toBe("0001011"); // 9 in L
    expect(m.slice(10, 17)).toBe("0100111"); // 0 in G
    expect(m.slice(17, 24)).toBe("0110011"); // 1 in G
    expect(m.slice(24, 31)).toBe("0010011"); // 2 in L
    // Right half uses R: 1 2 3 4 5 7.
    expect(m.slice(50, 57)).toBe("1100110"); // 1 in R
    expect(m.slice(85, 92)).toBe("1000100"); // 7 in R
  });

  test("EAN-13 with first digit 0 uses L for all left digits (UPC-A compatible)", () => {
    const m = str(ean13Modules("0012345678905"));
    expect(m).toHaveLength(95);
    expect(m.slice(3, 10)).toBe("0001101"); // 0 in L
  });

  test("EAN-8 is 67 modules, left digits L, right digits R", () => {
    const m = str(ean8Modules("96385074"));
    expect(m).toHaveLength(67);
    expect(m.slice(0, 3)).toBe("101");
    expect(m.slice(3, 10)).toBe("0001011"); // 9 in L
    expect(m.slice(31, 36)).toBe("01010");
    expect(m.slice(36, 43)).toBe("1001110"); // 5 in R
    expect(m.slice(64)).toBe("101");
  });

  test("invalid codes give no modules", () => {
    expect(ean13Modules("5901234123458")).toBeNull();
    expect(ean8Modules("96385075")).toBeNull();
  });
});

describe("Code 128", () => {
  test("the symbol table is complete: 106 distinct patterns of 6 elements summing to 11, bars of even total", () => {
    const { table } = code128Internals;
    expect(table).toHaveLength(106);
    expect(new Set(table).size).toBe(106);
    for (const p of table) {
      const w = [...p].map(Number);
      expect(w).toHaveLength(6);
      expect(w.reduce((a, b) => a + b, 0)).toBe(11);
      expect((w[0] + w[2] + w[4]) % 2).toBe(0);
      expect(Math.max(...w)).toBeLessThanOrEqual(4);
    }
    expect(table[0]).toBe("212222"); // space
    expect(table[code128Internals.startB]).toBe("211214");
    expect(table[code128Internals.startC]).toBe("211232");
    expect(table[code128Internals.codeC]).toBe("113141");
    expect(code128Internals.stop).toBe("2331112");
  });

  test("check symbol: start B 104 plus weighted values, modulo 103 (PJJ123C reference sum)", () => {
    // Wikipedia's worked example uses start A (103) and gets 54; with start B (104) the same data gives 55.
    const symbols = code128Symbols("PJJ123C");
    expect(symbols).toEqual([104, 48, 42, 42, 17, 18, 19, 35, 55]);
  });

  test("an even run of digits is packed in Code C", () => {
    // 4 digits: start C, "12" = 12, "34" = 34; check = (105 + 12*1 + 34*2) mod 103 = 185 mod 103 = 82.
    expect(code128Symbols("1234")).toEqual([105, 12, 34, 82]);
    // Odd length or letters stay in Code B.
    expect(code128Symbols("123")?.[0]).toBe(104);
    expect(code128Symbols("A1")?.[0]).toBe(104);
  });

  test("length: 11 modules per symbol (start, data, check) plus the 13 of the stop", () => {
    for (const value of ["A", "SKU-0001", "PJJ123C", "1234", "12345678"]) {
      const symbols = code128Symbols(value) as number[];
      const modules = code128Modules(value) as boolean[];
      expect(modules).toHaveLength(symbols.length * 11 + 13);
    }
    // Code B: one symbol per character plus start and check.
    expect(code128Modules("PJJ123C")).toHaveLength((7 + 2) * 11 + 13);
    // Code C: two digits per symbol.
    expect(code128Modules("12345678")).toHaveLength((4 + 2) * 11 + 13);
  });

  test("every drawing starts with a dark bar and ends with the stop's final two-module bar", () => {
    const m = str(code128Modules("A1"));
    expect(m.startsWith("11010010000")).toBe(true); // start B 211214
    expect(m.endsWith("1100011101011")).toBe(true); // stop 2331112
  });

  test("characters outside ASCII 32-126 are refused", () => {
    expect(code128Symbols("café")).toBeNull();
    expect(code128Symbols("")).toBeNull();
    expect(code128Symbols("a\tb")).toBeNull();
  });
});

describe("barcodeSvg and choosing a format", () => {
  test("suggestFormat keeps valid EAN digits and falls back to Code 128", () => {
    expect(suggestFormat("5901234123457")).toBe("ean13");
    expect(suggestFormat("96385074")).toBe("ean8");
    expect(suggestFormat("5901234123458")).toBe("code128");
    expect(suggestFormat("SKU-1")).toBe("code128");
  });

  test("problems are named", () => {
    expect(barcodeProblem("ean13", "")).toBe("empty");
    expect(barcodeProblem("ean13", "59012341234")).toBe("bad_length");
    expect(barcodeProblem("ean13", "59012341234AB")).toBe("bad_chars");
    expect(barcodeProblem("ean13", "5901234123458")).toBe("bad_check");
    expect(barcodeProblem("ean8", "96385075")).toBe("bad_check");
    expect(barcodeProblem("code128", "é")).toBe("bad_chars");
    expect(barcodeProblem("code128", "x".repeat(41))).toBe("too_long");
    expect(barcodeProblem("qr", "x".repeat(400))).toBe("too_long");
    expect(barcodeProblem("qr", "SKU-1")).toBeNull();
  });

  test("a 1-D drawing has the value as text and a viewBox of modules plus quiet zones", () => {
    const r = barcodeSvg("ean13", "5901234123457");
    if (!r.ok) throw new Error("not drawn");
    expect(r.drawing.width).toBe(95 + 20);
    expect(r.drawing.svg).toContain("5901234123457");
    expect(r.drawing.svg.startsWith("<svg")).toBe(true);
    const bare = barcodeSvg("ean13", "5901234123457", { text: false });
    if (!bare.ok) throw new Error("not drawn");
    expect(bare.drawing.svg).not.toContain("<text");
  });

  test("the value is escaped in the text", () => {
    const r = barcodeSvg("code128", "A&B<1>");
    if (!r.ok) throw new Error("not drawn");
    expect(r.drawing.svg).toContain("A&amp;B&lt;1&gt;");
  });

  test("a QR drawing is square with a quiet zone", () => {
    const r = barcodeSvg("qr", "SKU-0001");
    if (!r.ok) throw new Error("not drawn");
    expect(r.drawing.width).toBe(r.drawing.height);
    expect(r.drawing.width).toBe(21 + 8); // version 1
  });

  test("an invalid value is refused with its problem", () => {
    expect(barcodeSvg("ean13", "123")).toEqual({ ok: false, problem: "bad_length" });
  });
});
