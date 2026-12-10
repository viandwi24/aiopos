import { describe, expect, test } from "bun:test";
import { LOGO_MAX_ROWS, rasterizeLogo } from "./logo";

function solid(w: number, h: number, rgba: [number, number, number, number]) {
  const data = new Uint8ClampedArray(w * h * 4);
  for (let i = 0; i < w * h; i++) data.set(rgba, i * 4);
  return { width: w, height: h, data };
}

describe("rasterizeLogo", () => {
  test("a black square is all dots, in whole bytes per row", () => {
    const b = rasterizeLogo(solid(16, 8, [0, 0, 0, 255]), 192);
    expect(b).not.toBeNull();
    expect(b?.widthBytes).toBe(2);
    expect(b?.rows).toBe(8);
    expect([...(b?.data ?? [])].every((v) => v === 0xff)).toBe(true);
  });
  test("white and transparent pixels leave the paper blank", () => {
    expect(
      [...(rasterizeLogo(solid(8, 8, [255, 255, 255, 255]), 192)?.data ?? [1])].every((v) => v === 0),
    ).toBe(true);
    expect([...(rasterizeLogo(solid(8, 8, [0, 0, 0, 0]), 192)?.data ?? [1])].every((v) => v === 0)).toBe(
      true,
    );
  });
  test("shrinks to the paper and keeps the aspect, never above the row limit", () => {
    const b = rasterizeLogo(solid(512, 256, [0, 0, 0, 255]), 192);
    expect(b?.widthBytes).toBe(24);
    expect(b?.rows).toBe(96);
    const tall = rasterizeLogo(solid(100, 1000, [0, 0, 0, 255]), 192);
    expect(tall?.rows).toBe(LOGO_MAX_ROWS);
  });
  test("refuses empty or short input", () => {
    expect(rasterizeLogo({ width: 0, height: 0, data: [] }, 192)).toBeNull();
    expect(rasterizeLogo({ width: 4, height: 4, data: [0, 0] }, 192)).toBeNull();
  });
});
