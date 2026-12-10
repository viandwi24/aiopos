import { describe, expect, test } from "bun:test";
import { QR_MAX_VERSION, qrMatrix, qrPath } from "./qr";

// The matrices were compared module by module with a reference encoder (all eight masks, versions 1 to 10) when
// this file was written; these checks keep the structure from drifting without that dependency.
const finder = (m: boolean[][], x0: number, y0: number): boolean => {
  for (let y = 0; y < 7; y++)
    for (let x = 0; x < 7; x++) {
      const d = Math.max(Math.abs(x - 3), Math.abs(y - 3));
      if (m[y0 + y][x0 + x] !== (d !== 2)) return false;
    }
  return true;
};

describe("qrMatrix", () => {
  test("a receipt link fits a small version with the three finder patterns and the timing lines", () => {
    const m = qrMatrix("https://web.example/struk/AbCdEfGhIjKlMnOpQrStUg");
    if (!m) throw new Error("no matrix");
    const n = m.length;
    expect(n).toBe(4 * 4 + 17); // version 4 at level M for 48 bytes
    expect(finder(m, 0, 0) && finder(m, n - 7, 0) && finder(m, 0, n - 7)).toBe(true);
    for (let i = 8; i < n - 8; i++) {
      expect(m[6][i]).toBe(i % 2 === 0);
      expect(m[i][6]).toBe(i % 2 === 0);
    }
    expect(m[n - 8][8]).toBe(true); // the dark module
  });

  test("the same text gives the same matrix; another text another one", () => {
    const a = JSON.stringify(qrMatrix("https://web.example/struk/a"));
    expect(JSON.stringify(qrMatrix("https://web.example/struk/a"))).toBe(a);
    expect(JSON.stringify(qrMatrix("https://web.example/struk/b"))).not.toBe(a);
  });

  test("version 10 is the largest; longer text has no matrix (the screen shows the link)", () => {
    expect(qrMatrix("q".repeat(213))?.length).toBe(QR_MAX_VERSION * 4 + 17);
    expect(qrMatrix("q".repeat(214))).toBeNull();
  });

  test("the path draws one square per dark module inside the quiet zone", () => {
    expect(
      qrPath([
        [true, false],
        [false, true],
      ]),
    ).toBe("M4 4h1v1h-1zM5 5h1v1h-1z");
  });
});
